package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// openNetwork shows the topology + connectivity view for a service. Topology +
// laptop probes load immediately; bastion probes run on demand (t).
func (m Model) openNetwork(svc gcloud.Service, from viewState) (tea.Model, tea.Cmd) {
	m.selected = svc
	m.returnTo = from
	m.state = viewNetwork
	m.topoLoaded = false
	m.connResults = nil
	m.connRunning = false
	m.netSel = 0
	m.loading = true
	m.renderNetwork()
	return m, tea.Batch(m.spinner.Tick, m.loadTopology(svc), m.runLaptopProbes(svc))
}

func kindIcon(kind string) string {
	switch kind {
	case "Internal LB":
		return "⚖"
	case "Cloud SQL":
		return "🗄"
	case "Redis":
		return "⚡"
	case "Kafka":
		return "✉"
	case "ELK":
		return "🔍"
	default:
		return "•"
	}
}

func (m *Model) renderNetwork() {
	t := m.topo
	var b strings.Builder

	b.WriteString(lipgloss.NewStyle().Foreground(colCyan).Bold(true).Render(m.selected.Metadata.Name) +
		subtitleStyle.Render("  network topology / connectivity") + "\n")

	if !m.topoLoaded {
		b.WriteString("\n" + subtitleStyle.Render("collecting topology…"))
		m.netVP.SetContent(b.String())
		return
	}

	// ---- Topology tree ----
	acc := lipgloss.NewStyle().Foreground(colAccent)
	acc2 := lipgloss.NewStyle().Foreground(colAccent2)
	dim := subtitleStyle

	b.WriteString("\n" + helpSectionStyle.Render("▌ Topology") + "\n")
	b.WriteString(acc2.Render("◆ you (laptop)") + dim.Render("  — outside the VPC") + "\n")
	if len(t.Bastions) > 0 {
		b.WriteString(dim.Render("│  └─ IAP SSH ─▶ ") + "\n")
	}
	b.WriteString(acc.Render("┌─ VPC ") + lipgloss.NewStyle().Foreground(colCyan).Render(orDash(t.VPC)) + "\n")

	for _, bs := range t.Bastions {
		b.WriteString(acc.Render("│ ") + "🛡 " + lipgloss.NewStyle().Foreground(colGreen).Render(bs.Name) +
			dim.Render(fmt.Sprintf("  %s  %s", bs.InternalIP, bs.Zone)) + "\n")
	}

	// LB → service
	if t.LB.LBIP != "" {
		line := acc.Render("│ ") + "⚖ Internal LB " + lipgloss.NewStyle().Foreground(colYellow).Render(t.LB.LBIP)
		if t.LB.Host != "" {
			line += dim.Render("  Host: ") + lipgloss.NewStyle().Foreground(colFg).Render(t.LB.Host)
		}
		b.WriteString(line + "\n")
		b.WriteString(acc.Render("│ ") + dim.Render("   └─▶ ") + acc2.Render("☁ "+t.Service) +
			dim.Render("  ["+t.Ingress+"]") + "\n")
	} else {
		b.WriteString(acc.Render("│ ") + acc2.Render("☁ "+t.Service) + dim.Render("  ["+t.Ingress+"]") + "\n")
	}

	// backends (↑↓ select + Enter, or 1-9 → connect via bastion)
	if len(t.Endpoints) > 0 {
		b.WriteString(acc.Render("│ ") + dim.Render("Backends / private resources  (↑↓+Enter or a number to reach via bastion):") + "\n")
		for i, e := range t.Endpoints {
			port := ""
			if e.Port > 0 {
				port = fmt.Sprintf(":%d", e.Port)
			}
			num := " ·"
			if i < 9 {
				num = lipgloss.NewStyle().Foreground(colAccent2).Bold(true).Render(fmt.Sprintf("%d.", i+1))
			}
			sel := "  "
			body := kindIcon(e.Kind) + " " +
				lipgloss.NewStyle().Foreground(colFg).Render(fmt.Sprintf("%-10s", e.Kind)) +
				lipgloss.NewStyle().Foreground(colCyan).Render(fmt.Sprintf("%-22s", e.IP+port)) +
				lipgloss.NewStyle().Foreground(colFg).Render(e.Name)
			if i == m.netSel {
				sel = lipgloss.NewStyle().Foreground(colAccent2).Bold(true).Render("▸ ")
				body = lipgloss.NewStyle().Foreground(colCyan).Bold(true).Render(
					kindIcon(e.Kind) + " " + fmt.Sprintf("%-10s", e.Kind) + fmt.Sprintf("%-22s", e.IP+port) + e.Name)
			}
			b.WriteString(acc.Render("│ ") + sel + num + " " + body + "\n")
		}
	}
	b.WriteString(acc.Render("└─") + "\n")

	// ---- Connectivity ----
	b.WriteString("\n" + helpSectionStyle.Render("▌ Connectivity test") + "\n")
	if len(m.connResults) == 0 && !m.connRunning {
		b.WriteString(dim.Render("running laptop test… · ") +
			footerKeyStyle.Render("t") + dim.Render(" press to check all the way to internal via bastion") + "\n")
	}
	dotOK := lipgloss.NewStyle().Foreground(colGreen).Render("●")
	dotNo := lipgloss.NewStyle().Foreground(colRed).Render("●")
	for _, src := range []string{"laptop", "bastion"} {
		var rows []gcloud.ConnResult
		for _, r := range m.connResults {
			if r.Source == src {
				rows = append(rows, r)
			}
		}
		if len(rows) == 0 {
			continue
		}
		srcLabel := "from my laptop"
		if src == "bastion" {
			srcLabel = "inside the bastion (in-VPC)"
		}
		b.WriteString(dim.Render("  ["+srcLabel+"]") + "\n")
		for _, r := range rows {
			dot := dotOK
			if !r.OK {
				dot = dotNo
			}
			b.WriteString("   " + dot + " " +
				lipgloss.NewStyle().Foreground(colFg).Width(34).Render(r.Label) +
				dim.Render(r.Detail) + "\n")
		}
	}
	if m.connRunning {
		b.WriteString("\n" + dim.Render("   "+m.spinner.View()+" testing via bastion… (IAP tunnel)") + "\n")
	}

	b.WriteString("\n" + dim.Render("t: internal connectivity check via bastion · r: refresh topology · esc: back"))
	m.netVP.SetContent(b.String())
}

