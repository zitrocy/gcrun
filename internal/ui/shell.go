package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yourname/gcrun/internal/gcloud"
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
	return ttyExec(c, "프록시 종료 — "+svc.Metadata.Name)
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
│ 변수: $GCRUN_SERVICE  $GCRUN_REGION  $GCRUN_PROJECT  $GCRUN_URL
│ 빠른 명령:
│   gcloud run services describe $GCRUN_SERVICE --region $GCRUN_REGION
│   gcloud run services proxy    $GCRUN_SERVICE --region $GCRUN_REGION
│   gcloud run services update   $GCRUN_SERVICE --region $GCRUN_REGION --set-env-vars K=V
│   gcloud logging read 'resource.labels.service_name="'"$GCRUN_SERVICE"'"' --limit 50
│   curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" $GCRUN_URL
│
│ exit 하면 gcrun으로 돌아갑니다.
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
	return ttyExec(c, "셸 종료 — gcrun 복귀")
}

// startBastionSSH SSHes into a VPC bastion host over an IAP tunnel. Cloud Run
// services with internal ingress (and the private resources they talk to) are
// only reachable from inside the VPC — this is the realistic "타고 들어가기".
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
		howto = fmt.Sprintf(`│ 내부 LB  : %s  →  Host: %s
│
│ 진입 후 내부에서 (LB 경유, 권장):
│   curl -sk https://%s/ -H "Host: %s" \
│     --resolve %s:443:%s
│   # DNS가 내부로 풀리면 그냥:  curl https://%s/
│
│ 또는 run.app 직접 (in-VPC + 인증):
│   curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" %s`,
			r.LBIP, r.Host,
			r.LBIP, r.Host,
			r.Host, r.LBIP,
			r.Host,
			svc.Status.URL)
	} else {
		lb := r.LBIP
		if lb == "" {
			lb = "(내부 LB 미발견)"
		}
		howto = fmt.Sprintf(`│ 내부 LB  : %s
│
│ 진입 후 내부에서:
│   curl %s
│   curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" %s`,
			lb, svc.Status.URL, svc.Status.URL)
	}

	banner := fmt.Sprintf(`
┌─ gcrun · IAP 터널로 bastion 진입 ─
│ bastion : %s  (%s · %s)
│ 대상     : %s  [%s]
%s
│
│ exit / Ctrl+D 하면 gcrun으로 돌아갑니다.
└─
`, inst.Name, inst.Zone, inst.InternalIP,
		svc.Metadata.Name, svc.Ingress(),
		howto)

	script := fmt.Sprintf(`printf '%%s\n' "$GCRUN_BANNER"; exec %s`, inner)
	c := exec.Command("sh", "-c", script)
	c.Env = append(os.Environ(), "GCRUN_BANNER="+banner)

	return ttyExec(c, "bastion 세션 종료 — "+inst.Name)
}

// startImageShellOnBastion SSHes into a bastion and runs the service's image as
// a throwaway container there — the closest thing to "shell into the container"
// on Cloud Run. Same image, and (being in-VPC) it can reach the service's
// backends. Requires docker + Artifact Registry pull access on the bastion.
func (m Model) startImageShellOnBastion(inst gcloud.Instance, svc gcloud.Service) tea.Cmd {
	image := svc.Image()
	if image == "" {
		return func() tea.Msg { return actionMsg{err: fmt.Errorf("이미지 정보를 찾을 수 없습니다")} }
	}
	host := image
	if i := strings.IndexByte(image, '/'); i > 0 {
		host = image[:i] // e.g. asia-northeast3-docker.pkg.dev
	}
	// remote one-liner: auth docker to AR, then run the image with a shell.
	remote := fmt.Sprintf(
		"gcloud auth configure-docker %s -q >/dev/null 2>&1; "+
			"echo '== %s 이미지로 컨테이너 진입 (live 인스턴스 아님) =='; "+
			"docker run --rm -it --entrypoint sh %s "+
			"|| echo '[실패: bastion에 docker 없음 / sh 없는 이미지 / AR pull 권한 없음]'",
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
	return ttyExec(c, "이미지 셸 종료 — "+inst.Name)
}

// backendClientCmd returns the suggested client command for an endpoint kind.
func backendClientCmd(ep gcloud.Endpoint) string {
	switch ep.Kind {
	case "Cloud SQL":
		return fmt.Sprintf(`psql "host=%s port=%d sslmode=disable" -U <user> -d <db>`, ep.IP, ep.Port)
	case "Redis":
		return fmt.Sprintf("redis-cli -h %s -p %d", ep.IP, ep.Port)
	case "Kafka":
		return fmt.Sprintf("kafkacat -b %s:%d -L   # 또는 kafka-topics --bootstrap-server %s:%d --list", ep.IP, ep.Port, ep.IP, ep.Port)
	case "ELK":
		return fmt.Sprintf("curl -s http://%s:%d/_cat/indices?v", ep.IP, ep.Port)
	default:
		if ep.Port > 0 {
			return fmt.Sprintf("nc -vz %s %d", ep.IP, ep.Port)
		}
		return "# 포트 미상 — 직접 지정하세요"
	}
}

// startBackendShell SSHes into the bastion and drops into a shell with the
// suggested client command for the chosen backend printed (creds left to you).
func (m Model) startBackendShell(inst gcloud.Instance, ep gcloud.Endpoint) tea.Cmd {
	sh := "bash"
	cmd := backendClientCmd(ep)
	banner := fmt.Sprintf(`
┌─ gcrun · %s 백엔드 접속 (bastion: %s) ─
│ 대상   : %s  %s:%d
│
│ 추천 명령 (자격증명은 직접 채우세요):
│   %s
│
│ 위 명령을 붙여넣고 실행하세요. exit 하면 gcrun으로 복귀.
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
	return ttyExec(c, ep.Kind+" 세션 종료 — "+inst.Name)
}
