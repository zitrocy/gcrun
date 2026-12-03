package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// Cloud Run has no live-instance exec (unlike ECS exec / kubectl exec). These
// commands provide the realistic equivalents: an authenticated local proxy, a
// context-loaded local shell, and SSH into a VPC bastion.
//
// All three use ttyExec → tea.ExecProcess. We deliberately wire the child's
// std streams to a freshly opened /dev/tty rather than relying on the program's
// os.Stdin: bubbletea's input reader can leave os.Stdin in a canceled /
// non-blocking state, which makes an interactive shell read EOF and exit
// immediately ("bounces back"). A fresh /dev/tty handle is a clean blocking
// connection to the controlling terminal.

// ttyExec wires the command to /dev/tty (when available) and runs it under
// tea.ExecProcess, closing the tty handle when the child exits.
func ttyExec(c *exec.Cmd, doneText string) tea.Cmd {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err == nil {
		c.Stdin = tty
		c.Stdout = tty
		c.Stderr = tty
	}
	return tea.ExecProcess(c, func(error) tea.Msg {
		if tty != nil {
			_ = tty.Close()
		}
		return actionMsg{text: doneText}
	})
}

// startProxy runs `gcloud run services proxy`, exposing the service on
// localhost with the caller's credentials. Ctrl+C returns to the TUI.
func (m Model) startProxy(svc gcloud.Service) tea.Cmd {
	args := []string{"run", "services", "proxy", svc.Metadata.Name, "--region", svc.Region()}
	if m.project != "" {
		args = append(args, "--project", m.project)
	}
	if m.cli.Impersonate != "" {
		args = append(args, "--impersonate-service-account", m.cli.Impersonate)
	}
	c := exec.Command("gcloud", args...)
	return ttyExec(c, "proxy ended — "+svc.Metadata.Name)
}

// startShell drops into the user's $SHELL with service context exported and a
// cheat-sheet printed. `exit` returns to the TUI.
func (m Model) startShell(svc gcloud.Service) tea.Cmd {
	sh := os.Getenv("SHELL")
	if sh == "" {
		sh = "/bin/zsh"
	}
	banner := fmt.Sprintf(`
┌─ gcrun shell ─ %s
│ region : %s
│ project: %s
│ url    : %s
│
│ vars: $GCRUN_SERVICE  $GCRUN_REGION  $GCRUN_PROJECT  $GCRUN_URL
│ quick commands:
│   gcloud run services describe $GCRUN_SERVICE --region $GCRUN_REGION
│   gcloud run services proxy    $GCRUN_SERVICE --region $GCRUN_REGION
│   gcloud run services update   $GCRUN_SERVICE --region $GCRUN_REGION --set-env-vars K=V
│   gcloud logging read 'resource.labels.service_name="'"$GCRUN_SERVICE"'"' --limit 50
│   curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" $GCRUN_URL
│
│ exit returns you to gcrun.
└─%s
`, svc.Metadata.Name, svc.Region(), m.project, svc.Status.URL, "")

	// sh -c wrapper prints the banner, then exec's an interactive $SHELL.
	c := exec.Command(sh, "-c", `printf '%s\n' "$GCRUN_BANNER"; exec "$SHELL" -i`)
	c.Env = append(os.Environ(),
		"GCRUN_SERVICE="+svc.Metadata.Name,
		"GCRUN_REGION="+svc.Region(),
		"GCRUN_PROJECT="+m.project,
		"GCRUN_URL="+svc.Status.URL,
		"GCRUN_BANNER="+banner,
		"SHELL="+sh,
	)
	return ttyExec(c, "Shell ended — back to gcrun")
}

// startBastionSSH SSHes into a VPC bastion host over an IAP tunnel. Cloud Run
// services with internal ingress (and the private resources they talk to) are
// only reachable from inside the VPC — this is the realistic way in.
// The selected service's URL is shown so you can curl it once inside.
func (m Model) startBastionSSH(inst gcloud.Instance, svc gcloud.Service) tea.Cmd {
	inner := fmt.Sprintf("gcloud compute ssh %s --zone %s --tunnel-through-iap",
		inst.Name, inst.Zone)
	if m.project != "" {
		inner += " --project " + m.project
	}
	if m.cli.Impersonate != "" {
		inner += " --impersonate-service-account " + m.cli.Impersonate
	}

	// Build the "how to hit the service from inside" section. When we resolved
	// the internal LB route, give the exact Host-header curl; otherwise fall
	// back to the run.app URL.
	var howto string
	r := m.route
	if r.Host != "" && r.LBIP != "" {
		howto = fmt.Sprintf(`│ internal LB : %s  →  Host: %s
│
│ once inside (via the LB, recommended):
│   curl -sk https://%s/ -H "Host: %s" \
│     --resolve %s:443:%s
│   # if DNS resolves internally, just:  curl https://%s/
│
│ or run.app directly (in-VPC + auth):
│   curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" %s`,
			r.LBIP, r.Host,
			r.LBIP, r.Host,
			r.Host, r.LBIP,
			r.Host,
			svc.Status.URL)
	} else {
		lb := r.LBIP
		if lb == "" {
			lb = "(internal LB not found)"
		}
		howto = fmt.Sprintf(`│ internal LB : %s
│
│ once inside:
│   curl %s
│   curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" %s`,
			lb, svc.Status.URL, svc.Status.URL)
	}

	banner := fmt.Sprintf(`
┌─ gcrun · enter bastion over IAP tunnel ─
│ bastion : %s  (%s · %s)
│ target  : %s  [%s]
%s
│
│ exit / Ctrl+D returns you to gcrun.
└─
`, inst.Name, inst.Zone, inst.InternalIP,
		svc.Metadata.Name, svc.Ingress(),
		howto)

	script := fmt.Sprintf(`printf '%%s\n' "$GCRUN_BANNER"; exec %s`, inner)
	c := exec.Command("sh", "-c", script)
	c.Env = append(os.Environ(), "GCRUN_BANNER="+banner)

	return ttyExec(c, "bastion session ended — "+inst.Name)
}

