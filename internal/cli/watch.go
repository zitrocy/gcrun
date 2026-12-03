package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/zitrocy/gcrun/internal/ui"
	"github.com/zitrocy/gcrun/internal/watch"
)

func cmdWatch(version string, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("watch", stderr)
	var (
		service     string
		region      string
		project     string
		impersonate string
		interval    time.Duration
		cooldown    time.Duration
		window      int
		maxErr      float64
		critErr     float64
		maxP95      time.Duration
		spike       float64
		ceiling     float64
		minReq      float64
		once        bool
		failOnAlert bool
		asJSON      bool
		slackURL    string
		discordURL  string
		genericURL  string
	)
	fs.StringVar(&service, "s", "", "Cloud Run service name (required)")
	fs.StringVar(&service, "service", "", "Cloud Run service name (required)")
	fs.StringVar(&region, "region", "", "Region")
	fs.StringVar(&project, "p", "", "GCP project ID")
	fs.StringVar(&project, "project", "", "GCP project ID")
	fs.StringVar(&impersonate, "impersonate", "", "Impersonate a service account")
	fs.DurationVar(&interval, "interval", 30*time.Second, "Sample interval")
	fs.DurationVar(&cooldown, "cooldown", 10*time.Minute, "Min interval between alerts for the same rule")
	fs.IntVar(&window, "window", 5, "Metrics window (min)")
	fs.Float64Var(&maxErr, "max-error-rate", 5, "5xx warning threshold %%")
	fs.Float64Var(&critErr, "critical-error-rate", 20, "5xx critical threshold %%")
	fs.DurationVar(&maxP95, "max-p95", 5*time.Second, "p95 warning threshold (0=off)")
	fs.Float64Var(&spike, "instance-spike", 2, "Instance spike multiple vs previous (0=off)")
	fs.Float64Var(&ceiling, "instance-ceiling", 0.9, "Warn ratio vs max instances (0=off)")
	fs.Float64Var(&minReq, "min-requests", 0.05, "Below this request rate (req/s), ignore the 5xx rule")
	fs.BoolVar(&once, "once", false, "Check once and exit (for cron)")
	fs.BoolVar(&failOnAlert, "fail-on-alert", false, "Exit code 1 if --once finds an alert")
	fs.BoolVar(&asJSON, "json", false, "Print --once result as JSON")
	fs.StringVar(&slackURL, "slack-url", "", "Slack Incoming Webhook URL")
	fs.StringVar(&discordURL, "discord-url", "", "Discord Webhook URL")
	fs.StringVar(&genericURL, "webhook-url", "", "Generic JSON webhook URL")
	fs.Usage = func() {
		fmt.Fprintln(stderr, `Usage: gcrun watch -s <service> [flags]

  Watches 5xx spikes, instance spikes and Ready flapping and notifies via
  Slack/Discord/JSON webhooks. The same rule is not re-sent during the cooldown.

  gcrun watch -s api --slack-url https://hooks.slack.com/...
  gcrun watch -s api --discord-url https://discord.com/api/webhooks/... --interval 60s
  gcrun watch -s api --once --json --fail-on-alert

  Env vars: GCRUN_SLACK_WEBHOOK / GCRUN_DISCORD_WEBHOOK / GCRUN_WEBHOOK_URL`)
		fs.PrintDefaults()
	}
	if code, ok := parseArgs(fs, args, stderr, stdout); !ok {
		return code
	}
	if service == "" {
		fmt.Fprintln(stderr, "Service name required: gcrun watch -s <service>")
		return ExitUsage
	}
	if asJSON && !once {
		fmt.Fprintln(stderr, "Use --json together with --once.")
		return ExitUsage
	}

	if slackURL == "" {
		slackURL = firstEnv("GCRUN_SLACK_WEBHOOK", "GCRUN_SLACK_WEBHOOK_URL")
	}
	if discordURL == "" {
		discordURL = firstEnv("GCRUN_DISCORD_WEBHOOK", "GCRUN_DISCORD_WEBHOOK_URL")
	}
	if genericURL == "" {
		genericURL = firstEnv("GCRUN_WEBHOOK_URL", "GCRUN_GENERIC_WEBHOOK")
	}
	notifiers := watch.ParseNotifiers(slackURL, discordURL, genericURL)
	if len(notifiers) == 0 {
		fmt.Fprintln(stderr, "⚠ No webhook configured — console output only (--slack-url / --discord-url / --webhook-url).")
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

	w := watch.NewWatcher(service, watch.GCloudSampler{Client: cli, WindowMin: window}, notifiers)
	w.Region = region
	w.Cooldown = cooldown
	w.Rules = watch.Rules{
		MaxErrorRate:       maxErr,
		CriticalErrorRate:  critErr,
		MaxP95:             maxP95,
		InstanceSpikeRatio: spike,
		InstanceCeiling:    ceiling,
		MinRequests:        minReq,
	}
	if asJSON {
		w.Out = stderr
	} else {
		w.Out = stdout
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	if once {
		alerts, err := w.CheckOnce(ctx)
		if err != nil {
			if asJSON {
				writeJSON(stdout, map[string]any{"ok": false, "error": err.Error()})
			} else {
				fmt.Fprintf(stderr, "✗ Check failed: %v\n", err)
			}
			return ExitError
		}
		if asJSON {
			writeJSON(stdout, map[string]any{"ok": true, "service": service, "alerts": alerts, "count": len(alerts)})
		} else if len(alerts) == 0 {
			fmt.Fprintln(stdout, "✓ no alerts")
		}
		if failOnAlert && len(alerts) > 0 {
			return ExitError
		}
		return ExitOK
	}

	if err := w.Run(ctx, interval, false); err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "✗ watch aborted: %v\n", err)
		return ExitError
	}
	return ExitOK
}
