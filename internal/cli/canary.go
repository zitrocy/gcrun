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
	fs.StringVar(&service, "s", "", "Cloud Run 서비스 이름 (필수)")
	fs.StringVar(&service, "service", "", "Cloud Run 서비스 이름 (필수)")
	fs.StringVar(&region, "region", "", "리전 (기본: 서비스에서 확인)")
	fs.StringVar(&project, "p", "", "GCP 프로젝트 ID")
	fs.StringVar(&project, "project", "", "GCP 프로젝트 ID")
	fs.StringVar(&impersonate, "impersonate", "", "서비스 계정 임퍼소네이트")
	fs.StringVar(&target, "target", "", "승격할 리비전 (기본: latest ready)")
	fs.StringVar(&stable, "stable", "", "롤백 대상 리비전 (기본: 현재 트래픽 최대 리비전)")
	fs.StringVar(&stepsStr, "steps", "10,30,100", "트래픽 단계 % (오름차순, 마지막 100)")
	fs.DurationVar(&interval, "interval", canary.DefaultInterval, "각 단계 관찰 시간")
	fs.Float64Var(&maxErr, "max-error-rate", canary.DefaultMaxErrorRate, "롤백 5xx 임계치 %% (0=비활성)")
	fs.DurationVar(&maxP95, "max-p95", canary.DefaultMaxP95, "롤백 p95 지연 임계치 (0=비활성)")
	fs.Float64Var(&minReq, "min-requests", 0, "이 요청량(req/s) 미만이면 데이터 없음으로 간주")
	fs.BoolVar(&requireData, "require-data", false, "메트릭이 없으면 진행 대신 롤백")
	fs.DurationVar(&readyTimeout, "ready-timeout", 5*time.Minute, "리비전 준비 대기 시간")
	fs.BoolVar(&dryRun, "dry-run", false, "실제 트래픽 변경 없이 계획만 출력")
	fs.BoolVar(&asJSON, "json", false, "결과를 JSON으로 출력")
	fs.Usage = func() {
		fmt.Fprintln(stderr, `사용법: gcrun canary -s <service> [flags]

  트래픽을 10% → 30% → 100% 로 올리며 각 단계에서 5xx·p95를 검사하고,
  임계치를 넘으면 이전 안정 리비전으로 즉시 100% 롤백합니다.

  gcrun canary -s api
  gcrun canary -s api --steps 5,25,100 --interval 90s --max-error-rate 2
  gcrun canary -s api --dry-run`)
		fs.PrintDefaults()
	}
	if code, ok := parseArgs(fs, args, stderr, stdout); !ok {
		return code
	}
	if service == "" {
		fmt.Fprintln(stderr, "서비스 이름이 필요합니다: gcrun canary -s <service>")
		return ExitUsage
	}
	steps, err := parseSteps(stepsStr)
	if err != nil {
		fmt.Fprintln(stderr, "오류:", err)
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
		fmt.Fprintln(stderr, "오류:", err)
		return ExitUsage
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
		fmt.Fprintf(stderr, "\n✗ canary 중단: %v\n", runErr)
		return ExitError
	}
	if res.RolledBack {
		fmt.Fprintf(stderr, "\n⚠ 카나리 실패로 롤백했습니다: %s\n", res.RollbackReason)
		fmt.Fprintf(stderr, "  트래픽은 %s=100%% 로 되돌렸습니다. 대상 리비전 로그를 확인하세요: gcrun -p %s\n", res.Stable, proj)
		return ExitError
	}
	return ExitOK
}
