package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// latestTrafficPercent returns the % of traffic going to the latest revision.
func latestTrafficPercent(s gcloud.Service) int {
	for _, t := range s.Status.Traffic {
		if t.LatestRevision || t.RevisionName == s.Status.LatestReadyRevisionName {
			return t.Percent
		}
	}
	return 0
}

func imageTag(image string) string {
	if i := strings.LastIndex(image, ":"); i >= 0 {
		return image[i+1:]
	}
	if i := strings.LastIndex(image, "/"); i >= 0 {
		return image[i+1:]
	}
	return image
}

// serviceColumns sizes the services table to the width it is actually given.
//
// bubbles/table pads every cell with one space on each side, so the columns
// must fit in width-2*len(cols). With fixed widths the header overflowed its
// pane and wrapped ("TRAFFIC" and the rule below it dropped onto their own
// lines) at every terminal size, because the pane is a fraction of the
// terminal while the columns were constant. NAME gives up width first (it is
// the roomiest relative to its content); REGION gives up last, since
// "asia-northeast3" needs all 15 characters to stay readable.
func serviceColumns(width int) []table.Column {
	const pad = 2 // lipgloss Padding(0, 1) on each cell
	avail := width - pad*4
	if avail < 8 {
		avail = 8
	}
	type col struct{ want, min int }
	name := col{24, 10}
	region := col{16, 6}
	ready := col{12, 7}
	traffic := col{8, 7} // never below its own title
	for _, c := range []*col{&name, &traffic, &ready, &region} {
		for name.want+region.want+ready.want+traffic.want > avail && c.want > c.min {
			c.want--
		}
	}
	if slack := avail - (name.want + region.want + ready.want + traffic.want); slack > 0 {
		if back := 16 - region.want; back > 0 {
			if back > slack {
				back = slack
			}
			region.want += back
			slack -= back
		}
		name.want += slack
	}
	return []table.Column{
		{Title: "NAME", Width: name.want},
		{Title: "REGION", Width: region.want},
		{Title: "READY", Width: ready.want},
		{Title: "TRAFFIC", Width: traffic.want},
	}
}

func (m *Model) rebuildServiceTable() {
	// NAME ~ TRAFFIC only — resources/tag/scale live in the right panes.
	// resize() re-fits these to the real pane width right after this.
	w := m.leftW - 2
	if w <= 0 {
		w = 64
	}
	cols := serviceColumns(w)

	var rows []table.Row
	for _, s := range m.filteredServices() {
		ready := "✓ Ready"
		if !s.Ready() {
			ready = "✗ " + s.ReadyReason()
		}
		rows = append(rows, table.Row{
			s.Metadata.Name,
			s.Region(),
			ready,
			fmt.Sprintf("%d%%", latestTrafficPercent(s)),
		})
	}

	t := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithFocused(true),
	)
	st := table.DefaultStyles()
	st.Header = st.Header.BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(colDimmer).BorderBottom(true).Bold(true).Foreground(colDim)
	st.Selected = st.Selected.Foreground(colBase).Background(colAccent).Bold(true)
	t.SetStyles(st)

	// preserve cursor position across rebuilds where possible
	prev := m.table.Cursor()
	m.table = t
	m.resize()
	if prev > 0 && prev < len(rows) {
		m.table.SetCursor(prev)
	}
}

func (m Model) updateServices(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	// pane focus: Tab cycles, Shift+Tab reverses, 1/2/3 (or Alt+1/2/3) jump.
	// (Cmd+digit is swallowed by the terminal app, so we use plain digits.)
	case msg.Type == tea.KeyTab:
		m.dashFocus = (m.dashFocus + 1) % 3
		m.renderDashboard()
		return m, nil
	case msg.Type == tea.KeyShiftTab:
		m.dashFocus = (m.dashFocus + 2) % 3
		m.renderDashboard()
		return m, nil
	case msg.String() == "1" || msg.String() == "alt+1":
		m.dashFocus = 0 // resources (list)
		m.renderDashboard()
		return m, nil
	case msg.String() == "2" || msg.String() == "alt+2":
		m.dashFocus = 1 // monitor
		m.renderDashboard()
		return m, nil
	case msg.String() == "3" || msg.String() == "alt+3":
		m.dashFocus = 2 // logs
		m.renderDashboard()
		return m, nil

	case key.Matches(msg, m.keys.Filter):
		m.filtering = true
		m.filterInput.SetValue(m.filter)
		m.filterInput.Focus()
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadServices())

	case key.Matches(msg, m.keys.Back):
		// Esc never quits. At the top level it only clears an active filter.
		if m.filter != "" {
			m.filter = ""
			m.rebuildServiceTable()
		}
		return m, nil

	case key.Matches(msg, m.keys.Enter):
		if s, ok := m.currentService(); ok {
			m.selected = s
			m.state = viewDetail
			m.renderDetail()
		}
		return m, nil

	case key.Matches(msg, m.keys.Logs):
		if s, ok := m.currentService(); ok {
			m.selected = s
			return m.openLogs(s, viewServices)
		}
		return m, nil

	case key.Matches(msg, m.keys.YAML):
		if s, ok := m.currentService(); ok {
			m.selected = s
			m.returnTo = viewServices
			m.state = viewYAML
			m.loading = true
			return m, tea.Batch(m.spinner.Tick, m.loadYAML(s))
		}
		return m, nil

	case key.Matches(msg, m.keys.Open):
		if s, ok := m.currentService(); ok {
			return m, openBrowser(s.Status.URL)
		}
		return m, nil

	case key.Matches(msg, m.keys.Proxy):
		if s, ok := m.currentService(); ok {
			m.selected = s
			return m, m.startProxy(s)
		}
		return m, nil

	case key.Matches(msg, m.keys.Shell):
		if s, ok := m.currentService(); ok {
			m.selected = s
			return m, m.startShell(s)
		}
		return m, nil

	case key.Matches(msg, m.keys.Bastion):
		if s, ok := m.currentService(); ok {
			return m.openBastion(s, viewServices)
		}
		return m, nil

	case key.Matches(msg, m.keys.Monitor):
		if s, ok := m.currentService(); ok {
			return m.openMonitoring(s, viewServices)
		}
		return m, nil

	case key.Matches(msg, m.keys.Context):
		return m.openContext()

	case key.Matches(msg, m.keys.Network):
		if s, ok := m.currentService(); ok {
			return m.openNetwork(s, viewServices)
		}
		return m, nil

	case key.Matches(msg, m.keys.Jobs):
		return m.openJobs()
	}

	// scroll keys go to the focused right section; list nav stays on the table
	if m.dashFocus == 1 {
		var c tea.Cmd
		m.dmonVP, c = m.dmonVP.Update(msg)
		return m, c
	}
	if m.dashFocus == 2 {
		var c tea.Cmd
		m.dlogVP, c = m.dlogVP.Update(msg)
		return m, c
	}

	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	sched := m.scheduleDashMetrics()
	m.renderDashboard()
	return m, tea.Batch(cmd, sched)
}

func (m Model) servicesView() string {
	return m.dashboardView()
}

func (m Model) updateFilterInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		m.filtering = false
		m.filter = strings.TrimSpace(m.filterInput.Value())
		m.filterInput.Blur()
		m.rebuildServiceTable()
		return m, nil
	case "esc":
		m.filtering = false
		m.filterInput.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	// live filter as the user types
	m.filter = strings.TrimSpace(m.filterInput.Value())
	m.rebuildServiceTable()
	return m, cmd
}
