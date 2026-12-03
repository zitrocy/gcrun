package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/zitrocy/gcrun/internal/canary"
	"github.com/zitrocy/gcrun/internal/ui"
)

func cmdCanary(version string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("canary", stderr)
	var (
		service      string
		region       string
		project      string
		impersonate  string
		target       string
		stable       string
		stepsStr     string
		interval     time.Duration
		maxP95       time.Duration
		readyTimeout time.Duration
		maxErr       float64
		minReq       float64
		requireData  bool
		dryRun       bool
		asJSON       bool
	)
	fs.StringVar(&service, "s", "", "Cloud Run service name (required)")
	fs.StringVar(&service, "service", "", "Cloud Run service name (required)")
	fs.StringVar(&region, "region", "", "Region (default: from the service)")
	fs.StringVar(&project, "p", "", "GCP project ID")
	fs.StringVar(&project, "project", "", "GCP project ID")
	fs.StringVar(&impersonate, "impersonate", "", "Impersonate a service account")
	fs.StringVar(&target, "target", "", "Revision to promote (default: latest ready)")
	fs.StringVar(&stable, "stable", "", "Rollback target revision (default: current top-traffic revision)")
	fs.StringVar(&stepsStr, "steps", "10,30,100", "Traffic step % (ascending, last 100)")
	fs.DurationVar(&interval, "interval", canary.DefaultInterval, "Observe time per step")
	fs.Float64Var(&maxErr, "max-error-rate", canary.DefaultMaxErrorRate, "Rollback 5xx threshold %% (0=off)")
	fs.DurationVar(&maxP95, "max-p95", canary.DefaultMaxP95, "Rollback p95 latency threshold (0=off)")
	fs.Float64Var(&minReq, "min-requests", 0, "Below this request rate (req/s), treat as no data")
	fs.BoolVar(&requireData, "require-data", false, "Roll back instead of proceeding when metrics are missing")
	fs.DurationVar(&readyTimeout, "ready-timeout", 5*time.Minute, "Revision ready wait time")
	fs.BoolVar(&dryRun, "dry-run", false, "Print the plan only, no real traffic change")
	fs.BoolVar(&asJSON, "json", false, "Print result as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, `Usage: gcrun canary -s <service> [flags]

  Shifts traffic 10% → 30% → 100%, checking 5xx and p95 at each step, and rolls
  straight back to the previous stable revision at 100% when a threshold trips.

  gcrun canary -s api
  gcrun canary -s api --steps 5,25,100 --interval 90s --max-error-rate 2
  gcrun canary -s api --dry-run`)
		fs.PrintDefaults()
	}
	if code, ok := parseArgs(fs, args, stderr, stdout); !ok {
		return code
	}
	if service == "" {
		fmt.Fprintln(stderr, "Service name required: gcrun canary -s <service>")
		return ExitUsage
	}
	steps, err := parseSteps(stepsStr)
	if err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return ExitUsage
	}

	opt := canary.Options{
		Service:          service,
		Region:           region,
		Target:           target,
		Stable:           stable,
		Steps:            steps,
		Interval:         interval,
		MaxErrorRate:     maxErr,
		MaxP95:           maxP95,
		MinRequests:      minReq,
		RequireData:      requireData,
		DryRun:           dryRun,
		ReadinessTimeout: readyTimeout,
		Out:              stdout,
	}
	// Bad flags are a usage error: validate everything before touching gcloud.
	if err := opt.Validate(); err != nil {
		fmt.Fprintln(stderr, "Error:", err)
		return ExitUsage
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

	res, runErr := canary.Run(ctx, canary.GCloudController{Client: cli}, canary.GCloudProber{Client: cli}, opt)

	if asJSON {
		out := map[string]any{"ok": runErr == nil, "result": res}
		if runErr != nil {
			out["error"] = runErr.Error()
		}
		writeJSON(stdout, out)
	}
	if runErr != nil {
		fmt.Fprintf(stderr, "\n✗ canary aborted: %v\n", runErr)
		return ExitError
	}
	if res.RolledBack {
		fmt.Fprintf(stderr, "\n⚠ Rolled back after canary failed: %s\n", res.RollbackReason)
		fmt.Fprintf(stderr, "  Traffic rolled back to %s=100%%. Check the target revision's logs: gcrun -p %s\n", res.Stable, proj)
		return ExitError
	}
	return ExitOK
}
