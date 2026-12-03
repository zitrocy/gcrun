package ui

import (
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

var ctxModeNames = []string{"Profile", "Project", "Region", "Impersonate"}

type impOpt struct {
	label string
	value string // "" = release impersonation
}

// impersonateOptions builds the selectable rows for the impersonate tab:
// release + (optional) manual entry from the filter + discovered SAs.
func (m Model) impersonateOptions() []impOpt {
	opts := []impOpt{{label: "(clear — to my account)", value: ""}}
	f := strings.ToLower(m.ctxFilter)
	if m.ctxFilter != "" {
		exact := false
		for _, sa := range m.serviceAccts {
			if sa == m.ctxFilter {
				exact = true
			}
		}
		if !exact {
			opts = append(opts, impOpt{label: "type ↵ : " + m.ctxFilter, value: m.ctxFilter})
		}
	}
	for _, sa := range m.serviceAccts {
		if f == "" || strings.Contains(strings.ToLower(sa), f) {
			opts = append(opts, impOpt{label: sa, value: sa})
		}
	}
	return opts
}

// openContext shows the context switcher (profile / project / region).
func (m Model) openContext() (tea.Model, tea.Cmd) {
	m.returnTo = m.state
	m.state = viewContext
	m.ctxMode = 0
	m.ctxFilter = ""
	m.ctxFiltering = false
	cmds := []tea.Cmd{m.spinner.Tick}
	if len(m.configs) == 0 {
		m.loading = true
		cmds = append(cmds, m.loadConfigs())
	}
	m.rebuildContextTable()
	return m, tea.Batch(cmds...)
}

// regionsInServices returns distinct regions currently loaded, plus an "all" row.
func (m Model) regionsInServices() []string {
	seen := map[string]bool{}
	var regions []string
	for _, s := range m.services {
		r := s.Region()
		if r != "" && !seen[r] {
			seen[r] = true
			regions = append(regions, r)
		}
	}
	sort.Strings(regions)
	return append([]string{""}, regions...) // "" == all
}

func (m *Model) rebuildContextTable() {
	var cols []table.Column
	var rows []table.Row

	switch m.ctxMode {
	case 0: // profiles
		cols = []table.Column{
			{Title: "", Width: 3},
			{Title: "PROFILE", Width: 22},
			{Title: "ACCOUNT", Width: 32},
			{Title: "PROJECT", Width: 26},
			{Title: "REGION", Width: 16},
		}
		for _, c := range m.configs {
			mark := ""
			if c.Active {
				mark = "●"
			}
			rows = append(rows, table.Row{mark, c.Name, c.Account, c.Project, c.Region})
		}
	case 1: // projects
		cols = []table.Column{
			{Title: "", Width: 3},
			{Title: "PROJECT ID", Width: 34},
			{Title: "NAME", Width: 34},
		}
		f := strings.ToLower(m.ctxFilter)
		for _, p := range m.projects {
			if f != "" && !strings.Contains(strings.ToLower(p.ID), f) && !strings.Contains(strings.ToLower(p.Name), f) {
				continue
			}
			mark := ""
			if p.ID == m.project {
				mark = "●"
			}
			rows = append(rows, table.Row{mark, p.ID, p.Name})
		}
	case 2: // regions
		cols = []table.Column{
			{Title: "", Width: 3},
			{Title: "REGION", Width: 24},
			{Title: "Service count", Width: 10},
		}
		counts := map[string]int{}
		for _, s := range m.services {
			counts[s.Region()]++
		}
		for _, r := range m.regionsInServices() {
			label := r
			n := counts[r]
			if r == "" {
				label = "(all)"
				n = len(m.services)
			}
			mark := ""
			if r == m.regionFilter {
				mark = "●"
			}
			rows = append(rows, table.Row{mark, label, itoa(n)})
		}
	case 3: // impersonate
		cols = []table.Column{
			{Title: "", Width: 3},
			{Title: "SERVICE ACCOUNT (impersonate)", Width: 64},
		}
		for _, o := range m.impersonateOptions() {
			mark := ""
			if o.value == m.cli.Impersonate {
				mark = "●"
			}
			rows = append(rows, table.Row{mark, o.label})
		}
	}

	t := table.New(table.WithColumns(cols), table.WithRows(rows), table.WithFocused(true))
	st := table.DefaultStyles()
	st.Header = st.Header.BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(colDimmer).BorderBottom(true).Bold(true).Foreground(colDim)
	st.Selected = st.Selected.Foreground(colBase).Background(colAccent).Bold(true)
	t.SetStyles(st)
	m.ctxTable = t
}

func itoa(n int) string {
	if n == 0 {
		return "—"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func (m Model) contextView() string {
	// mode tabs
	var tabs []string
	for i, name := range ctxModeNames {
		if i == m.ctxMode {
			tabs = append(tabs, lipgloss.NewStyle().Foreground(colBase).Background(colAccent2).Bold(true).Padding(0, 1).Render(name))
		} else {
			tabs = append(tabs, subtitleStyle.Padding(0, 1).Render(name))
		}
	}
	tabbar := strings.Join(tabs, subtitleStyle.Render(" "))

	cur := subtitleStyle.Render("Current: ") +
		lipgloss.NewStyle().Foreground(colCyan).Render(m.configName) + subtitleStyle.Render(" · ") +
		lipgloss.NewStyle().Foreground(colCyan).Render(m.project)
	if m.account != "" {
		cur += subtitleStyle.Render(" · " + m.account)
	}
	if m.cli.Impersonate != "" {
		cur += "  " + warnStyle.Render("🎭 "+m.cli.Impersonate)
	}

	body := m.ctxTable.View()
	if (m.ctxMode == 1 || m.ctxMode == 3) && m.ctxFiltering {
		body = m.ctxInput.View() + "\n" + body
	}
	hint := subtitleStyle.Render("Tab switch mode · Enter apply · / filter / enter SA · esc close")
	return tabbar + "    " + cur + "\n" + body + "\n" + hint
}

func (m Model) updateContext(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.ctxFiltering {
		switch msg.String() {
		case "enter", "esc":
			m.ctxFiltering = false
			m.ctxInput.Blur()
			if msg.String() == "esc" {
				m.ctxFilter = ""
			}
			m.rebuildContextTable()
			return m, nil
		}
		var cmd tea.Cmd
		m.ctxInput, cmd = m.ctxInput.Update(msg)
		m.ctxFilter = strings.TrimSpace(m.ctxInput.Value())
		m.rebuildContextTable()
		return m, cmd
	}

	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = m.returnTo
		if m.state == viewDetail {
			m.renderDetail()
		}
		return m, nil

	case msg.Type == tea.KeyTab || msg.String() == "right":
		return m.switchCtxMode((m.ctxMode + 1) % len(ctxModeNames))
	case msg.Type == tea.KeyShiftTab || msg.String() == "left":
		return m.switchCtxMode((m.ctxMode + len(ctxModeNames) - 1) % len(ctxModeNames))
	case msg.String() == "1":
		return m.switchCtxMode(0)
	case msg.String() == "2":
		return m.switchCtxMode(1)
	case msg.String() == "3":
		return m.switchCtxMode(2)
	case msg.String() == "4":
		return m.switchCtxMode(3)

	case key.Matches(msg, m.keys.Filter):
		if m.ctxMode == 1 || m.ctxMode == 3 {
			m.ctxFiltering = true
			m.ctxInput.SetValue(m.ctxFilter)
			m.ctxInput.Focus()
		}
		return m, nil

	case key.Matches(msg, m.keys.Enter):
		return m.applyContextSelection()
	}

	var cmd tea.Cmd
	m.ctxTable, cmd = m.ctxTable.Update(msg)
	return m, cmd
}

func (m Model) switchCtxMode(mode int) (tea.Model, tea.Cmd) {
	m.ctxMode = mode
	m.ctxFilter = ""
	var cmd tea.Cmd
	if mode == 1 && len(m.projects) == 0 {
		m.loading = true
		cmd = tea.Batch(m.spinner.Tick, m.loadProjects())
	}
	if mode == 3 && len(m.serviceAccts) == 0 {
		m.loading = true
		cmd = tea.Batch(m.spinner.Tick, m.loadServiceAccounts())
	}
	m.rebuildContextTable()
	return m, cmd
}

func (m Model) applyContextSelection() (tea.Model, tea.Cmd) {
	cur := m.ctxTable.Cursor()
	switch m.ctxMode {
	case 0:
		if cur >= 0 && cur < len(m.configs) {
			m.loading = true
			return m, tea.Batch(m.spinner.Tick, m.activateConfig(m.configs[cur]))
		}
	case 1:
		// rebuild the filtered slice the table is showing
		var shown []gcloud.Project
		f := strings.ToLower(m.ctxFilter)
		for _, p := range m.projects {
			if f == "" || strings.Contains(strings.ToLower(p.ID), f) || strings.Contains(strings.ToLower(p.Name), f) {
				shown = append(shown, p)
			}
		}
		if cur >= 0 && cur < len(shown) {
			m.loading = true
			return m, tea.Batch(m.spinner.Tick, m.setProject(shown[cur]))
		}
	case 2:
		regions := m.regionsInServices()
		if cur >= 0 && cur < len(regions) {
			m.regionFilter = regions[cur]
			m.rebuildServiceTable()
			m.state = viewServices
			label := m.regionFilter
			if label == "" {
				label = "All regions"
			}
			m.status = "Region filter → " + label
			m.savePrefs()
			return m, clearStatusLater()
		}
	case 3:
		opts := m.impersonateOptions()
		if cur >= 0 && cur < len(opts) {
			m.cli.Impersonate = opts[cur].value
			m.dashMetricsName = "" // force metric reload under new identity
			m.state = viewServices
			m.services = nil
			m.loading = true
			if opts[cur].value == "" {
				m.status = "Clear impersonation — my account"
			} else {
				m.status = "impersonate → " + opts[cur].value
			}
			m.savePrefs()
			return m, tea.Batch(m.spinner.Tick, m.loadServices(), clearStatusLater())
		}
	}
	return m, nil
}
