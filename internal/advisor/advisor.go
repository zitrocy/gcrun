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
		return "Critical"
	case SeverityWarning:
		return "Warning"
	default:
		return "Info"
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
			Message:  "Not Ready — " + svc.ReadyReason(),
			Advice:   "Check the failure with gcloud run revisions list, and roll traffic back to a previous revision if needed.",
		})
	}

	if svc.MinScale() == "0" {
		fs = append(fs, Finding{
			Severity: SeverityOK,
			Message:  "min instances 0 → cold start on the first request",
			Advice:   "For latency-sensitive services, pin --min-instances to 1 or more.",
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
					Message:  fmt.Sprintf("5xx error rate %.0f%% — critical", errRate),
					Advice:   "Suspect the latest deploy. Roll back with `gcrun canary`, or roll back to a previous stable revision from the revisions screen.",
				})
			case errRate >= 5:
				fs = append(fs, Finding{
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("5xx error rate %.0f%%", errRate),
					Advice:   "Check the logs for the common cause of the 5xx (timeout, dependency, memory).",
				})
			}
		}
		if cpu := gcloud.Last(m.CPU); cpu >= 0.8 {
			fs = append(fs, Finding{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("CPU %.0f%% — near cap", cpu*100),
				Advice:   "Consider raising the CPU limit or adjusting container concurrency.",
			})
		}
		if mem := gcloud.Last(m.Mem); mem >= 0.85 {
			fs = append(fs, Finding{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("Memory %.0f%% — near cap", mem*100),
				Advice:   "Check for a memory leak and consider raising the limit. Look for OOMKilled in the logs.",
			})
		}
		if maxS, err := strconv.Atoi(svc.MaxScale()); err == nil && maxS > 0 {
			active := gcloud.Last(m.InstActive)
			if active >= float64(maxS)*0.9 {
				fs = append(fs, Finding{
					Severity: SeverityWarning,
					Message:  fmt.Sprintf("instances %.0f/%d — near scale cap", active, maxS),
					Advice:   "Consider raising max-instances or cutting per-request time. Hitting the cap causes 429/503.",
				})
			}
		}
		if p95 := gcloud.Last(m.P95); p95 >= 5000 {
			fs = append(fs, Finding{
				Severity: SeverityWarning,
				Message:  fmt.Sprintf("p95 latency %.1fs — slow", p95/1000),
				Advice:   "Check both cold starts (min-instances) and downstream dependency latency.",
			})
		}
	}

	if svc.Template().Spec.ServiceAccountName == "" {
		fs = append(fs, Finding{
			Severity: SeverityOK,
			Message:  "Using the default service account — a dedicated SA is recommended",
			Advice:   "Specify a dedicated least-privilege service account (--service-account).",
		})
	}

	if len(fs) == 0 {
		fs = append(fs, Finding{
			Severity: SeverityOK,
			Message:  "Nothing notable ✓",
			Advice:   "Nothing in the current config or recent metrics needs action.",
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
		Counts:      map[string]int{"Critical": 0, "Warning": 0, "Info": 0},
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
			case strings.HasPrefix(f.Message, "Not Ready"):
				out = append(out, "Check the failed revision's logs and events, and roll back to the previous stable revision.")
			case strings.HasPrefix(f.Message, "5xx"):
				out = append(out, "Check the logs for the cause of the 5xx, and auto-roll-back with `gcrun canary` if needed.")
			}
		}
	}
	if rep.Worst == SeverityOK {
		out = append(out, "Nothing needs action. Keep your regular review cadence.")
	}
	return out
}

// RenderMarkdown renders one report as a Markdown document.
func RenderMarkdown(rep Report) string {
	var b strings.Builder
	title := rep.Service
	if title == "" {
		title = "(no services)"
	}
	fmt.Fprintf(&b, "# gcrun advisor report — `%s`\n\n", title)
	b.WriteString("| Field | Value |\n|---|---|\n")
	row := func(k, v string) {
		if v == "" {
			v = "—"
		}
		fmt.Fprintf(&b, "| %s | %s |\n", k, mdEscape(v))
	}
	row("Service", rep.Service)
	row("Project", rep.Project)
	row("Region", rep.Region)
	row("URL", rep.URL)
	row("Image", rep.Image)
	row("Ready", boolText(rep.Ready))
	row("Analyzed at", rep.GeneratedAt.Format("2006-01-02 15:04:05 MST"))
	if rep.Metrics {
		row("Metrics window", fmt.Sprintf("Last %d min", rep.WindowMin))
	} else {
		row("Metrics window", "No metrics (config check only)")
	}
	b.WriteString("\n## Summary\n\n")
	fmt.Fprintf(&b, "- critical %d · warning %d · info %d\n", rep.Counts["Critical"], rep.Counts["Warning"], rep.Counts["Info"])
	if top := topFinding(rep); top != nil {
		fmt.Fprintf(&b, "- Top: %s %s\n", top.Severity.Icon(), top.Message)
	}
	b.WriteString("\n## Diagnosis\n\n")
	b.WriteString("| # | Severity | Finding | Recommendation |\n|---|--------|------|------|\n")
	for i, f := range rep.Findings {
		fmt.Fprintf(&b, "| %d | %s %s | %s | %s |\n", i+1, f.Severity.Icon(), f.Severity.Label(), mdEscape(f.Message), mdEscape(f.Advice))
	}
	if len(rep.NextSteps) > 0 {
		b.WriteString("\n## Next steps\n\n")
		for _, s := range rep.NextSteps {
			fmt.Fprintf(&b, "- %s\n", s)
		}
	}
	b.WriteString("\n---\n\n")
	fmt.Fprintf(&b, "Generated: gcrun advisor (Pro) · %s\n", rep.GeneratedAt.Format(time.RFC3339))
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
	fmt.Fprintf(&b, "# gcrun advisor report — %d services\n\n", len(sorted))
	b.WriteString("| Service | Critical | Warning | Info | Top |\n|---|---|---|---|---|\n")
	for _, r := range sorted {
		top := "—"
		if t := topFinding(r); t != nil {
			top = t.Message
		}
		fmt.Fprintf(&b, "| `%s` | %d | %d | %d | %s |\n", r.Service, r.Counts["Critical"], r.Counts["Warning"], r.Counts["Info"], mdEscape(top))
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
		return "Yes"
	}
	return "No"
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
