// Package advisor holds the Trusted-Advisor-style checks for a Cloud Run
// service and renders them as a Markdown report. The TUI and
// `gcrun advisor --export md` share this one implementation, so the screen and
// the exported report never disagree.
package advisor

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// Severity of a finding: 2 critical, 1 warning, 0 info/ok.
type Severity int

const (
	SeverityOK       Severity = 0
	SeverityWarning  Severity = 1
	SeverityCritical Severity = 2
)

// Label is the Korean severity name.
func (s Severity) Label() string {
	switch s {
	case SeverityCritical:
		return "심각"
	case SeverityWarning:
		return "경고"
	default:
		return "정보"
	}
}

// Icon is the markdown emoji for a severity.
func (s Severity) Icon() string {
	switch s {
	case SeverityCritical:
		return "🔴"
	case SeverityWarning:
		return "🟡"
	default:
		return "🟢"
	}
}

// Finding is one check result.
type Finding struct {
	Severity Severity `json:"severity"`
	Label    string   `json:"label"`
	Message  string   `json:"message"`
	Advice   string   `json:"advice,omitempty"`
}

// Report is the full diagnosis of one service.
type Report struct {
	Service     string         `json:"service"`
	Project     string         `json:"project,omitempty"`
	Region      string         `json:"region,omitempty"`
	URL         string         `json:"url,omitempty"`
	Image       string         `json:"image,omitempty"`
	Ready       bool           `json:"ready"`
	GeneratedAt time.Time      `json:"generatedAt"`
	WindowMin   int            `json:"windowMin"`
	Metrics     bool           `json:"metrics"`
	Findings    []Finding      `json:"findings"`
	Counts      map[string]int `json:"counts"`
	Worst       Severity       `json:"worst"`
	NextSteps   []string       `json:"nextSteps,omitempty"`
}

// Analyze runs the checks. haveMetrics selects whether metric-based checks are
// meaningful (the TUI passes false before the first fetch).
func Analyze(svc gcloud.Service, m gcloud.RunMetrics, haveMetrics bool, windowMin int) Report {
	var fs []Finding

	if !svc.Ready() {
		fs = append(fs, Finding{
			Severity: SeverityCritical,
			Message:  "Ready 아님 — " + svc.ReadyReason(),
			Advice:   "gcloud run revisions list 로 실패 원인을 확인하고, 필요하면 이전 리비전으로 트래픽을 되돌리세요.",
		})
	}

	if svc.MinScale() == "0" {
		fs = append(fs, Finding{
			Severity: SeverityOK,
			Message:  "min instances 0 → 첫 요청 콜드스타트 발생",
			Advice:   "지연에 민감한 서비스라면 --min-instances 1 이상으로 고정하세요.",
		})
	}

	if haveMetrics {
		total := gcloud.SumLast(m.ReqByClass)
		if total > 0 {
			errRate := gcloud.Last(m.ReqByClass["5xx"]) / total * 100
			switch {
			case errRate >= 20:
				fs = append(fs, Finding{
					Severity: SeverityCritical,
					Message:  fmt.Sprintf("5xx 에러율 %.0f%% — 심각", errRate),
					Advice:   "최근 배포를 의심하세요. `gcrun canary` 로 되돌리거나 리비전 화면에서 이전 안정 리비전으로 롤백하세요.",
				})
			case errRate >= 5:
				fs = append(fs, Finding{
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("5xx 에러율 %.0f%%", errRate),
					Advice:   "로그에서 5xx 응답의 공통 원인(타임아웃·의존성·메모리)을 확인하세요.",
				})
			}
		}
		if cpu := gcloud.Last(m.CPU); cpu >= 0.8 {
			fs = append(fs, Finding{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("CPU %.0f%% — 상한 근접", cpu*100),
				Advice:   "CPU limit 상향 또는 동시성(container concurrency) 조정을 검토하세요.",
			})
		}
		if mem := gcloud.Last(m.Mem); mem >= 0.85 {
			fs = append(fs, Finding{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("메모리 %.0f%% — 상한 근접", mem*100),
				Advice:   "메모리 누수 여부를 확인하고 limit 상향을 검토하세요. OOMKilled 로그가 있는지 보세요.",
			})
		}
		if maxS, err := strconv.Atoi(svc.MaxScale()); err == nil && maxS > 0 {
			active := gcloud.Last(m.InstActive)
			if active >= float64(maxS)*0.9 {
				fs = append(fs, Finding{
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("인스턴스 %.0f/%d — 스케일 상한 근접", active, maxS),
					Advice:   "max-instances 상향 또는 요청당 처리 시간 단축을 검토하세요. 상한에 닿으면 429/503 이 발생합니다.",
				})
			}
		}
		if p95 := gcloud.Last(m.P95); p95 >= 5000 {
			fs = append(fs, Finding{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("p95 지연 %.1fs — 느림", p95/1000),
				Advice:   "콜드스타트(min-instances)와 하위 의존성 지연을 함께 확인하세요.",
			})
		}
	}

	if svc.Template().Spec.ServiceAccountName == "" {
		fs = append(fs, Finding{
			Severity: SeverityOK,
			Message:  "기본 서비스계정 사용 — 전용 SA 권장",
			Advice:   "최소 권한의 전용 서비스 계정을 지정하세요 (--service-account).",
		})
	}

	if len(fs) == 0 {
		fs = append(fs, Finding{
			Severity: SeverityOK,
			Message:  "특이사항 없음 ✓",
			Advice:   "현재 설정과 최근 메트릭에서 조치가 필요한 항목이 없습니다.",
		})
	}
	for i := range fs {
		fs[i].Label = fs[i].Severity.Label()
	}

	rep := Report{
		Service:     svc.Metadata.Name,
		Project:     projectOf(svc),
		Region:      svc.Region(),
		URL:         svc.Status.URL,
		Image:       svc.Image(),
		Ready:       svc.Ready(),
		GeneratedAt: time.Now(),
		WindowMin:   windowMin,
		Metrics:     haveMetrics,
		Findings:    fs,
		Counts:      map[string]int{"심각": 0, "경고": 0, "정보": 0},
	}
	for _, f := range fs {
		rep.Counts[f.Severity.Label()]++
		if f.Severity > rep.Worst {
			rep.Worst = f.Severity
		}
	}
	rep.NextSteps = nextSteps(rep)
	return rep
}

