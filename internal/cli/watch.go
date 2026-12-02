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
	fs.StringVar(&service, "s", "", "Cloud Run 서비스 이름 (필수)")
	fs.StringVar(&service, "service", "", "Cloud Run 서비스 이름 (필수)")
	fs.StringVar(&region, "region", "", "리전")
	fs.StringVar(&project, "p", "", "GCP 프로젝트 ID")
	fs.StringVar(&project, "project", "", "GCP 프로젝트 ID")
	fs.StringVar(&impersonate, "impersonate", "", "서비스 계정 임퍼소네이트")
	fs.DurationVar(&interval, "interval", 30*time.Second, "샘플 간격")
	fs.DurationVar(&cooldown, "cooldown", 10*time.Minute, "같은 규칙 알림 최소 간격")
	fs.IntVar(&window, "window", 5, "메트릭 조회 창(분)")
	fs.Float64Var(&maxErr, "max-error-rate", 5, "5xx 경고 임계치 %%")
	fs.Float64Var(&critErr, "critical-error-rate", 20, "5xx 심각 임계치 %%")
	fs.DurationVar(&maxP95, "max-p95", 5*time.Second, "p95 경고 임계치 (0=비활성)")
	fs.Float64Var(&spike, "instance-spike", 2, "직전 대비 인스턴스 급등 배수 (0=비활성)")
	fs.Float64Var(&ceiling, "instance-ceiling", 0.9, "max instances 대비 경고 비율 (0=비활성)")
	fs.Float64Var(&minReq, "min-requests", 0.05, "이 요청량(req/s) 미만이면 5xx 규칙 무시")
	fs.BoolVar(&once, "once", false, "한 번만 검사하고 종료 (cron 용)")
	fs.BoolVar(&failOnAlert, "fail-on-alert", false, "--once 에서 알림이 있으면 종료 코드 1")
	fs.BoolVar(&asJSON, "json", false, "--once 결과를 JSON으로 출력")
	fs.StringVar(&slackURL, "slack-url", "", "Slack Incoming Webhook URL")
	fs.StringVar(&discordURL, "discord-url", "", "Discord Webhook URL")
	fs.StringVar(&genericURL, "webhook-url", "", "일반 JSON 웹훅 URL")
	fs.Usage = func() {
		fmt.Fprintln(stderr, `사용법: gcrun watch -s <service> [flags]

  5xx 급등·인스턴스 급등·Ready 이탈을 감시하고 Slack/Discord/JSON 웹훅으로
  알립니다. 같은 규칙은 쿨다운 동안 다시 보내지 않습니다.

  gcrun watch -s api --slack-url https://hooks.slack.com/...
  gcrun watch -s api --discord-url https://discord.com/api/webhooks/... --interval 60s
  gcrun watch -s api --once --json --fail-on-alert

  환경변수: GCRUN_SLACK_WEBHOOK / GCRUN_DISCORD_WEBHOOK / GCRUN_WEBHOOK_URL`)
		fs.PrintDefaults()
	}
	if code, ok := parseArgs(fs, args, stderr, stdout); !ok {
		return code
	}
	if service == "" {
		fmt.Fprintln(stderr, "서비스 이름이 필요합니다: gcrun watch -s <service>")
		return ExitUsage
	}
	if asJSON && !once {
		fmt.Fprintln(stderr, "--json 은 --once 와 함께 사용하세요.")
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
		fmt.Fprintln(stderr, "⚠ 웹훅이 지정되지 않았습니다 — 콘솔 출력만 합니다 (--slack-url / --discord-url / --webhook-url).")
	}

	proj := resolveProject(project)
	if proj == "" {
		fmt.Fprintln(stderr, "프로젝트를 찾을 수 없습니다. -p 플래그를 쓰거나 `gcloud config set project`를 실행하세요.")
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
				fmt.Fprintf(stderr, "✗ 검사 실패: %v\n", err)
			}
			return ExitError
		}
		if asJSON {
			writeJSON(stdout, map[string]any{"ok": true, "service": service, "alerts": alerts, "count": len(alerts)})
		} else if len(alerts) == 0 {
			fmt.Fprintln(stdout, "✓ 알림 없음")
		}
		if failOnAlert && len(alerts) > 0 {
			return ExitError
		}
		return ExitOK
	}

	if err := w.Run(ctx, interval, false); err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "✗ watch 중단: %v\n", err)
		return ExitError
	}
	return ExitOK
}
