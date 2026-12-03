package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Write actions on the detail view: scale / env / image. Each collects input,
// then shows the exact gcloud command in a confirm dialog before running.

func (m *Model) openWrite(kind string) {
	m.writeMode = true
	m.writeKind = kind
	s := m.selected
	switch kind {
	case "scale":
		m.writeInput.Placeholder = "min,max  e.g. 1,10"
		m.writeInput.SetValue(s.MinScale() + "," + s.MaxScale())
	case "env":
		m.writeInput.Placeholder = "KEY=VALUE  (comma-separate multiple)"
		m.writeInput.SetValue("")
	case "image":
		m.writeInput.Placeholder = "Full image path"
		m.writeInput.SetValue(s.Image())
	}
	m.writeInput.Focus()
	m.writeInput.CursorEnd()
}

func (m Model) writePromptView() string {
	label := map[string]string{"scale": "Scale (min,max)", "env": "Env vars", "image": "Image"}[m.writeKind]
	return warnStyle.Render("✎ "+label) + "  " + m.writeInput.View() +
		subtitleStyle.Render("   (Enter confirm · Esc cancel)")
}

func (m Model) updateWriteInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.writeMode = false
		m.writeInput.Blur()
		return m, nil
	case tea.KeyEnter:
		val := strings.TrimSpace(m.writeInput.Value())
		m.writeMode = false
		m.writeInput.Blur()
		return m.confirmWrite(val)
	}
	var cmd tea.Cmd
	m.writeInput, cmd = m.writeInput.Update(msg)
	return m, cmd
}

// confirmWrite validates input, builds the gcloud command preview, and opens a
// confirm dialog whose onYes actually runs it.
func (m Model) confirmWrite(val string) (tea.Model, tea.Cmd) {
	s := m.selected
	name, region := s.Metadata.Name, s.Region()
	cli := m.cli

	switch m.writeKind {
	case "scale":
		parts := strings.FieldsFunc(val, func(r rune) bool { return r == ',' || r == ' ' })
		if len(parts) != 2 {
			m.status = "Format error — min,max (e.g. 1,10)"
			return m, clearStatusLater()
		}
		mn, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		mx, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || mn < 0 || mx < 1 || mn > mx {
			m.status = "Number error — min ≤ max, max ≥ 1"
			return m, clearStatusLater()
		}
		m.dlg = &dialog{
			prompt: "Running:\n\n" + cli.ScalePreview(name, region, mn, mx) + "\n\nContinue?",
			onYes: func() tea.Msg {
				ctx, cancel := ctxTimeout()
				defer cancel()
				if _, err := cli.UpdateScale(ctx, name, region, mn, mx); err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: fmt.Sprintf("%s scale → %d–%d", name, mn, mx)}
			},
		}
	case "env":
		if !strings.Contains(val, "=") {
			m.status = "Format error — KEY=VALUE"
			return m, clearStatusLater()
		}
		m.dlg = &dialog{
			prompt: "Running:\n\n" + cli.EnvPreview(name, region, val) + "\n\nContinue?",
			onYes: func() tea.Msg {
				ctx, cancel := ctxTimeout()
				defer cancel()
				if _, err := cli.SetEnvVars(ctx, name, region, val); err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: name + " env update → deploys a new revision"}
			},
		}
	case "image":
		if val == "" {
			return m, nil
		}
		m.dlg = &dialog{
			prompt: "Running (deploys a new revision):\n\n" + cli.ImagePreview(name, region, val) + "\n\nContinue?",
			onYes: func() tea.Msg {
				ctx, cancel := ctxTimeout()
				defer cancel()
				if _, err := cli.SetImage(ctx, name, region, val); err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: name + " image → " + imageTag(val) + " deploy"}
			},
		}
	}
	return m, nil
}
