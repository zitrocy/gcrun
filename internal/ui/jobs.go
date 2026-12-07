package ui

import (
	"fmt"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/table"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Cloud Run Jobs — separate from services. List → executions, and execute.

func (m Model) openJobs() (tea.Model, tea.Cmd) {
	m.state = viewJobs
	m.jobs = nil
	m.loading = true
	return m, tea.Batch(m.spinner.Tick, m.loadJobs())
}

func jobTableStyles() table.Styles {
	st := table.DefaultStyles()
	st.Header = st.Header.BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(colDimmer).BorderBottom(true).Bold(true).Foreground(colDim)
	st.Selected = st.Selected.Foreground(colBase).Background(colAccent).Bold(true)
	return st
}

func (m *Model) rebuildJobTable() {
	cols := []table.Column{
		{Title: "JOB", Width: 30},
		{Title: "REGION", Width: 16},
		{Title: "STATUS", Width: 14},
		{Title: "RUNS", Width: 6},
		{Title: "TASKS", Width: 6},
		{Title: "TAG", Width: 18},
	}
	var rows []table.Row
	for _, j := range m.jobs {
		rows = append(rows, table.Row{
			j.Metadata.Name, j.Region(), j.LastStatus(),
			fmt.Sprintf("%d", j.Status.ExecutionCount), fmt.Sprintf("%d", j.TaskCount()),
			imageTag(j.Image()),
		})
	}
	t := table.New(table.WithColumns(cols), table.WithRows(rows), table.WithFocused(true))
	t.SetStyles(jobTableStyles())
	m.jobTable = t
	m.resize()
}

func (m *Model) rebuildExecTable() {
	cols := []table.Column{
		{Title: "EXECUTION", Width: 32},
		{Title: "STATE", Width: 14},
		{Title: "OK", Width: 5},
		{Title: "FAIL", Width: 5},
		{Title: "RUN", Width: 5},
		{Title: "AGE", Width: 16},
	}
	var rows []table.Row
	for _, e := range m.executions {
		rows = append(rows, table.Row{
			e.Metadata.Name, e.State(),
			fmt.Sprintf("%d", e.Status.SucceededCount),
			fmt.Sprintf("%d", e.Status.FailedCount),
			fmt.Sprintf("%d", e.Status.RunningCount),
			relTime(e.Created()),
		})
	}
	t := table.New(table.WithColumns(cols), table.WithRows(rows), table.WithFocused(true))
	t.SetStyles(jobTableStyles())
	m.execTable = t
	m.resize()
}

func (m Model) jobsView() string {
	if len(m.jobs) == 0 && !m.loading {
		return lipgloss.NewStyle().Foreground(colDim).Padding(1, 2).
			Render("No Cloud Run jobs in this project/region.")
	}
	return m.jobTable.View()
}

func (m Model) jobExecsView() string {
	bar := subtitleStyle.Render("Job: ") + lipgloss.NewStyle().Foreground(colCyan).Render(m.selectedJob.Metadata.Name)
	if len(m.executions) == 0 && !m.loading {
		return bar + "\n\n" + lipgloss.NewStyle().Foreground(colDim).Render("No run history.")
	}
	return bar + "\n" + m.execTable.View()
}

func (m Model) updateJobs(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = viewServices
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadJobs())

	case key.Matches(msg, m.keys.Enter):
		cur := m.jobTable.Cursor()
		if cur < 0 || cur >= len(m.jobs) {
			return m, nil
		}
		m.selectedJob = m.jobs[cur]
		m.state = viewJobExecs
		m.executions = nil
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadExecutions(m.selectedJob))

	case key.Matches(msg, m.keys.Execute):
		cur := m.jobTable.Cursor()
		if cur < 0 || cur >= len(m.jobs) {
			return m, nil
		}
		job := m.jobs[cur]
		m.dlg = &dialog{
			prompt: "Running:\n\n" + m.cli.ExecuteJobPreview(job.Metadata.Name, job.Region()) +
				fmt.Sprintf("\n\nRun job %s now?", job.Metadata.Name),
			onYes: func() tea.Msg {
				ctx, cancel := ctxTimeout()
				defer cancel()
				_, err := m.cli.ExecuteJob(ctx, job.Metadata.Name, job.Region())
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: job.Metadata.Name + " run started"}
			},
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.jobTable, cmd = m.jobTable.Update(msg)
	return m, cmd
}

func (m Model) updateJobExecs(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = viewJobs
		return m, nil
	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadExecutions(m.selectedJob))
	}
	var cmd tea.Cmd
	m.execTable, cmd = m.execTable.Update(msg)
	return m, cmd
}
