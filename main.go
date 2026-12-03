// gcrun — a fast terminal UI for Google Cloud Run.
//
// Drill into services, watch logs in real time, inspect revisions/traffic/env,
// view raw YAML, and roll traffic between revisions — all without leaving the
// terminal. Authentication reuses your existing `gcloud` login.
//
// Every CLI/TUI command is free and MIT-licensed. The Chrome extension side
// panel and the local bridge it drives are a separate paid add-on (gcrun Pro)
// and live in their own repository.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/zitrocy/gcrun/internal/cli"
	"github.com/zitrocy/gcrun/internal/gcloud"
	"github.com/zitrocy/gcrun/internal/ui"
)

var version = "0.4.0"

func main() {
	if handled, code := cli.Dispatch(version, os.Args[1:], os.Stdout, os.Stderr); handled {
		os.Exit(code)
	}
	runTUI()
}

// runTUI starts the interactive dashboard.
func runTUI() {
	var (
		project     string
		projectL    string
		showVersion bool
		showVerL    bool
	)
	flag.StringVar(&project, "p", "", "GCP project ID (shorthand)")
	flag.StringVar(&projectL, "project", "", "GCP project ID")
	flag.BoolVar(&showVersion, "v", false, "print version and exit (shorthand)")
	flag.BoolVar(&showVerL, "version", false, "print version and exit")
	flag.Parse()

	if showVersion || showVerL {
		fmt.Printf("gcrun %s\n", version)
		return
	}

	st := ui.LoadState()
	proj := firstNonEmpty(project, projectL, st.Project)
	if proj == "" {
		proj = gcloud.ActiveProject(context.Background())
	}
	if proj == "" {
		fmt.Fprintln(os.Stderr, "Project not found. Pass -p or run `gcloud config set project`.")
		os.Exit(1)
	}

	cli := gcloud.Client{Project: proj, Impersonate: st.Impersonate}
	model := ui.New(cli, proj).WithPrefs(st.Region, st.MonWindow)
	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
