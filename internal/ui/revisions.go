package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func (m *Model) rebuildRevisionTable() {
	cols := []table.Column{
		{Title: "REVISION", Width: 30},
		{Title: "TRAFFIC", Width: 8},
		{Title: "READY", Width: 12},
		{Title: "CPU", Width: 5},
		{Title: "MEM", Width: 7},
		{Title: "AGE", Width: 16},
	}
	var rows []table.Row
	for _, r := range m.revisions {
		ready := "✓"
		if !r.Ready {
			ready = "✗ " + r.Reason
		}
		traffic := "—"
		if r.Percent > 0 {
			traffic = fmt.Sprintf("%d%%", r.Percent)
		}
		rows = append(rows, table.Row{
			r.Name, traffic, ready, r.CPU, r.Memory, relTime(r.Created),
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
	m.revTable = t
	m.resize()
}

func (m Model) revisionsView() string {
	if len(m.revisions) == 0 && !m.loading {
		return lipgloss.NewStyle().Foreground(colDim).Padding(1, 2).Render("No revisions.")
	}
	return m.revTable.View()
}

func (m Model) updateRevisions(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = viewDetail
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadRevisions(m.selected))

	case key.Matches(msg, m.keys.Rollback):
		cur := m.revTable.Cursor()
		if cur < 0 || cur >= len(m.revisions) {
			return m, nil
		}
		rev := m.revisions[cur]
		svc := m.selected
		m.dlg = &dialog{
			prompt: "Running:\n\n" + m.cli.MigrateTrafficPreview(svc.Metadata.Name, svc.Region(), rev.Name) +
				fmt.Sprintf("\n\nRollback: send %s traffic 100%% to %s?", svc.Metadata.Name, rev.Name),
			onYes: func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				_, err := m.cli.MigrateTraffic(ctx, svc, rev.Name)
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: fmt.Sprintf("%s → %s rollback done", svc.Metadata.Name, rev.Name)}
			},
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.revTable, cmd = m.revTable.Update(msg)
	return m, cmd
}
