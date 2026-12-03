package advisor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

func testService() gcloud.Service {
	var s gcloud.Service
	s.Metadata.Name = "api"
	s.Metadata.Namespace = "demo-proj"
	s.Metadata.Labels = map[string]string{"cloud.googleapis.com/location": "asia-northeast3"}
	s.Spec.Template.Metadata.Annotations = map[string]string{
		"autoscaling.knative.dev/minScale": "1",
		"autoscaling.knative.dev/maxScale": "10",
	}
	s.Spec.Template.Spec.ServiceAccountName = "api-sa@demo-proj.iam.gserviceaccount.com"
	s.Spec.Template.Spec.Containers = []gcloud.Container{{Image: "gcr.io/demo/api:v2"}}
	s.Status.URL = "https://api.example.dev"
	s.Status.Conditions = []gcloud.Condition{{Type: "Ready", Status: "True"}}
	return s
}

func healthyMetrics() gcloud.RunMetrics {
	return gcloud.RunMetrics{
		ReqByClass: map[string][]float64{"2xx": {100}, "5xx": {0}},
		P50:        []float64{20}, P95: []float64{180}, P99: []float64{400},
		InstActive: []float64{2}, InstIdle: []float64{0},
		CPU: []float64{0.2}, Mem: []float64{0.3},
		WindowMin: 60,
	}
}

func TestAnalyzeNotReadyIsCritical(t *testing.T) {
	svc := testService()
	svc.Status.Conditions = []gcloud.Condition{{Type: "Ready", Status: "False", Reason: "RevisionFailed"}}
	rep := Analyze(svc, gcloud.RunMetrics{}, false, 0)
	if rep.Worst != SeverityCritical {
		t.Fatalf("worst = %d, want critical", rep.Worst)
	}
	if rep.Findings[0].Severity != SeverityCritical || !strings.Contains(rep.Findings[0].Message, "RevisionFailed") {
		t.Fatalf("first finding should be the readiness failure: %+v", rep.Findings[0])
	}
	if len(rep.NextSteps) == 0 {
		t.Fatal("a critical finding should produce a next step")
	}
	if rep.Service != "api" || rep.Region != "asia-northeast3" || rep.Project != "demo-proj" {
		t.Fatalf("report metadata wrong: %+v", rep)
	}
}

func TestAnalyzeHealthy(t *testing.T) {
	rep := Analyze(testService(), healthyMetrics(), true, 60)
	if rep.Worst != SeverityOK {
		t.Fatalf("healthy service should have no warnings: %+v", rep.Findings)
	}
	if len(rep.Findings) != 1 || !strings.Contains(rep.Findings[0].Message, "Nothing notable") {
		t.Fatalf("expected the all-clear finding: %+v", rep.Findings)
	}
	if rep.Metrics != true || rep.WindowMin != 60 {
		t.Fatalf("metrics context lost: %+v", rep)
	}
}

func TestAnalyzeMetricsFindings(t *testing.T) {
	m := healthyMetrics()
	m.ReqByClass = map[string][]float64{"2xx": {90}, "5xx": {30}} // 25%
	m.CPU = []float64{0.9}
	m.Mem = []float64{0.9}
	m.InstActive = []float64{9}
	m.P95 = []float64{6000}
	rep := Analyze(testService(), m, true, 60)

	if rep.Counts["Critical"] != 1 {
		t.Fatalf("expected one critical (5xx), got %v", rep.Counts)
	}
	if rep.Counts["Warning"] != 4 {
		t.Fatalf("expected cpu/mem/instances/p95 warnings, got %v", rep.Counts)
	}
	var sawError, sawP95 bool
	for _, f := range rep.Findings {
		if strings.Contains(f.Message, "5xx error rate 25%") {
			sawError = true
			if f.Advice == "" {
				t.Fatal("5xx finding should carry advice")
			}
		}
		if strings.Contains(f.Message, "p95") {
			sawP95 = true
		}
	}
	if !sawError || !sawP95 {
		t.Fatalf("missing expected findings: %+v", rep.Findings)
	}
}

