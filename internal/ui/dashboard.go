package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yourname/gcrun/internal/gcloud"
)

// The services view is a dashboard:
//   left  = service list (name … traffic)
//   right = [ 컨테이너 | 인스턴스 | Advisor ]  (top row, 3 columns)
//           모니터링 (CPU · MEM · NET)         (middle)
//           로그 (최근 ~100줄, 자세히는 l)     (bottom, scrollable)
// Tab / mouse click moves focus (list ↔ 모니터링 ↔ 로그); the wheel scrolls it.

func (m *Model) renderDashboard() {
	s, ok := m.currentService()
	if !ok {
		m.dmonVP.SetContent(subtitleStyle.Render("서비스 없음"))
		m.dlogVP.SetContent("")
		return
	}
	m.dmonVP.SetContent(m.renderDashMonitor(s))
	m.dlogVP.SetContent(m.renderDashLogs(s))
	m.dlogVP.GotoBottom()
}

func (m Model) renderContainer(s gcloud.Service) string {
	if s.Metadata.Name == "" {
		return subtitleStyle.Render("—")
	}
	var b strings.Builder
	dim := subtitleStyle
	val := lipgloss.NewStyle().Foreground(colFg)
	row := func(k, v string) { b.WriteString(dim.Render(fmt.Sprintf("%-11s", k)) + val.Render(v) + "\n") }
	c := s.Container()
	row("Image", imageTag(c.Image))
	row("CPU/Mem", s.CPU()+" / "+s.Memory())
	if len(c.Ports) > 0 {
		row("Port", fmt.Sprintf("%d", c.Ports[0].ContainerPort))
	}
	row("Concur", fmt.Sprintf("%d", s.Template().Spec.ContainerConcurrency))
	row("Timeout", fmt.Sprintf("%ds", s.Template().Spec.TimeoutSeconds))
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderInstance(s gcloud.Service) string {
	if s.Metadata.Name == "" {
		return subtitleStyle.Render("—")
	}
	var b strings.Builder
	dim := subtitleStyle
	val := lipgloss.NewStyle().Foreground(colFg)
	row := func(k, v string) { b.WriteString(dim.Render(fmt.Sprintf("%-11s", k)) + v + "\n") }
	cur := "…"
	idle := "…"
	if m.dashMetricsName == s.Metadata.Name {
		cur = fmt.Sprintf("%.0f", gcloud.Last(m.dashMetrics.InstActive))
		idle = fmt.Sprintf("%.0f", gcloud.Last(m.dashMetrics.InstIdle))
	}
	row("cur / max", lipgloss.NewStyle().Foreground(colCyan).Bold(true).Render(cur)+dim.Render(" / ")+val.Render(s.MaxScale()))
	row("min", val.Render(s.MinScale()))
	row("idle", val.Render(idle))
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderAdvisorPane(s gcloud.Service) string {
	if s.Metadata.Name == "" {
		return subtitleStyle.Render("—")
	}
	var b strings.Builder
	val := lipgloss.NewStyle().Foreground(colFg)
	fs := analyze(s, m.dashMetrics, m.dashMetricsName == s.Metadata.Name)
	for _, f := range fs {
		b.WriteString(sevDot(f.sev) + " " + val.Render(f.msg) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (m Model) renderDashLogs(s gcloud.Service) string {
	if m.dashLogsName != s.Metadata.Name {
		if m.dashLoading {
			return subtitleStyle.Render(m.spinner.View() + " 로그 불러오는 중…")
		}
		return subtitleStyle.Render("로그 대기 중…")
	}
	if len(m.dashLogs) == 0 {
		return subtitleStyle.Render("로그 없음")
	}
	var b strings.Builder
	dim := subtitleStyle
	for _, e := range m.dashLogs { // already capped at ~100 by the fetch
		line := dim.Render(e.Timestamp.Local().Format("15:04:05")) + " " + sevPill(e.Severity) + " " + e.Message
		b.WriteString(truncate(line, m.dlogVP.Width-1) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func sevDot(sev int) string {
	switch sev {
	case 2:
		return lipgloss.NewStyle().Foreground(colRed).Render("●")
	case 1:
		return lipgloss.NewStyle().Foreground(colYellow).Render("●")
	default:
		return lipgloss.NewStyle().Foreground(colGreen).Render("●")
	}
}

func (m Model) renderDashMonitor(s gcloud.Service) string {
	if m.dashMetricsName != s.Metadata.Name {
		if m.dashLoading {
			return subtitleStyle.Render(m.spinner.View() + " 메트릭 불러오는 중…")
		}
		return subtitleStyle.Render("메트릭 대기 중… (커서 머무르면 자동 로드)")
	}
	rm := m.dashMetrics
	var b strings.Builder
	dim := subtitleStyle
	w := m.dmonVP.Width - 24
	if w < 8 {
		w = 8
	}

	line := func(label, spark, now, max string, st lipgloss.Style) {
		b.WriteString(dim.Render(fmt.Sprintf("%-7s", label)) + st.Render(spark) + "  " +
			lipgloss.NewStyle().Foreground(colFg).Bold(true).Render(now) +
			dim.Render("  max "+max) + "\n")
	}

	// requests / errors (context)
	total := gcloud.SumLast(rm.ReqByClass)
	errRate := 0.0
	if total > 0 {
		errRate = gcloud.Last(rm.ReqByClass["5xx"]) / total * 100
	}
	b.WriteString(dim.Render("req ") + lipgloss.NewStyle().Foreground(colFg).Bold(true).Render(fmt.Sprintf("%.2f/s", total)) +
		dim.Render("   5xx ") + errSev(errRate).Render(fmt.Sprintf("%.1f%%", errRate)) + "\n\n")

	plain := lipgloss.NewStyle()
	cpu := gcloud.Last(rm.CPU)
	line("CPU", gaugeBar(cpu, w, cpuStyle(cpu)), pct(cpu), pct(gcloud.SeriesMax(rm.CPU)), plain)
	mem := gcloud.Last(rm.Mem)
	line("MEM", gaugeBar(mem, w, cpuStyle(mem)), pct(mem), pct(gcloud.SeriesMax(rm.Mem)), plain)
	rx := rm.NetRx
	line("NET↓", sparkline(rx, gcloud.SeriesMax(rx), w), humanBps(gcloud.Last(rx)), humanBps(gcloud.SeriesMax(rx)),
		lipgloss.NewStyle().Foreground(colAccent))
	tx := rm.NetTx
	line("NET↑", sparkline(tx, gcloud.SeriesMax(tx), w), humanBps(gcloud.Last(tx)), humanBps(gcloud.SeriesMax(tx)),
		lipgloss.NewStyle().Foreground(colAccent2))

	// latency
	b.WriteString("\n")
	latMax := seriesMax(rm.P50, rm.P95, rm.P99)
	line("p50", sparkline(rm.P50, latMax, w), fmtLatency(gcloud.Last(rm.P50)), fmtLatency(gcloud.SeriesMax(rm.P50)),
		lipgloss.NewStyle().Foreground(colGreen))
	line("p95", sparkline(rm.P95, latMax, w), fmtLatency(gcloud.Last(rm.P95)), fmtLatency(gcloud.SeriesMax(rm.P95)),
		lipgloss.NewStyle().Foreground(colYellow))
	line("p99", sparkline(rm.P99, latMax, w), fmtLatency(gcloud.Last(rm.P99)), fmtLatency(gcloud.SeriesMax(rm.P99)),
		lipgloss.NewStyle().Foreground(colOrange))

	b.WriteString("\n" + dim.Render(fmt.Sprintf("최근 %d분 · m으로 상세 모니터링", rm.WindowMin)))
	return b.String()
}

func pct(frac float64) string { return fmt.Sprintf("%.0f%%", frac*100) }

func humanBps(b float64) string {
	switch {
	case b >= 1e6:
		return fmt.Sprintf("%.1fMB/s", b/1e6)
	case b >= 1e3:
		return fmt.Sprintf("%.1fKB/s", b/1e3)
	default:
		return fmt.Sprintf("%.0fB/s", b)
	}
}

func errSev(rate float64) lipgloss.Style {
	switch {
	case rate >= 5:
		return lipgloss.NewStyle().Foreground(colRed)
	case rate > 0:
		return lipgloss.NewStyle().Foreground(colYellow)
	default:
		return lipgloss.NewStyle().Foreground(colGreen)
	}
}

// paneBox wraps content in a bordered box of total size w×h with a title line.
// base is the panel's signature border color; focused panels go bright accent.
func paneBox(title, content string, w, h int, focused bool, base lipgloss.Color) string {
	bc := base
	tc := base
	if focused {
		bc = colAccent
		tc = colCyan
	}
	inner := lipgloss.NewStyle().Foreground(tc).Bold(true).Render(title) + "\n" + content
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(bc).
		Width(w - 2).
		Height(h - 2).
		Render(inner)
}

func (m Model) dashboardView() string {
	if len(m.services) == 0 && !m.loading && m.err == nil {
		return lipgloss.NewStyle().Foreground(colDim).Padding(1, 2).
			Render("이 프로젝트/리전에 Cloud Run 서비스가 없습니다.")
	}
	bodyH := m.height - 2
	if bodyH < 3 {
		bodyH = 3
	}

	// narrow terminal → list only
	if m.width < 80 {
		return paneBox("Services", m.table.View(), m.width, bodyH, true, colCyan)
	}

	leftW := m.leftW
	rightW := m.width - leftW
	s, _ := m.currentService()

	left := paneBox("Services", m.table.View(), leftW, bodyH, m.dashFocus == 0, colCyan)

	// top row: 컨테이너 | 인스턴스 | Advisor  (abtop-style colored panels)
	colW := rightW / 3
	cont := paneBox("컨테이너", m.renderContainer(s), colW, m.dashTopH, false, colAccent)
	inst := paneBox("인스턴스", m.renderInstance(s), colW, m.dashTopH, false, colAccent2)
	adv := paneBox("Advisor", m.renderAdvisorPane(s), rightW-2*colW, m.dashTopH, false, colYellow)
	top := lipgloss.JoinHorizontal(lipgloss.Top, cont, inst, adv)

	mon := paneBox("모니터링 · CPU/MEM/NET", m.dmonVP.View(), rightW, m.dashMonH, m.dashFocus == 1, colGreen)
	logs := paneBox("로그 · 최근 (l: 자세히)", m.dlogVP.View(), rightW, m.dashLogH, m.dashFocus == 2, colAccent2)
	right := lipgloss.JoinVertical(lipgloss.Left, top, mon, logs)
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

// handleDashMouse focuses a section on click and scrolls the focused one on wheel.
func (m Model) handleDashMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelDown:
		switch m.dashFocus {
		case 1:
			var c tea.Cmd
			m.dmonVP, c = m.dmonVP.Update(msg)
			return m, c
		case 2:
			var c tea.Cmd
			m.dlogVP, c = m.dlogVP.Update(msg)
			return m, c
		default:
			if msg.Button == tea.MouseButtonWheelUp {
				m.table.MoveUp(1)
			} else {
				m.table.MoveDown(1)
			}
			sched := m.scheduleDashMetrics()
			m.renderDashboard()
			return m, sched
		}
	}

	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		switch {
		case m.width < 80 || msg.X < m.leftW:
			m.dashFocus = 0
		case msg.Y >= m.dashLogTop:
			m.dashFocus = 2
		case msg.Y >= m.dashMonTop:
			m.dashFocus = 1
		default:
			m.dashFocus = 0 // top info row / header
		}
		m.renderDashboard()
	}
	return m, nil
}
