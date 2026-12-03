// Package cli wires gcrun's subcommands (canary, watch, advisor). Every CLI and
// TUI command is free and MIT-licensed. Keeping it out of main.go lets main stay
// the TUI bootstrap and keeps every command testable.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/zitrocy/gcrun/internal/gcloud"
	"github.com/zitrocy/gcrun/internal/ui"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// Dispatch runs a subcommand. handled=false means "not a subcommand" and main
// should start the TUI.
func Dispatch(version string, args []string, stdout, stderr io.Writer) (handled bool, code int) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false, ExitOK
	}
	rest := args[1:]
	switch args[0] {
	case "canary":
		return true, cmdCanary(version, rest, stdout, stderr)
	case "watch":
		return true, cmdWatch(version, rest, stdout, stderr)
	case "advisor":
		return true, cmdAdvisor(version, rest, stdout, stderr)
	case "version":
		fmt.Fprintf(stdout, "gcrun %s\n", version)
		return true, ExitOK
	case "help", "-h", "--help":
		Usage(stdout, version)
		return true, ExitOK
	default:
		fmt.Fprintf(stderr, "Unknown subcommand: %s\n\n", args[0])
		Usage(stderr, version)
		return true, ExitUsage
	}
}

// Usage prints the top-level command list.
func Usage(w io.Writer, version string) {
	fmt.Fprintf(w, `gcrun %s — Cloud Run terminal tools

Usage:
  gcrun                          start the TUI
  gcrun canary -s <service> [flags]   canary deploy + auto rollback
  gcrun watch  -s <service> [flags]   watch 5xx/instances + webhooks
  gcrun advisor [-s <service>|--all] [flags]  export a diagnostic report
  gcrun --version

The CLI and TUI are open source (MIT) and every feature is free.
The Chrome side panel extension (Pro) is a separate add-on.
`, version)
}

// ---- shared helpers ---------------------------------------------------------

// newFlagSet builds a ContinueOnError flag set that prints usage to stderr.
func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

// parseArgs parses flags and returns the positional arguments. Flags may appear
// before or after positionals (`gcrun canary api --steps 10,30`), which the
// stdlib flag package alone does not allow.
func parseArgs(fs *flag.FlagSet, args []string, stderr, stdout io.Writer) (int, bool) {
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(stdout)
			return ExitOK, false
		}
		return ExitUsage, false
	}
	return ExitOK, true
}

// reorderFlags moves flag tokens (and their values) in front of positionals.
func reorderFlags(fs *flag.FlagSet, args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if len(a) < 2 || a[0] != '-' || a == "-" {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		name := strings.TrimLeft(a, "-")
		if strings.ContainsRune(name, '=') {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue // let Parse report the unknown flag
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		if i+1 < len(args) {
			flags = append(flags, args[i+1])
			i++
		}
	}
	return append(flags, positional...)
}

// resolveProject follows the same precedence as the TUI: flag, saved state,
// gcloud active config.
func resolveProject(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if st := ui.LoadState(); st.Project != "" {
		return st.Project
	}
	return gcloud.ActiveProject(context.Background())
}

// client builds a gcloud client for a subcommand.
func client(project, impersonate string) gcloud.Client {
	return gcloud.Client{Project: project, Impersonate: impersonate}
}

// parseSteps parses "10,30,100".
func parseSteps(s string) ([]int, error) {
	parts := strings.Split(s, ",")
	steps := make([]int, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSuffix(p, "%"))
		if err != nil {
			return nil, fmt.Errorf("Step value is not a number: %q", p)
		}
		steps = append(steps, n)
	}
	if len(steps) == 0 {
		return nil, errors.New("Steps are empty (e.g. --steps 10,30,100)")
	}
	return steps, nil
}

// firstEnv returns the first non-empty environment value.
func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// writeJSON prints v as indented JSON for --json output.
func writeJSON(w io.Writer, v any) {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
