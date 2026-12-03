package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/zitrocy/gcrun/internal/advisor"
	"github.com/zitrocy/gcrun/internal/gcloud"
	"github.com/zitrocy/gcrun/internal/ui"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func cmdAdvisor(version string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("advisor", stderr)
	var (
		names       stringList
		all         bool
		region      string
		project     string
		impersonate string
		window      int
		format      string
		outPath     string
	)
	fs.Var(&names, "s", "Service name (repeatable)")
	fs.Var(&names, "service", "Service name (repeatable)")
	fs.BoolVar(&all, "all", false, "Diagnose every service in the project")
	fs.StringVar(&region, "region", "", "Region filter")
	fs.StringVar(&project, "p", "", "GCP project ID")
	fs.StringVar(&project, "project", "", "GCP project ID")
	fs.StringVar(&impersonate, "impersonate", "", "Impersonate a service account")
	fs.IntVar(&window, "window", 60, "Metrics window (min)")
	fs.StringVar(&format, "export", "md", "Output format: md | json")
	fs.StringVar(&outPath, "o", "", "File path to save to (default: stdout)")
	fs.StringVar(&outPath, "out", "", "File path to save to (default: stdout)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, `Usage: gcrun advisor [-s <service>]... [--all] [flags]

  Exports the TUI's advisor diagnosis as a Markdown/JSON report.

  gcrun advisor -s api --export md -o report.md
  gcrun advisor --all --export md
  gcrun advisor -s api -s worker --export json`)
		fs.PrintDefaults()
	}
	if code, ok := parseArgs(fs, args, stderr, stdout); !ok {
		return code
	}
	if len(names) == 0 && !all {
		fmt.Fprintln(stderr, "Specify a service: gcrun advisor -s <service> or --all")
		return ExitUsage
	}
	format = strings.ToLower(format)
	if format != "md" && format != "markdown" && format != "json" {
		fmt.Fprintf(stderr, "Unsupported format: %s (md | json)\n", format)
		return ExitUsage
	}
	if window <= 0 {
		window = 60
	}

	proj := resolveProject(project)
	if proj == "" {
		fmt.Fprintln(stderr, "Project not found. Pass -p or run `gcloud config set project`.")
		return ExitError
	}
	if impersonate == "" {
		impersonate = ui.LoadState().Impersonate
	}
	cli := client(proj, impersonate)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	svcs, err := cli.ListServices(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "✗ Failed to list services: %v\n", err)
		return ExitError
	}
	targets, missing := selectServices(svcs, names, all, region)
	if len(missing) > 0 {
		fmt.Fprintf(stderr, "✗ Service not found: %s\n", strings.Join(missing, ", "))
	}
	if len(targets) == 0 {
		return ExitError
	}

	align := 60
	if window > 120 {
		align = 300
	}
	reports := make([]advisor.Report, 0, len(targets))
	for _, svc := range targets {
		run, err := cli.FetchRunMetrics(ctx, svc, window, align)
		haveMetrics := err == nil
		if err != nil {
			fmt.Fprintf(stderr, "⚠ Checking config only, without %s metrics: %v\n", svc.Metadata.Name, err)
			run = gcloud.RunMetrics{WindowMin: window, AlignSec: align}
		}
		rep := advisor.Analyze(svc, run, haveMetrics, window)
		if rep.Project == "" {
			rep.Project = proj
		}
		reports = append(reports, rep)
	}

	var payload []byte
	if format == "json" {
		payload, err = advisor.RenderJSON(reports)
		if err != nil {
			fmt.Fprintf(stderr, "✗ Failed to generate report: %v\n", err)
			return ExitError
		}
	} else {
		payload = []byte(advisor.RenderMarkdownMulti(reports))
	}

	if outPath == "" {
		if _, err := stdout.Write(payload); err != nil {
			fmt.Fprintf(stderr, "✗ Print failed: %v\n", err)
			return ExitError
		}
		return ExitOK
	}
	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(stderr, "✗ Failed to create directory: %v\n", err)
			return ExitError
		}
	}
	if err := os.WriteFile(outPath, payload, 0o644); err != nil {
		fmt.Fprintf(stderr, "✗ Failed to save file: %v\n", err)
		return ExitError
	}
	fmt.Fprintf(stderr, "✔ Report saved: %s (%d services, %s)\n", outPath, len(reports), strings.ToUpper(format))
	return ExitOK
}

// selectServices filters the service list by name (repeated -s) or --all and an
// optional region. Names that match nothing are returned as missing.
func selectServices(svcs []gcloud.Service, names []string, all bool, region string) ([]gcloud.Service, []string) {
	byName := map[string]gcloud.Service{}
	for _, s := range svcs {
		if region != "" && s.Region() != region {
			continue
		}
		byName[s.Metadata.Name] = s
	}
	if all {
		out := make([]gcloud.Service, 0, len(byName))
		for _, s := range byName {
			out = append(out, s)
		}
		// stable order
		for i := 1; i < len(out); i++ {
			for j := i; j > 0 && out[j].Metadata.Name < out[j-1].Metadata.Name; j-- {
				out[j], out[j-1] = out[j-1], out[j]
			}
		}
		return out, nil
	}
	var out []gcloud.Service
	var missing []string
	for _, n := range names {
		if s, ok := byName[n]; ok {
			out = append(out, s)
		} else {
			missing = append(missing, n)
		}
	}
	return out, missing
}
