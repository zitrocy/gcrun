package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yourname/gcrun/internal/gcloud"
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
		subtitleStyle.Render("  네트워크 토폴로지 / 연결성") + "\n")

	if !m.topoLoaded {
		b.WriteString("\n" + subtitleStyle.Render("토폴로지 수집 중…"))
		m.netVP.SetContent(b.String())
		return
	}

	// ---- Topology tree ----
	acc := lipgloss.NewStyle().Foreground(colAccent)
	acc2 := lipgloss.NewStyle().Foreground(colAccent2)
	dim := subtitleStyle

	b.WriteString("\n" + helpSectionStyle.Render("▌ 토폴로지") + "\n")
	b.WriteString(acc2.Render("◆ 당신 (laptop)") + dim.Render("  — VPC 밖") + "\n")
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
		b.WriteString(acc.Render("│ ") + dim.Render("백엔드 / 사설 리소스  (↑↓+Enter 또는 번호로 bastion 경유 접속):") + "\n")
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
					kindIcon(e.Kind)+" "+fmt.Sprintf("%-10s", e.Kind)+fmt.Sprintf("%-22s", e.IP+port)+e.Name)
			}
			b.WriteString(acc.Render("│ ") + sel + num + " " + body + "\n")
		}
	}
	b.WriteString(acc.Render("└─") + "\n")

	// ---- Connectivity ----
	b.WriteString("\n" + helpSectionStyle.Render("▌ 연결성 테스트") + "\n")
	if len(m.connResults) == 0 && !m.connRunning {
		b.WriteString(dim.Render("laptop 테스트 실행 중… · ") +
			footerKeyStyle.Render("t") + dim.Render(" 누르면 bastion 경유로 내부까지 검사") + "\n")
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
		srcLabel := "내 노트북에서"
		if src == "bastion" {
			srcLabel = "bastion 안에서 (VPC 내부)"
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
		b.WriteString("\n" + dim.Render("   "+m.spinner.View()+" bastion 경유 테스트 중… (IAP 터널)") + "\n")
	}

	b.WriteString("\n" + dim.Render("t: bastion 경유 내부 연결성 검사 · r: 토폴로지 새로고침 · esc: 뒤로"))
	m.netVP.SetContent(b.String())
}

func orDash(s string) string {
	if s == "" {
		return "(없음)"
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
			m.status = "bastion이 없어 내부 연결성 테스트를 할 수 없습니다"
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

	case key.Matches(msg, m.keys.Web):
		return m, m.openWebTopo(m.selected)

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
		m.status = "bastion이 없어 백엔드에 접속할 수 없습니다"
		return m, clearStatusLater()
	}
	return m, m.startBackendShell(m.topo.Bastions[0], m.topo.Endpoints[idx])
}
