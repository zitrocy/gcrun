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
	fs.Var(&names, "s", "서비스 이름 (여러 번 지정 가능)")
	fs.Var(&names, "service", "서비스 이름 (여러 번 지정 가능)")
	fs.BoolVar(&all, "all", false, "프로젝트의 모든 서비스 진단")
	fs.StringVar(&region, "region", "", "리전 필터")
	fs.StringVar(&project, "p", "", "GCP 프로젝트 ID")
	fs.StringVar(&project, "project", "", "GCP 프로젝트 ID")
	fs.StringVar(&impersonate, "impersonate", "", "서비스 계정 임퍼소네이트")
	fs.IntVar(&window, "window", 60, "메트릭 창(분)")
	fs.StringVar(&format, "export", "md", "출력 형식: md | json")
	fs.StringVar(&outPath, "o", "", "저장할 파일 경로 (기본: 표준 출력)")
	fs.StringVar(&outPath, "out", "", "저장할 파일 경로 (기본: 표준 출력)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, `사용법: gcrun advisor [-s <service>]... [--all] [flags]

  TUI의 advisor 진단을 Markdown/JSON 리포트로 내보냅니다.

  gcrun advisor -s api --export md -o report.md
  gcrun advisor --all --export md
  gcrun advisor -s api -s worker --export json`)
		fs.PrintDefaults()
	}
	if code, ok := parseArgs(fs, args, stderr, stdout); !ok {
		return code
	}
	if len(names) == 0 && !all {
		fmt.Fprintln(stderr, "서비스를 지정하세요: gcrun advisor -s <service> 또는 --all")
		return ExitUsage
	}
	format = strings.ToLower(format)
	if format != "md" && format != "markdown" && format != "json" {
		fmt.Fprintf(stderr, "지원하지 않는 형식: %s (md | json)\n", format)
		return ExitUsage
	}
	if window <= 0 {
		window = 60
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
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	svcs, err := cli.ListServices(ctx)
	if err != nil {
		fmt.Fprintf(stderr, "✗ 서비스 목록 조회 실패: %v\n", err)
		return ExitError
	}
	targets, missing := selectServices(svcs, names, all, region)
	if len(missing) > 0 {
		fmt.Fprintf(stderr, "✗ 서비스를 찾을 수 없습니다: %s\n", strings.Join(missing, ", "))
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
			fmt.Fprintf(stderr, "⚠ %s 메트릭 없이 설정만 점검합니다: %v\n", svc.Metadata.Name, err)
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
			fmt.Fprintf(stderr, "✗ 리포트 생성 실패: %v\n", err)
			return ExitError
		}
	} else {
		payload = []byte(advisor.RenderMarkdownMulti(reports))
	}

	if outPath == "" {
		if _, err := stdout.Write(payload); err != nil {
			fmt.Fprintf(stderr, "✗ 출력 실패: %v\n", err)
			return ExitError
		}
		return ExitOK
	}
	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(stderr, "✗ 디렉터리 생성 실패: %v\n", err)
			return ExitError
		}
	}
	if err := os.WriteFile(outPath, payload, 0o644); err != nil {
		fmt.Fprintf(stderr, "✗ 파일 저장 실패: %v\n", err)
		return ExitError
	}
	fmt.Fprintf(stderr, "✔ 리포트 저장: %s (%d개 서비스, %s)\n", outPath, len(reports), strings.ToUpper(format))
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
