package gcloud

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// recordedCall is one execCommand invocation captured by installExec.
type recordedCall struct {
	name string
	args []string
}

func installExec(t *testing.T, fn func(ctx context.Context, name string, args []string) ([]byte, []byte, error)) *[]recordedCall {
	t.Helper()
	var calls []recordedCall
	prev := execCommand
	execCommand = func(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
		cp := append([]string{}, args...)
		calls = append(calls, recordedCall{name, cp})
		if fn != nil {
			return fn(ctx, name, cp)
		}
		return []byte("ok\n"), nil, nil
	}
	t.Cleanup(func() { execCommand = prev })
	return &calls
}

func svcNamed(name, region string) Service {
	var s Service
	s.Metadata.Name = name
	s.Metadata.Labels = map[string]string{"cloud.googleapis.com/location": region}
	return s
}

// shellArgv runs preview under sh with a fake gcloud first on PATH and returns
// the argv the fake received. A payload that breaks out of its quotes and
// runs `touch <sentinel>` fails the test.
func shellArgv(t *testing.T, preview, sentinel string) []string {
	t.Helper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "argv")
	script := "#!/bin/sh\nprintf '%s\\0' \"$@\" > \"$GCRUN_ARGV_LOG\"\n"
	if err := os.WriteFile(filepath.Join(dir, "gcloud"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", "-c", preview)
	cmd.Env = append(os.Environ(),
		"PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GCRUN_ARGV_LOG="+logPath,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sh -c preview: %v\n%s\npreview:\n%s", err, out, preview)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatalf("confirmation command executed an injected touch\npreview:\n%s", preview)
	}
	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(raw), "\x00")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func TestConfirmationCommandsAreShellSafe(t *testing.T) {
	sentinel := filepath.Join(t.TempDir(), "pwned")
	evils := []string{
		`api;touch ` + sentinel,
		`api$(touch ` + sentinel + `)`,
		"api`touch " + sentinel + "`",
		`api';touch ` + sentinel + `;echo '`,
		"api\ntouch " + sentinel,
		`api && touch ` + sentinel,
		`api|touch ` + sentinel,
		`name with spaces`,
		``,
	}
	for _, evil := range evils {
		evil := evil
		t.Run(strconvQuote(evil), func(t *testing.T) {
			c := Client{
				Project:     "proj;touch " + sentinel,
				Impersonate: "sa$(touch " + sentinel + ")@x.iam.gserviceaccount.com",
			}
			svc := svcNamed(evil, "region;"+evil)
			calls := installExec(t, nil)
			ctx := context.Background()

			checks := []struct {
				name    string
				preview string
				run     func()
			}{
				{"migrate", c.MigrateTrafficPreview(evil, svc.Region(), evil), func() { _, _ = c.MigrateTraffic(ctx, svc, evil) }},
				{"latest", c.MigrateTrafficLatestPreview(evil, svc.Region()), func() { _, _ = c.MigrateTrafficLatest(ctx, svc) }},
				{"split", c.TrafficSplitPreview(evil, svc.Region(), map[string]int{evil: 10, "stable": 90}), func() {
					_, _ = c.UpdateTrafficSplit(ctx, evil, svc.Region(), map[string]int{evil: 10, "stable": 90})
				}},
				{"scale", c.ScalePreview(evil, svc.Region(), 0, 3), func() { _, _ = c.UpdateScale(ctx, evil, svc.Region(), 0, 3) }},
				{"env", c.EnvPreview(evil, svc.Region(), "K="+evil), func() { _, _ = c.SetEnvVars(ctx, evil, svc.Region(), "K="+evil) }},
				{"image", c.ImagePreview(evil, svc.Region(), evil), func() { _, _ = c.SetImage(ctx, evil, svc.Region(), evil) }},
				{"job", c.ExecuteJobPreview(evil, svc.Region()), func() { _, _ = c.ExecuteJob(ctx, evil, svc.Region()) }},
			}
			for _, chk := range checks {
				before := len(*calls)
				chk.run()
				if len(*calls) != before+1 {
					t.Fatalf("%s: expected one gcloud call", chk.name)
				}
				got := (*calls)[len(*calls)-1].args
				if (*calls)[len(*calls)-1].name != "gcloud" {
					t.Fatalf("%s: command = %q", chk.name, (*calls)[len(*calls)-1].name)
				}
				parsed := shellArgv(t, chk.preview, sentinel)
				if !reflect.DeepEqual(got, parsed) {
					t.Fatalf("%s: argv and confirmation preview disagree\n argv: %#v\npreview argv: %#v\npreview: %s", chk.name, got, parsed, chk.preview)
				}
				if !containsArg(got, evil) && evil != "" {
					t.Fatalf("%s: evil value was not a single argv element: %#v", chk.name, got)
				}
			}

			proxy := c.ProxyArgs(evil, svc.Region())
			if parsed := shellArgv(t, c.ProxyPreview(evil, svc.Region()), sentinel); !reflect.DeepEqual(proxy, parsed) {
				t.Fatalf("proxy argv mismatch\n argv: %#v\npreview: %#v", proxy, parsed)
			}
			iap := c.IAPSSHArgs(evil, "zone;"+evil, "--command", "echo "+evil)
			if parsed := shellArgv(t, c.IAPSSHPreview(evil, "zone;"+evil, "--command", "echo "+evil), sentinel); !reflect.DeepEqual(iap, parsed) {
				t.Fatalf("iap argv mismatch\n argv: %#v\npreview: %#v", iap, parsed)
			}
		})
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatal("sentinel file was created")
	}
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want || strings.Contains(a, want) {
			return true
		}
	}
	return false
}