func TestAnalyzeColdStartAndDefaultSA(t *testing.T) {
	svc := testService()
	delete(svc.Spec.Template.Metadata.Annotations, "autoscaling.knative.dev/minScale")
	svc.Spec.Template.Spec.ServiceAccountName = ""
	rep := Analyze(svc, gcloud.RunMetrics{}, false, 0)
	var cold, sa bool
	for _, f := range rep.Findings {
		if strings.Contains(f.Message, "cold start") {
			cold = true
		}
		if strings.Contains(f.Message, "default service account") {
			sa = true
		}
	}
	if !cold || !sa {
		t.Fatalf("expected cold-start and default-SA info: %+v", rep.Findings)
	}
	if rep.Worst != SeverityOK {
		t.Fatalf("info findings must not raise severity: %d", rep.Worst)
	}
}

func TestRenderMarkdown(t *testing.T) {
	m := healthyMetrics()
	m.ReqByClass = map[string][]float64{"5xx": {40}}
	m.P95 = []float64{8000}
	rep := Analyze(testService(), m, true, 60)
	md := RenderMarkdown(rep)

	for _, want := range []string{
		"# gcrun advisor report — `api`",
		"| Service | api |",
		"| Project | demo-proj |",
		"| Region | asia-northeast3 |",
		"| Image | gcr.io/demo/api:v2 |",
		"## Summary",
		"- critical 1 · warning 1 · info 0",
		"## Diagnosis",
		"| # | Severity | Finding | Recommendation |",
		"| 1 | 🔴 Critical | 5xx error rate 100% — critical |",
		"## Next steps",
		"gcrun advisor (Pro)",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestRenderMarkdownEscapesTablePipes(t *testing.T) {
	rep := Report{
		Service:     "api",
		GeneratedAt: time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC),
		Counts:      map[string]int{"Critical": 0, "Warning": 0, "Info": 1},
		Findings:    []Finding{{Severity: SeverityOK, Message: "a|b", Advice: "c|d"}},
	}
	md := RenderMarkdown(rep)
	if strings.Contains(md, "| a|b |") {
		t.Fatalf("pipe in a cell must be escaped:\n%s", md)
	}
	if !strings.Contains(md, `a\|b`) {
		t.Fatalf("expected escaped pipe:\n%s", md)
	}
}

func TestRenderMarkdownNoServiceName(t *testing.T) {
	md := RenderMarkdown(Report{GeneratedAt: time.Now(), Findings: []Finding{{Message: "x"}}})
	if !strings.Contains(md, "(no services)") {
		t.Fatalf("empty service should render a placeholder:\n%s", md)
	}
}

func TestRenderMarkdownMultiSortsBySeverity(t *testing.T) {
	critical := Analyze(func() gcloud.Service {
		s := testService()
		s.Metadata.Name = "z-critical"
		s.Status.Conditions = []gcloud.Condition{{Type: "Ready", Status: "False", Reason: "Failed"}}
		return s
	}(), gcloud.RunMetrics{}, false, 0)
	clean := Analyze(func() gcloud.Service {
		s := testService()
		s.Metadata.Name = "a-clean"
		return s
	}(), healthyMetrics(), true, 60)

	md := RenderMarkdownMulti([]Report{clean, critical})
	if !strings.Contains(md, "# gcrun advisor report — 2 services") {
		t.Fatalf("missing multi header:\n%s", md)
	}
	firstSection := strings.Index(md, "`z-critical`")
	secondSection := strings.Index(md, "`a-clean`")
	if firstSection < 0 || secondSection < 0 || firstSection > secondSection {
		t.Fatalf("critical service should come first (z=%d a=%d):\n%s", firstSection, secondSection, md)
	}
}

func TestRenderJSON(t *testing.T) {
	reps := []Report{Analyze(testService(), healthyMetrics(), true, 60)}
	b, err := RenderJSON(reps)
	if err != nil {
		t.Fatal(err)
	}
	var back []Report
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("json round-trip: %v", err)
	}
	if len(back) != 1 || back[0].Service != "api" || len(back[0].Findings) == 0 {
		t.Fatalf("unexpected json: %s", b)
	}
}
