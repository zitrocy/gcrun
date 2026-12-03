package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// The services table header used to overflow its pane and wrap at every
// terminal size, because the column widths were constant while the pane is a
// fraction of the terminal. serviceColumns fits them to the real width.
func TestServiceColumnsFitPane(t *testing.T) {
	for _, w := range []int{40, 50, 64, 80, 120, 200} {
		total := 0
		for _, c := range serviceColumns(w) {
			total += c.Width + 2 // lipgloss Padding(0, 1)
		}
		if total > w {
			t.Errorf("width %d: columns need %d, pane has %d", w, total, w)
		}
	}
}

func TestServicesHeaderDoesNotWrap(t *testing.T) {
	for _, tw := range []int{100, 120, 132, 150, 200} {
		m := New(gcloud.Client{Project: "p"}, "p")
		m = drive(t, m, tea.WindowSizeMsg{Width: tw, Height: 34})
		m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})
		var header string
		for _, line := range strings.Split(m.View(), "\n") {
			if strings.Contains(line, "NAME") && strings.Contains(line, "REGION") {
				header = line
				break
			}
		}
		if header == "" {
			t.Fatalf("width %d: no services header rendered", tw)
		}
		for _, want := range []string{"NAME", "REGION", "READY", "TRAFFIC"} {
			if !strings.Contains(header, want) {
				t.Errorf("width %d: header missing or truncates %q:\n%s", tw, want, header)
			}
		}
	}
}