func strconvQuote(s string) string {
	if s == "" {
		return "empty"
	}
	r := strings.NewReplacer("\n", "\\n", " ", "_", ";", "sc", "$", "dl", "`", "bt", "'", "sq", "|", "pi", "&", "amp")
	out := r.Replace(s)
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func TestBastionProbeScriptDoesNotInject(t *testing.T) {
	sentinel := filepath.Join(t.TempDir(), "pwned")
	evils := []string{
		`10.0.0.1';touch ` + sentinel + `;echo '`,
		`10.0.0.1$(touch ` + sentinel + `)`,
		"10.0.0.1`touch " + sentinel + "`",
		"host\n;touch " + sentinel,
	}
	for _, evil := range evils {
		script := bastionProbeScript(
			[]probeTarget{{label: "lab;" + evil, ip: evil, port: 443}},
			InternalRoute{LBIP: evil, Host: evil},
		)
		// Fake timeout/bash/curl so the script cannot wait on the network.
		// echo is a shell builtin; a breakout still runs `touch` in this shell.
		dir := t.TempDir()
		for name, body := range map[string]string{
			"timeout": "#!/bin/sh\nshift\nexec \"$@\"\n",
			"bash":    "#!/bin/sh\nexit 0\n",
			"curl":    "#!/bin/sh\nprintf '200'\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("/bin/bash", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("probe script: %v\n%s\nscript:\n%s", err, out, script)
		}
		if _, err := os.Stat(sentinel); err == nil {
			t.Fatalf("probe script ran an injected command\nscript:\n%s", script)
		}
		if !strings.Contains(string(out), "OK|") || !strings.Contains(string(out), "HTTP|") {
			t.Fatalf("probe script dropped its markers: %q", out)
		}
	}
}

func TestImageShellRemoteCommandQuotes(t *testing.T) {
	sentinel := filepath.Join(t.TempDir(), "pwned")
	host := `pkg.dev';touch ` + sentinel + `;echo '`
	image := host + `/app:$(touch ` + sentinel + `)`
	service := "api;touch " + sentinel
	script := ImageShellRemoteCommand(host, image, service)
	dir := t.TempDir()
	noop := "#!/bin/sh\nexit 0\n"
	for _, name := range []string{"gcloud", "docker"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(noop), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("/bin/bash", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("remote script: %v\n%s\n%s", err, out, script)
	}
	if _, err := os.Stat(sentinel); err == nil {
		t.Fatalf("image shell command injected a touch\n%s", script)
	}
}

func TestDefaultExecCommandCapturesStreams(t *testing.T) {
	out, errb, err := defaultExecCommand(context.Background(), "echo", "hello")
	if err != nil || strings.TrimSpace(string(out)) != "hello" || len(errb) != 0 {
		t.Fatalf("echo: out=%q errb=%q err=%v", out, errb, err)
	}
	_, _, err = defaultExecCommand(context.Background(), "false")
	if err == nil {
		t.Fatal("false should fail")
	}
}
