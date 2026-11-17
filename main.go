// gcrun — a fast terminal UI for Google Cloud Run.
//
// Drill into services, watch logs in real time, inspect revisions/traffic/env,
// view raw YAML, and roll traffic between revisions — all without leaving the
// terminal. Authentication reuses your existing `gcloud` login.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yourname/gcrun/internal/gcloud"
	"github.com/yourname/gcrun/internal/server"
	"github.com/yourname/gcrun/internal/ui"
)

var version = "0.1.0"

func main() {
	// Subcommand: `gcrun serve` runs the JSON API instead of the TUI.
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		runServe(os.Args[2:])
		return
	}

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
		fmt.Fprintln(os.Stderr, "프로젝트를 찾을 수 없습니다. -p 플래그를 쓰거나 `gcloud config set project`를 실행하세요.")
		os.Exit(1)
	}

	cli := gcloud.Client{Project: proj, Impersonate: st.Impersonate}
	model := ui.New(cli, proj).WithPrefs(st.Region, st.MonWindow)
	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		os.Exit(1)
	}
}

// runServe starts the JSON API: `gcrun serve [--addr 127.0.0.1:8787] [-p proj] [--origin *]`.
func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	var (
		addr    string
		project string
		origin  string
	)
	fs.StringVar(&addr, "addr", "127.0.0.1:8787", "listen address (localhost by default)")
	fs.StringVar(&project, "p", "", "default GCP project ID")
	fs.StringVar(&origin, "origin", "*", "Access-Control-Allow-Origin for the cockpit (e.g. http://localhost:3000)")
	_ = fs.Parse(args)

	proj := project
	if proj == "" {
		proj = gcloud.ActiveProject(context.Background())
	}
	if proj == "" {
		fmt.Fprintln(os.Stderr, "프로젝트를 찾을 수 없습니다. -p 플래그를 쓰거나 `gcloud config set project`를 실행하세요.")
		os.Exit(1)
	}

	srv := server.New(proj, origin)
	if err := srv.ListenAndServe(addr); err != nil {
		fmt.Fprintln(os.Stderr, "서버 오류:", err)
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
