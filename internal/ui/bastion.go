package ui

import (
	"strconv"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// openBastion shows the VPC instance picker for SSHing into the service's
// network. Filters to the service's Direct VPC network when known.
func (m Model) openBastion(svc gcloud.Service, from viewState) (tea.Model, tea.Cmd) {
	m.selected = svc
	m.returnTo = from
	m.state = viewBastion
	m.instances = nil
	m.route = gcloud.InternalRoute{}
	m.loading = true
	return m, tea.Batch(m.spinner.Tick, m.loadInstances(svc.VPCNetwork()), m.loadRoute(svc))
}

func (m *Model) rebuildInstanceTable() {
	cols := []table.Column{
		{Title: "#", Width: 3},
		{Title: "INSTANCE", Width: 30},
		{Title: "ZONE", Width: 18},
		{Title: "INTERNAL IP", Width: 16},
		{Title: "EXTERNAL", Width: 16},
		{Title: "STATUS", Width: 10},
	}
	var rows []table.Row
	for i, in := range m.instances {
		ext := in.ExternalIP
		if ext == "" {
			ext = "— (IAP)"
		}
		num := ""
		if i < 9 {
			num = strconv.Itoa(i + 1)
		}
		rows = append(rows, table.Row{num, in.Name, in.Zone, in.InternalIP, ext, in.Status})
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
	m.bastionTable = t
	m.resize()
}

func (m Model) bastionView() string {
	net := m.selected.VPCNetwork()
	hint := "The VPC this service is in"
	if net == "" {
		net = "(no VPC — all instances)"
		hint = "No Direct VPC on the service, showing the whole project"
	}
	bar := subtitleStyle.Render(hint+":  ") + lipgloss.NewStyle().Foreground(colCyan).Render(net) +
		subtitleStyle.Render("   (connect by number key)")

	if len(m.instances) == 0 && !m.loading {
		return bar + "\n\n" + lipgloss.NewStyle().Foreground(colDim).Padding(0, 1).
			Render("No GCE instances in this VPC. (No bastion, or it may be in another project.)")
	}
	return bar + "\n" + m.bastionTable.View()
}

func (m Model) updateBastion(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = m.returnTo
		if m.state == viewDetail {
			m.renderDetail()
		}
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadInstances(m.selected.VPCNetwork()))

	case key.Matches(msg, m.keys.Enter):
		cur := m.bastionTable.Cursor()
		if cur < 0 || cur >= len(m.instances) {
			return m, nil
		}
		return m, m.startBastionSSH(m.instances[cur], m.selected)

	case key.Matches(msg, m.keys.ImgShell):
		cur := m.bastionTable.Cursor()
		if cur < 0 || cur >= len(m.instances) {
			return m, nil
		}
		return m, m.startImageShellOnBastion(m.instances[cur], m.selected)

	// number key → jump to that row and connect (ssm_dev style)
	case len(msg.String()) == 1 && msg.String() >= "1" && msg.String() <= "9":
		idx := int(msg.String()[0] - '1')
		if idx < len(m.instances) {
			m.bastionTable.SetCursor(idx)
			return m, m.startBastionSSH(m.instances[idx], m.selected)
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.bastionTable, cmd = m.bastionTable.Update(msg)
	return m, cmd
}