// projectOf recovers the project id from the service metadata when present.
func projectOf(svc gcloud.Service) string {
	if svc.Metadata.Namespace != "" {
		return svc.Metadata.Namespace
	}
	return ""
}

func nextSteps(rep Report) []string {
	var out []string
	for _, f := range rep.Findings {
		if f.Severity == SeverityCritical {
			switch {
			case strings.HasPrefix(f.Message, "Ready"):
				out = append(out, "실패한 리비전의 로그와 이벤트를 확인하고 이전 안정 리비전으로 롤백하세요.")
			case strings.HasPrefix(f.Message, "5xx"):
				out = append(out, "5xx 원인을 로그에서 확인하고, 필요하면 `gcrun canary` 로 자동 롤백 하세요.")
			}
		}
	}
	if rep.Worst == SeverityOK {
		out = append(out, "조치 필요 항목이 없습니다. 정기 점검 주기를 유지하세요.")
	}
	return out
}

// RenderMarkdown renders one report as a Markdown document.
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	title := rep.Service
	if title == "" {
		title = "(서비스 없음)"
	}
	fmt.Fprintf(&b, "# gcrun advisor 리포트 — `%s`\n\n", title)
	b.WriteString("| 항목 | 값 |\n|---|---|\n")
	row := func(k, v string) {
		if v == "" {
			v = "—"
		}
		fmt.Fprintf(&b, "| %s | %s |\n", k, mdEscape(v))
	}
	row("서비스", rep.Service)
	row("프로젝트", rep.Project)
	row("리전", rep.Region)
	row("URL", rep.URL)
	row("이미지", rep.Image)
	row("Ready", boolText(rep.Ready))
	row("분석 시각", rep.GeneratedAt.Format("2006-01-02 15:04:05 MST"))
	if rep.Metrics {
		row("메트릭 창", fmt.Sprintf("최근 %d분", rep.WindowMin))
	} else {
		row("메트릭 창", "메트릭 없음 (설정만 점검)")
	}
	b.WriteString("\n## 요약\n\n")
	fmt.Fprintf(&b, "- 심각 %d · 경고 %d · 정보 %d\n", rep.Counts["심각"], rep.Counts["경고"], rep.Counts["정보"])
	if top := topFinding(rep); top != nil {
		fmt.Fprintf(&b, "- 최우선: %s %s\n", top.Severity.Icon(), top.Message)
	}
	b.WriteString("\n## 진단 결과\n\n")
	b.WriteString("| # | 심각도 | 발견 | 권고 |\n|---|--------|------|------|\n")
	for i, f := range rep.Findings {
		fmt.Fprintf(&b, "| %d | %s %s | %s | %s |\n", i+1, f.Severity.Icon(), f.Severity.Label(), mdEscape(f.Message), mdEscape(f.Advice))
	}
	if len(rep.NextSteps) > 0 {
		b.WriteString("\n## 다음 단계\n\n")
		for _, s := range rep.NextSteps {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	b.WriteString("\n---\n\n")
	fmt.Fprintf(&b, "생성: gcrun advisor (Pro) · %s\n", rep.GeneratedAt.Format(time.RFC3339))
	return b.String()
}

func topFinding(rep Report) *Finding {
	var best *Finding
	for i := range rep.Findings {
		if best == nil || rep.Findings[i].Severity > best.Severity {
			best = &rep.Findings[i]
		}
	}
	return best
}

// RenderMarkdownMulti renders several services into one document, critical
// services first.
func RenderMarkdownMulti(reps []Report) string {
	sorted := append([]Report(nil), reps...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Worst != sorted[j].Worst {
			return sorted[i].Worst > sorted[j].Worst
		}
		return sorted[i].Service < sorted[j].Service
	})
	if len(sorted) == 1 {
		return RenderMarkdown(sorted[0])
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# gcrun advisor 리포트 — 서비스 %d개\n\n", len(sorted))
	b.WriteString("| 서비스 | 심각 | 경고 | 정보 | 최우선 |\n|---|---|---|---|---|\n")
	for _, r := range sorted {
		top := "—"
		if t := topFinding(r); t != nil {
			top = t.Message
		}
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %s |\n", r.Service, r.Counts["심각"], r.Counts["경고"], r.Counts["정보"], mdEscape(top))
	}
	for _, r := range sorted {
		b.WriteString("\n---\n\n")
		b.WriteString(strings.TrimSuffix(RenderMarkdown(r), "\n"))
		b.WriteString("\n")
	}
	return b.String()
}

// RenderJSON renders reports as indented JSON.
func RenderJSON(reps []Report) ([]byte, error) {
	return json.MarshalIndent(reps, "", "  ")
}

func boolText(v bool) string {
	if v {
		return "예"
	}
	return "아니오"
}

// mdEscape keeps table cells from breaking on pipes and newlines.
func mdEscape(s string) string {
	if s == "" {
		return "—"
	}
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "\n", "<br>")
	return s
}
