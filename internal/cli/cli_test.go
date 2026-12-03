package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// isolateConfig points the state directories at a temp folder so tests never
// see the developer's real config.
func isolateConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", filepath.Join(dir, "home"))
	for _, k := range []string{"GCRUN_SLACK_WEBHOOK", "GCRUN_DISCORD_WEBHOOK", "GCRUN_WEBHOOK_URL"} {
		t.Setenv(k, "")
	}
}

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	_, code = Dispatch("test", args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestDispatchNotASubcommand(t *testing.T) {
	for _, args := range [][]string{nil, {}, {"-p", "proj"}, {"--version"}} {
		if handled, _ := Dispatch("test", args, &bytes.Buffer{}, &bytes.Buffer{}); handled {
			t.Fatalf("%v should fall through to the TUI", args)
		}
	}
}

func TestDispatchUnknownCommand(t *testing.T) {
	code, _, stderr := run("bogus")
	if code != ExitUsage {
		t.Fatalf("code = %d, want %d", code, ExitUsage)
	}
	if !strings.Contains(stderr, "Unknown subcommand") || !strings.Contains(stderr, "canary") {
		t.Fatalf("usage not printed: %q", stderr)
	}
}

// The Pro bridge and license commands live in the closed Chrome-extension
// build, so the open-source CLI must not know them.
func TestProCommandsAreNotSubcommands(t *testing.T) {
	isolateConfig(t)
	for _, cmd := range []string{"serve", "bridge", "activate", "license"} {
		code, _, stderr := run(cmd)
		if code != ExitUsage || !strings.Contains(stderr, "Unknown subcommand") {
			t.Fatalf("%s should be unknown: code=%d stderr=%q", cmd, code, stderr)
		}
	}
}

func TestDispatchVersionAndHelp(t *testing.T) {
	code, stdout, _ := run("version")
	if code != ExitOK || !strings.Contains(stdout, "gcrun test") {
		t.Fatalf("version output wrong: %q (%d)", stdout, code)
	}
	code, stdout, _ = run("help")
	if code != ExitOK || !strings.Contains(stdout, "Usage") {
		t.Fatalf("help output wrong: %q", stdout)
	}
}

// Every command is free: with no gcloud project they must fail on the project
// lookup, never with an upgrade prompt.
func TestCLICommandsRunWithoutGcloud(t *testing.T) {
	isolateConfig(t)
	stubGcloud(t, "#!/bin/sh\nexit 1\n")
	cases := [][]string{
		{"canary", "-s", "api"},
		{"watch", "-s", "api"},
		{"advisor", "-s", "api"},
	}
	for _, args := range cases {
		code, stdout, stderr := run(args...)
		if code != ExitError {
			t.Fatalf("%v: code = %d, want %d (stderr: %s)", args, code, ExitError, stderr)
		}
		combined := stdout + stderr
		if strings.Contains(combined, "Dedicated") || strings.Contains(combined, "activate") {
			t.Fatalf("%v: free command must not mention a license: %q", args, combined)
		}
		if !strings.Contains(stderr, "Project") {
			t.Fatalf("%v: expected the gcloud project error: %q", args, stderr)
		}
	}
}

// stubGcloud puts a fake gcloud first on PATH so tests never touch a real
// project.
func stubGcloud(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gcloud"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestUsageErrors(t *testing.T) {
	isolateConfig(t)
	if code, _, stderr := run("canary"); code != ExitUsage || !strings.Contains(stderr, "Service name") {
		t.Fatalf("canary without service: code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := run("canary", "-s", "api", "--steps", "10,30"); code != ExitUsage || !strings.Contains(stderr, "last step") {
		t.Fatalf("bad steps: code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := run("advisor"); code != ExitUsage || !strings.Contains(stderr, "Specify a service") {
		t.Fatalf("advisor without target: code=%d stderr=%q", code, stderr)
	}
}

func TestParseSteps(t *testing.T) {
	steps, err := parseSteps("10, 30%,100")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 3 || steps[0] != 10 || steps[1] != 30 || steps[2] != 100 {
		t.Fatalf("steps = %v", steps)
	}
	if _, err := parseSteps("10,abc"); err == nil {
		t.Fatal("non-numeric step should fail")
	}
	if _, err := parseSteps(" , "); err == nil {
		t.Fatal("empty step list should fail")
	}
}

func TestReorderFlags(t *testing.T) {
	fs := newFlagSet("t", io.Discard)
	name := fs.String("s", "", "")
	verbose := fs.Bool("v", false, "")
	got := reorderFlags(fs, []string{"svc", "--s", "api", "-v"})
	want := []string{"--s", "api", "-v", "svc"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("reorder = %v, want %v", got, want)
	}
	if err := fs.Parse(got); err != nil {
		t.Fatal(err)
	}
	if *name != "api" || !*verbose || fs.NArg() != 1 || fs.Arg(0) != "svc" {
		t.Fatalf("parsed wrong: s=%q v=%v args=%v", *name, *verbose, fs.Args())
	}
}
