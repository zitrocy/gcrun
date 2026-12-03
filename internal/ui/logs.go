package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// severityRank lets the 's' filter show "this level and worse".
var severityRank = map[string]int{
	"DEBUG": 0, "DEFAULT": 0,
	"INFO": 1, "NOTICE": 1,
	"WARNING": 2,
	"ERROR":   3, "CRITICAL": 3, "ALERT": 3, "EMERGENCY": 3,
}

func (m Model) openLogs(svc gcloud.Service, from viewState) (tea.Model, tea.Cmd) {
	m.selected = svc
	m.logSvc = svc
	m.returnTo = from
	m.state = viewLogs
	m.logEntries = nil
	m.lastLogTime = svc.Created() // bound the first query loosely
	m.lastLogTime = lastLogStart()
	m.follow = true
	m.search = ""
	m.loading = true
	return m, tea.Batch(m.spinner.Tick, m.loadLogs(svc, lastLogStart(), false), logTick())
}

func (m *Model) appendLogs(entries []gcloud.LogEntry) {
	if len(entries) == 0 {
		return
	}
	m.logEntries = append(m.logEntries, entries...)
	// cap the buffer so long sessions don't grow unbounded
	const maxBuf = 5000
	if len(m.logEntries) > maxBuf {
		m.logEntries = m.logEntries[len(m.logEntries)-maxBuf:]
	}
	m.lastLogTime = entries[len(entries)-1].Timestamp
}

func (m Model) visibleLogs() []gcloud.LogEntry {
	minRank := severityRank[sevLevels[m.sevFilter]]
	if sevLevels[m.sevFilter] == "" {
		minRank = -1
	}
	var out []gcloud.LogEntry
	for _, e := range m.logEntries {
		if minRank >= 0 && severityRank[e.Severity] < minRank {
			continue
		}
		if m.search != "" && !strings.Contains(strings.ToLower(e.Message), strings.ToLower(m.search)) {
			continue
		}
		out = append(out, e)
	}
	return out
}

func (m *Model) renderLogs() {
	entries := m.visibleLogs()
	if len(entries) == 0 {
		empty := "No logs."
		if m.search != "" || sevLevels[m.sevFilter] != "" {
			empty = "No logs match the filter."
		}
		m.logVP.SetContent(lipgloss.NewStyle().Foreground(colDim).Render(empty))
		return
	}

	var b strings.Builder
	for _, e := range entries {
		var line strings.Builder
		if m.showTS {
			line.WriteString(lipgloss.NewStyle().Foreground(colDim).
				Render(e.Timestamp.Local().Format("15:04:05")) + " ")
		}
		line.WriteString(sevPill(e.Severity) + " ")

		msg := e.Message
		if m.search != "" {
			msg = highlight(msg, m.search)
		}
		text := line.String() + msg
		if m.wrap {
			text = wrapText(text, m.logVP.Width)
		} else if lipWidth(text) > m.logVP.Width {
			text = truncate(text, m.logVP.Width)
		}
		b.WriteString(text + "\n")
	}
	m.logVP.SetContent(strings.TrimRight(b.String(), "\n"))
}

func highlight(s, term string) string {
	if term == "" {
		return s
	}
	hl := lipgloss.NewStyle().Foreground(colBase).Background(colYellow).Bold(true)
	lower := strings.ToLower(s)
	lterm := strings.ToLower(term)
	var b strings.Builder
	for {
		i := strings.Index(lower, lterm)
		if i < 0 {
			b.WriteString(s)
			break
		}
		b.WriteString(s[:i])
		b.WriteString(hl.Render(s[i : i+len(term)]))
		s = s[i+len(term):]
		lower = lower[i+len(term):]
	}
	return b.String()
}

func (m Model) updateLogs(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = m.returnTo
		m.follow = false
		if m.state == viewDetail {
			m.renderDetail()
		}
		return m, nil

	case key.Matches(msg, m.keys.Follow):
		m.follow = !m.follow
		if m.follow {
			m.logVP.GotoBottom()
			return m, logTick()
		}
		return m, nil

	case key.Matches(msg, m.keys.Wrap):
		m.wrap = !m.wrap
		m.renderLogs()
		return m, nil

	case key.Matches(msg, m.keys.Timestamps):
		m.showTS = !m.showTS
		m.renderLogs()
		return m, nil

	case key.Matches(msg, m.keys.SevFilter):
		m.sevFilter = (m.sevFilter + 1) % len(sevLevels)
		m.renderLogs()
		return m, nil

	case key.Matches(msg, m.keys.Clear):
		m.logEntries = nil
		m.renderLogs()
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadLogs(m.logSvc, lastLogStart(), false))

	case key.Matches(msg, m.keys.Search):
		m.searching = true
		m.follow = false
		m.searchInput.SetValue(m.search)
		m.searchInput.Focus()
		return m, nil
	}

	var cmd tea.Cmd
	m.logVP, cmd = m.logVP.Update(msg)
	return m, cmd
}

func (m Model) updateSearchInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		m.searching = false
		m.search = strings.TrimSpace(m.searchInput.Value())
		m.searchInput.Blur()
		m.renderLogs()
		m.logVP.GotoTop()
		return m, nil
	case "esc":
		m.searching = false
		m.searchInput.Blur()
		m.search = ""
		m.renderLogs()
		return m, nil
	}
	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	m.search = strings.TrimSpace(m.searchInput.Value())
	m.renderLogs()
	return m, cmd
}
