package gcloud

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// shellSafe is the set of characters that need no quoting in a POSIX shell
// word. Everything else (spaces, quotes, $, ;, backticks, newlines, globs) is
// single-quoted so a confirmation command can be copied into a shell without
// becoming an extra command. Execution itself never uses a shell: run passes
// a discrete argv to exec.Command.
var shellSafe = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// shellQuote returns a single POSIX shell word equal to s.
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// FormatCommand renders argv as one shell-safe command line. It is what
// confirmation dialogs show, and what any script that must exec through a
// shell interpolates. Each element is one word; metacharacters stay inside
// that word.
func FormatCommand(argv ...string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = shellQuote(a)
	}
	return strings.Join(parts, " ")
}

// withGlobalFlags appends the project and impersonation flags run() adds, so
// previews and the real argv cannot drift apart.
func (c Client) withGlobalFlags(args ...string) []string {
	out := append([]string{}, args...)
	if c.Project != "" {
		out = append(out, "--project", c.Project)
	}
	if c.Impersonate != "" {
		out = append(out, "--impersonate-service-account", c.Impersonate)
	}
	return out
}

// Mutating operations. Each maps to a `gcloud run services update` that creates
// a new revision. The UI shows the exact command and requires confirmation.

// UpdateScale sets min/max instances.
func (c Client) UpdateScale(ctx context.Context, name, region string, min, max int) (string, error) {
	out, err := c.run(ctx, "run", "services", "update", name, "--region", region,
		"--min-instances", fmt.Sprintf("%d", min),
		"--max-instances", fmt.Sprintf("%d", max))
	return string(out), err
}

// SetEnvVars applies one or more KEY=VALUE pairs (comma-separated allowed).
func (c Client) SetEnvVars(ctx context.Context, name, region, kvs string) (string, error) {
	out, err := c.run(ctx, "run", "services", "update", name, "--region", region,
		"--update-env-vars", kvs)
	return string(out), err
}

// SetImage deploys a new revision with the given container image.
func (c Client) SetImage(ctx context.Context, name, region, image string) (string, error) {
	out, err := c.run(ctx, "run", "services", "update", name, "--region", region,
		"--image", image)
	return string(out), err
}

// UpdateTrafficSplit applies a revision -> percent split in one call, e.g.
// {"api-00012-x": 10, "api-00011-y": 90}. It is what canary steps use.
func (c Client) UpdateTrafficSplit(ctx context.Context, name, region string, split map[string]int) (string, error) {
	out, err := c.run(ctx, "run", "services", "update-traffic", name, "--region", region,
		"--to-revisions", SplitString(split))
	return string(out), err
}

// TrafficSplitPreview returns the exact update-traffic command for a split.
func (c Client) TrafficSplitPreview(name, region string, split map[string]int) string {
	return c.argsPreview("run", "services", "update-traffic", name, "--region", region,
		"--to-revisions", SplitString(split))
}

// argsPreview renders a command exactly as it will run (for the confirm dialog),
// including the auto-appended project / impersonation flags. Every argument is
// shell-quoted, so a service or revision name cannot change the command when
// the line is copied into a shell.
func (c Client) argsPreview(core ...string) string {
	return FormatCommand(append([]string{"gcloud"}, c.withGlobalFlags(core...)...)...)
}

// MigrateTrafficPreview is the confirmation line for a 100% shift onto target.
func (c Client) MigrateTrafficPreview(name, region, target string) string {
	return c.argsPreview("run", "services", "update-traffic", name,
		"--region", region, "--to-revisions", target+"=100")
}

// MigrateTrafficLatestPreview is the confirmation line for --to-latest.
func (c Client) MigrateTrafficLatestPreview(name, region string) string {
	return c.argsPreview("run", "services", "update-traffic", name,
		"--region", region, "--to-latest")
}

// ProxyArgs is the argv for `gcloud run services proxy` (no shell).
func (c Client) ProxyArgs(name, region string) []string {
	return c.withGlobalFlags("run", "services", "proxy", name, "--region", region)
}

// ProxyPreview is the shell-safe confirmation line for ProxyArgs.
func (c Client) ProxyPreview(name, region string) string {
	return FormatCommand(append([]string{"gcloud"}, c.ProxyArgs(name, region)...)...)
}

// IAPSSHArgs is the argv for `gcloud compute ssh --tunnel-through-iap`.
// extra is appended before the project / impersonation flags (for example
// "--command", script, "--", "-t").
func (c Client) IAPSSHArgs(instance, zone string, extra ...string) []string {
	args := []string{"compute", "ssh", instance, "--zone", zone, "--tunnel-through-iap"}
	args = append(args, extra...)
	return c.withGlobalFlags(args...)
}

// IAPSSHPreview is the shell-safe confirmation line for IAPSSHArgs.
func (c Client) IAPSSHPreview(instance, zone string, extra ...string) string {
	return FormatCommand(append([]string{"gcloud"}, c.IAPSSHArgs(instance, zone, extra...)...)...)
}

// ExecuteJobPreview is the confirmation line for `gcloud run jobs execute`.
func (c Client) ExecuteJobPreview(name, region string) string {
	return c.argsPreview("run", "jobs", "execute", name, "--region", region)
}

// ImageShellRemoteCommand is the remote script passed to `gcloud compute ssh
// --command`. host, image and service are shell-quoted so they cannot break
// out of the remote shell.
func ImageShellRemoteCommand(host, image, service string) string {
	return fmt.Sprintf(
		"gcloud auth configure-docker %s -q >/dev/null 2>&1; "+
			"echo %s; "+
			"docker run --rm -it --entrypoint sh %s "+
			"|| echo '[failed: no docker on bastion / image has no sh / no AR pull permission]'",
		shellQuote(host),
		shellQuote("== enter a container from the "+service+" image (not a live instance) =="),
		shellQuote(image),
	)
}

// ScalePreview / EnvPreview / ImagePreview return the command string shown to the user.
func (c Client) ScalePreview(name, region string, min, max int) string {
	return c.argsPreview("run", "services", "update", name, "--region", region,
		"--min-instances", fmt.Sprintf("%d", min), "--max-instances", fmt.Sprintf("%d", max))
}
func (c Client) EnvPreview(name, region, kvs string) string {
	return c.argsPreview("run", "services", "update", name, "--region", region, "--update-env-vars", kvs)
}
func (c Client) ImagePreview(name, region, image string) string {
	return c.argsPreview("run", "services", "update", name, "--region", region, "--image", image)
}