func orDash(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

func (m Model) updateNetwork(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = m.returnTo
		if m.state == viewDetail {
			m.renderDetail()
		}
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		m.topoLoaded = false
		return m, tea.Batch(m.spinner.Tick, m.loadTopology(m.selected), m.runLaptopProbes(m.selected))

	case key.Matches(msg, m.keys.Probe):
		if len(m.topo.Bastions) == 0 {
			m.status = "No bastion, so the internal connectivity test can't run"
			return m, clearStatusLater()
		}
		if m.connRunning {
			return m, nil
		}
		m.connRunning = true
		m.renderNetwork()
		return m, tea.Batch(m.spinner.Tick, m.runBastionProbes(m.topo.Bastions[0], m.topo))

	// ↑↓ / j k → move the backend selection
	case msg.String() == "up" || msg.String() == "k":
		if m.netSel > 0 {
			m.netSel--
			m.renderNetwork()
		}
		return m, nil
	case msg.String() == "down" || msg.String() == "j":
		if m.netSel < len(m.topo.Endpoints)-1 {
			m.netSel++
			m.renderNetwork()
		}
		return m, nil

	case key.Matches(msg, m.keys.Animate):
		return m.openTopoAnim(m.selected, viewNetwork)

	// Enter → connect to the selected backend
	case key.Matches(msg, m.keys.Enter):
		return m.connectBackend(m.netSel)

	// number key → connect to that backend (1-9)
	case len(msg.String()) == 1 && msg.String() >= "1" && msg.String() <= "9":
		return m.connectBackend(int(msg.String()[0] - '1'))
	}

	var cmd tea.Cmd
	m.netVP, cmd = m.netVP.Update(msg)
	return m, cmd
}

func (m Model) connectBackend(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.topo.Endpoints) {
		return m, nil
	}
	if len(m.topo.Bastions) == 0 {
		m.status = "No bastion, so backends can't be reached"
		return m, clearStatusLater()
	}
	return m, m.startBackendShell(m.topo.Bastions[0], m.topo.Endpoints[idx])
}
