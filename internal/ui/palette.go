package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Command palette (k9s-style ":"): fuzzy-jump to a service or run a command.

type palItem struct {
	label string
	kind  string // "svc" | "cmd"
	arg   string // service name or command id
}

var paletteCommands = []palItem{
	{"View logs", "cmd", "logs"},
	{"Monitoring", "cmd", "monitor"},
	{"Network / connectivity", "cmd", "network"},
	{"bastion access", "cmd", "bastion"},
	{"View YAML", "cmd", "yaml"},
	{"Switch context", "cmd", "context"},
	{"Cloud Run Jobs", "cmd", "jobs"},
	{"Topology animation (terminal)", "cmd", "anim"},
	{"Copy: URL", "cmd", "cp-url"},
	{"Copy: curl (with auth header)", "cmd", "cp-curl"},
	{"Copy: image", "cmd", "cp-image"},
	{"Copy: env (KEY=VALUE)", "cmd", "cp-env"},
	{"Refresh", "cmd", "refresh"},
	{"Quit", "cmd", "quit"},
}

func (m *Model) openPalette() {
	m.paletteOpen = true
	m.paletteIdx = 0
	m.paletteInput.SetValue("")
	m.paletteInput.Focus()
}

// paletteItems returns services (matching the query) followed by commands.
func (m Model) paletteItems() []palItem {
	q := strings.ToLower(strings.TrimSpace(m.paletteInput.Value()))
	var items []palItem
	for _, s := range m.services {
		if q == "" || strings.Contains(strings.ToLower(s.Metadata.Name), q) {
			items = append(items, palItem{"→ " + s.Metadata.Name, "svc", s.Metadata.Name})
		}
	}
	for _, c := range paletteCommands {
		if q == "" || strings.Contains(strings.ToLower(c.label), q) || strings.Contains(c.arg, q) {
			items = append(items, c)
		}
	}
	return items
}

func (m Model) updatePalette(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	items := m.paletteItems()
	switch msg.Type {
	case tea.KeyEsc:
		m.paletteOpen = false
		m.paletteInput.Blur()
		return m, nil
	case tea.KeyUp:
		if m.paletteIdx > 0 {
			m.paletteIdx--
		}
		return m, nil
	case tea.KeyDown:
		if m.paletteIdx < len(items)-1 {
			m.paletteIdx++
		}
		return m, nil
	case tea.KeyEnter:
		if m.paletteIdx >= 0 && m.paletteIdx < len(items) {
			return m.execPalette(items[m.paletteIdx])
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.paletteInput, cmd = m.paletteInput.Update(msg)
	m.paletteIdx = 0 // reset selection as the query changes
	return m, cmd
}

func (m Model) execPalette(it palItem) (tea.Model, tea.Cmd) {
	m.paletteOpen = false
	m.paletteInput.Blur()

	// jump to a service → open its detail
	if it.kind == "svc" {
		for i, s := range m.filteredServices() {
			if s.Metadata.Name == it.arg {
				m.table.SetCursor(i)
				m.selected = s
				m.state = viewDetail
				m.renderDetail()
				return m, nil
			}
		}
		return m, nil
	}

	// commands act on the currently highlighted service
	s, ok := m.currentService()
	switch it.arg {
	case "quit":
		return m, tea.Quit
	case "refresh":
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadServices())
	case "context":
		return m.openContext()
	case "jobs":
		return m.openJobs()
	}
	if !ok {
		return m, nil
	}
	switch it.arg {
	case "logs":
		return m.openLogs(s, m.state)
	case "monitor":
		return m.openMonitoring(s, m.state)
	case "network":
		return m.openNetwork(s, m.state)
	case "bastion":
		return m.openBastion(s, m.state)
	case "anim":
		return m.openTopoAnim(s, m.state)
	case "yaml":
		m.selected = s
		m.returnTo = m.state
		m.state = viewYAML
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadYAML(s))
	case "cp-url":
		return m, copyToClipboard(s.Status.URL, "URL")
	case "cp-curl":
		curl := fmt.Sprintf(`curl -H "Authorization: Bearer $(gcloud auth print-identity-token)" %s`, s.Status.URL)
		if m.route.Host != "" && m.route.LBIP != "" {
			curl = fmt.Sprintf(`curl -sk https://%s/ -H "Host: %s" --resolve %s:443:%s`,
				m.route.LBIP, m.route.Host, m.route.Host, m.route.LBIP)
		}
		return m, copyToClipboard(curl, "curl")
	case "cp-image":
		return m, copyToClipboard(s.Image(), "Image")
	case "cp-env":
		var b strings.Builder
		for _, e := range s.Container().Env {
			v := e.Value
			if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
				v = "<secret:" + e.ValueFrom.SecretKeyRef.Name + ">"
			}
			fmt.Fprintf(&b, "%s=%s\n", e.Name, v)
		}
		return m, copyToClipboard(b.String(), "env")
	}
	return m, nil
}

func (m Model) paletteView() string {
	items := m.paletteItems()
	w := clampInt(m.width-20, 40, 80)

	var b strings.Builder
	b.WriteString(helpTitleStyle.Render("Command palette") + "\n")
	b.WriteString(m.paletteInput.View() + "\n\n")

	maxRows := clampInt(m.height-12, 5, 16)
	start := 0
	if m.paletteIdx >= maxRows {
		start = m.paletteIdx - maxRows + 1
	}
	end := start + maxRows
	if end > len(items) {
		end = len(items)
	}
	if len(items) == 0 {
		b.WriteString(subtitleStyle.Render("No matches"))
	}
	for i := start; i < end; i++ {
		it := items[i]
		row := it.label
		if it.kind == "cmd" {
			row = subtitleStyle.Render(": ") + row
		} else {
			row = lipgloss.NewStyle().Foreground(colCyan).Render(row)
		}
		line := "  " + row
		if i == m.paletteIdx {
			line = lipgloss.NewStyle().Foreground(colBase).Background(colAccent).Bold(true).
				Width(w).Render(" ▸ " + lipgloss.NewStyle().Render(it.label))
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + subtitleStyle.Render("↑↓ move · Enter run · Esc close · type a service name to jump"))

	box := helpBoxStyle.Width(w).Render(b.String())
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}
