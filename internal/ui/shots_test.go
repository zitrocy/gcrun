package ui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// TestRenderDocShots renders the TUI's real views to ANSI text files so the
// README screenshots can be regenerated without a live GCP project. Skipped
// unless GCRUN_SHOTS names an output directory:
//
//	GCRUN_SHOTS=/tmp/shots go test ./internal/ui -run TestRenderDocShots
//	python3 scripts/render-shots.py /tmp/shots assets/shots
//
// The sample data is invented (see sampleService). Never point this at a real
// project, or service names and URLs would leak into the screenshots.
func TestRenderDocShots(t *testing.T) {
	dir := os.Getenv("GCRUN_SHOTS")
	if dir == "" {
		t.Skip("set GCRUN_SHOTS=<dir> to render documentation screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Force full color: there is no TTY under `go test`, so lipgloss would
	// otherwise strip every style and the shots would come out plain.
	lipgloss.SetColorProfile(termenv.TrueColor)

	write := func(name, body string) {
		p := filepath.Join(dir, name+".ans")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	const w, h = 150, 34
	now := time.Date(2026, 12, 3, 11, 40, 0, 0, time.UTC)
	logs := []gcloud.LogEntry{
		{Timestamp: now.Add(-9 * time.Second), Severity: "INFO", Message: "GET /v1/cart 200 in 34ms"},
		{Timestamp: now.Add(-8 * time.Second), Severity: "INFO", Message: "GET /v1/cart/items 200 in 21ms"},
		{Timestamp: now.Add(-7 * time.Second), Severity: "WARNING", Message: "upstream inventory slow: 812ms"},
		{Timestamp: now.Add(-6 * time.Second), Severity: "INFO", Message: "POST /v1/checkout 201 in 96ms"},
		{Timestamp: now.Add(-5 * time.Second), Severity: "ERROR", Message: "POST /v1/checkout 500: payment gateway timeout"},
		{Timestamp: now.Add(-4 * time.Second), Severity: "ERROR", Message: "retry 1/3 failed: context deadline exceeded"},
		{Timestamp: now.Add(-3 * time.Second), Severity: "INFO", Message: "retry 2/3 succeeded in 142ms"},
		{Timestamp: now.Add(-2 * time.Second), Severity: "INFO", Message: "GET /healthz 200 in 2ms"},
	}
	metrics := gcloud.RunMetrics{
		ReqByClass: map[string][]float64{
			"2xx": {4.1, 5.2, 6.4, 7.3, 9.1, 8.4, 7.9, 8.8, 9.6, 10.2, 9.4, 8.1},
			"4xx": {0.2, 0.1, 0.3, 0.2, 0.4, 0.3, 0.2, 0.3, 0.5, 0.4, 0.3, 0.2},
			"5xx": {0, 0, 0, 0.1, 0.6, 1.4, 0.9, 0.2, 0, 0, 0, 0},
		},
		P50:        []float64{42, 44, 41, 46, 58, 71, 63, 49, 44, 43, 42, 41},
		P95:        []float64{180, 190, 176, 205, 340, 520, 410, 240, 195, 188, 182, 179},
		P99:        []float64{420, 440, 410, 495, 820, 1240, 980, 560, 455, 430, 425, 415},
		InstActive: []float64{2, 2, 3, 3, 5, 6, 5, 4, 3, 3, 2, 2},
		InstIdle:   []float64{1, 1, 0, 1, 0, 0, 1, 1, 1, 2, 2, 2},
		CPU:        []float64{0.21, 0.24, 0.28, 0.31, 0.52, 0.68, 0.55, 0.36, 0.29, 0.26, 0.24, 0.22},
		Mem:        []float64{0.44, 0.45, 0.46, 0.48, 0.55, 0.61, 0.58, 0.5, 0.47, 0.46, 0.45, 0.44},
		AlignSec:   60, WindowMin: 60,
	}

	m := New(gcloud.Client{Project: "acme-prod"}, "acme-prod")
	m = drive(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{
		sampleService("checkout-api", true),
		sampleService("payments-worker", true),
		sampleService("image-resizer", false),
		sampleService("webhook-relay", true),
		sampleService("report-exporter", true),
		sampleService("search-indexer", true),
	}})
	m = drive(t, m, dashMetricsMsg{name: "checkout-api", gen: m.dashGen, m: metrics})
	m = drive(t, m, dashLogsMsg{name: "checkout-api", gen: m.dashGen, entries: logs})
	write("01-services", m.View())

	det := drive(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	write("02-detail", det.View())

	lv := drive(t, det, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	lv = drive(t, lv, logsMsg{entries: logs})
	write("03-logs", lv.View())

	rev := drive(t, det, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")})
	rev = drive(t, rev, revisionsMsg{revs: []gcloud.Revision{
		{Name: "checkout-api-00042-jrk", Created: now.Add(-12 * time.Minute), Ready: true, Percent: 90, CPU: "1", Memory: "512Mi"},
		{Name: "checkout-api-00041-b2d", Created: now.Add(-3 * time.Hour), Ready: true, Percent: 10, CPU: "1", Memory: "512Mi"},
		{Name: "checkout-api-00040-x9f", Created: now.Add(-28 * time.Hour), Ready: true, CPU: "1", Memory: "512Mi"},
		{Name: "checkout-api-00039-q4m", Created: now.Add(-50 * time.Hour), Ready: true, CPU: "1", Memory: "256Mi"},
	}})
	write("04-revisions", rev.View())

	dlg := drive(t, rev, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	dlg = drive(t, dlg, tea.WindowSizeMsg{Width: w, Height: 22})
	write("05-rollback", dlg.View())

	mon := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m")})
	mon = drive(t, mon, metricsMsg{m: metrics})
	mon = drive(t, mon, tea.WindowSizeMsg{Width: w, Height: 24})
	write("06-monitoring", mon.View())

	help := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	write("07-help", help.View())
}