// startImageShellOnBastion SSHes into a bastion and runs the service's image as
// a throwaway container there — the closest thing to "shell into the container"
// on Cloud Run. Same image, and (being in-VPC) it can reach the service's
// backends. Requires docker + Artifact Registry pull access on the bastion.
func (m Model) startImageShellOnBastion(inst gcloud.Instance, svc gcloud.Service) tea.Cmd {
	image := svc.Image()
	if image == "" {
		return func() tea.Msg { return actionMsg{err: fmt.Errorf("No image info found")} }
	}
	host := image
	if i := strings.IndexByte(image, '/'); i > 0 {
		host = image[:i] // e.g. asia-northeast3-docker.pkg.dev
	}
	// remote one-liner: auth docker to AR, then run the image with a shell.
	remote := fmt.Sprintf(
		"gcloud auth configure-docker %s -q >/dev/null 2>&1; "+
			"echo '== enter a container from the %s image (not a live instance) =='; "+
			"docker run --rm -it --entrypoint sh %s "+
			"|| echo '[failed: no docker on bastion / image has no sh / no AR pull permission]'",
		host, svc.Metadata.Name, image)

	args := []string{"compute", "ssh", inst.Name, "--zone", inst.Zone, "--tunnel-through-iap"}
	if m.project != "" {
		args = append(args, "--project", m.project)
	}
	if m.cli.Impersonate != "" {
		args = append(args, "--impersonate-service-account", m.cli.Impersonate)
	}
	args = append(args, "--command", remote, "--", "-t") // -t forces a remote TTY for docker -it
	c := exec.Command("gcloud", args...)
	return ttyExec(c, "image shell ended — "+inst.Name)
}

// backendClientCmd returns the suggested client command for an endpoint kind.
func backendClientCmd(ep gcloud.Endpoint) string {
	switch ep.Kind {
	case "Cloud SQL":
		return fmt.Sprintf(`psql "host=%s port=%d sslmode=disable" -U <user> -d <db>`, ep.IP, ep.Port)
	case "Redis":
		return fmt.Sprintf("redis-cli -h %s -p %d", ep.IP, ep.Port)
	case "Kafka":
		return fmt.Sprintf("kafkacat -b %s:%d -L   # or kafka-topics --bootstrap-server %s:%d --list", ep.IP, ep.Port, ep.IP, ep.Port)
	case "ELK":
		return fmt.Sprintf("curl -s http://%s:%d/_cat/indices?v", ep.IP, ep.Port)
	default:
		if ep.Port > 0 {
			return fmt.Sprintf("nc -vz %s %d", ep.IP, ep.Port)
		}
		return "# port unknown — set it manually"
	}
}

// startBackendShell SSHes into the bastion and drops into a shell with the
// suggested client command for the chosen backend printed (creds left to you).
func (m Model) startBackendShell(inst gcloud.Instance, ep gcloud.Endpoint) tea.Cmd {
	sh := "bash"
	cmd := backendClientCmd(ep)
	banner := fmt.Sprintf(`
┌─ gcrun · %s backend access (bastion: %s) ─
│ target : %s  %s:%d
│
│ suggested command (fill in credentials yourself):
│   %s
│
│ paste and run the command above. exit returns you to gcrun.
└─
`, ep.Kind, inst.Name, ep.Kind, ep.IP, ep.Port, cmd)

	inner := fmt.Sprintf("gcloud compute ssh %s --zone %s --tunnel-through-iap", inst.Name, inst.Zone)
	if m.project != "" {
		inner += " --project " + m.project
	}
	if m.cli.Impersonate != "" {
		inner += " --impersonate-service-account " + m.cli.Impersonate
	}
	script := fmt.Sprintf(`printf '%%s\n' "$GCRUN_BANNER"; exec %s`, inner)
	c := exec.Command(sh, "-c", script)
	c.Env = append(os.Environ(), "GCRUN_BANNER="+banner)
	return ttyExec(c, ep.Kind+" session ended — "+inst.Name)
}
