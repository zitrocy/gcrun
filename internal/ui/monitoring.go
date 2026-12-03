package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

var sparkRunes = []rune("▁▂▃▄▅▆▇█")

// openMonitoring switches to the metrics dashboard for a service.
func (m Model) openMonitoring(svc gcloud.Service, from viewState) (tea.Model, tea.Cmd) {
	m.selected = svc
	m.returnTo = from
	m.state = viewMonitoring
	m.monLoaded = false
	m.loading = true
	m.renderMonitoring()
	return m, tea.Batch(m.spinner.Tick, m.loadMetrics(svc), monTick())
}

// sparkline renders points as block characters scaled to the series max.
// sparkline renders points as a FIXED-width bar (resampled to `width` columns)
// so every metric's bar lines up regardless of how many data points it has.
func sparkline(points []float64, max float64, width int) string {
	if width <= 0 {
		width = 24
	}
	if len(points) == 0 {
		return lipgloss.NewStyle().Foreground(colDimmer).Render(strings.Repeat("·", width))
	}
	if max <= 0 {
		max = seriesMax(points)
	}
	n := len(points)
	var b strings.Builder
	for j := 0; j < width; j++ {
		// map column j → source bucket (peak within the bucket so spikes show)
		lo := j * n / width
		hi := (j + 1) * n / width
		if hi <= lo {
			hi = lo + 1
		}
		if hi > n {
			hi = n
		}
		v := 0.0
		for k := lo; k < hi; k++ {
			if points[k] > v {
				v = points[k]
			}
		}
		idx := 0
		if max > 0 {
			idx = int(v / max * float64(len(sparkRunes)-1))
		}
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparkRunes) {
			idx = len(sparkRunes) - 1
		}
		b.WriteRune(sparkRunes[idx])
	}
	return b.String()
}

var eighths = []rune("▏▎▍▌▋▊▉")

// gaugeBar renders a fixed-width segmented meter (abtop-style): full blocks +
// a fractional sub-cell block, remainder dim. `st` colors the filled part.
func gaugeBar(frac float64, width int, st lipgloss.Style) string {
	if width < 1 {
		width = 1
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	units := frac * float64(width)
	full := int(units)
	var b strings.Builder
	for i := 0; i < full && i < width; i++ {
		b.WriteRune('█')
	}
	used := full
	if used < width && units-float64(full) > 0.05 {
		idx := int((units - float64(full)) * 8)
		if idx > 6 {
			idx = 6
		}
		b.WriteRune(eighths[idx])
		used++
	}
	out := st.Render(b.String())
	if used < width {
		out += lipgloss.NewStyle().Foreground(colDimmer).Render(strings.Repeat("░", width-used))
	}
	return out
}

// maxAt returns the max value and the clock time it occurred (HH:MM), inferring
// timestamps from the aligned window (last point ≈ end).
func maxAt(points []float64, alignSec int, end time.Time) (float64, string) {
	if len(points) == 0 {
		return 0, "—"
	}
	bi := 0
	for i, v := range points {
		if v > points[bi] {
			bi = i
		}
	}
	if end.IsZero() {
		return points[bi], "—"
	}
	ts := end.Add(-time.Duration(len(points)-1-bi) * time.Duration(alignSec) * time.Second)
	return points[bi], ts.Local().Format("15:04")
}

func seriesMax(pointsList ...[]float64) float64 {
	max := 0.0
	for _, pts := range pointsList {
		for _, p := range pts {
			if p > max {
				max = p
			}
		}
	}
	return max
}

func fmtLatency(ms float64) string {
	if ms <= 0 {
		return "—"
	}
	if ms >= 1000 {
		return fmt.Sprintf("%.2fs", ms/1000)
	}
	return fmt.Sprintf("%.0fms", ms)
}

func (m *Model) renderMonitoring() {
	rm := m.metrics
	var b strings.Builder
	dim := subtitleStyle
	fgBold := lipgloss.NewStyle().Foreground(colFg).Bold(true)

	win := fmt.Sprintf("Last %d min", m.monWindow)
	if m.monWindow >= 60 {
		win = fmt.Sprintf("Last %d h", m.monWindow/60)
	}
	auto := "Manual"
	if m.monAuto {
		auto = "Auto 30s"
	}
	b.WriteString(lipgloss.NewStyle().Foreground(colCyan).Bold(true).Render(m.selected.Metadata.Name) +
		dim.Render(fmt.Sprintf("   %s · every %ds · refresh %s", win, rm.AlignSec, auto)) + "\n")

	if !m.monLoaded {
		b.WriteString("\n" + dim.Render("loading metrics…"))
		m.monVP.SetContent(b.String())
		return
	}

	// consistent bar width so every metric lines up
	barW := clampInt(m.monVP.Width-52, 18, 80)

	// row: label | fixed-width bar | now value | max value @ time
	row := func(label, spark, now string, maxVal float64, maxFmt func(float64) string, maxSeries []float64, st lipgloss.Style) {
		mv, mt := maxAt(maxSeries, rm.AlignSec, rm.End)
		b.WriteString(
			labelStyle.Render(label) +
				st.Render(spark) + "  " +
				fgBold.Width(12).Render(now) +
				dim.Render("max "+maxFmt(mv)+" @"+mt) + "\n")
		_ = maxVal
	}
	pctF := func(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }
	msF := func(f float64) string { return fmtLatency(f) }
	bpsF := func(f float64) string { return humanBps(f) }

	// ===== resources — percentage metrics as gauge bars (abtop style) =====
	b.WriteString("\n" + helpSectionStyle.Render("▌ Resources") + "\n")
	plain := lipgloss.NewStyle()
	cpu, mem := gcloud.Last(rm.CPU), gcloud.Last(rm.Mem)
	row("CPU", gaugeBar(cpu, barW, cpuStyle(cpu)), pctF(cpu), 0, pctF, rm.CPU, plain)
	row("Memory", gaugeBar(mem, barW, cpuStyle(mem)), pctF(mem), 0, pctF, rm.Mem, plain)

	maxScale := m.selected.MaxScale()
	active := gcloud.Last(rm.InstActive)
	instFrac := 0.0
	if mx, err := strconv.Atoi(maxScale); err == nil && mx > 0 {
		instFrac = active / float64(mx)
	}
	instNow := fmt.Sprintf("%.0f / %s", active, maxScale)
	row("Instances", gaugeBar(instFrac, barW, lipgloss.NewStyle().Foreground(colAccent2)), instNow, 0,
		func(f float64) string { return fmt.Sprintf("%.0f", f) }, rm.InstActive, plain)
	row("NET↓", sparkline(rm.NetRx, seriesMax(rm.NetRx), barW), humanBps(gcloud.Last(rm.NetRx)), 0, bpsF, rm.NetRx,
		lipgloss.NewStyle().Foreground(colAccent))
	row("NET↑", sparkline(rm.NetTx, seriesMax(rm.NetTx), barW), humanBps(gcloud.Last(rm.NetTx)), 0, bpsF, rm.NetTx,
		lipgloss.NewStyle().Foreground(colCyan))

	// ===== traffic =====
	b.WriteString("\n" + helpSectionStyle.Render("▌ Services") + "\n")
	total := gcloud.SumLast(rm.ReqByClass)
	var reqShape []float64
	for _, cls := range []string{"2xx", "3xx", "4xx", "5xx"} {
		if p, ok := rm.ReqByClass[cls]; ok && len(p) > len(reqShape) {
			reqShape = p
		}
	}
	var classParts []string
	for _, cls := range gcloud.SortedClasses(rm.ReqByClass) {
		classParts = append(classParts, severityForClass(cls).Render(fmt.Sprintf("%s %.2f", cls, gcloud.Last(rm.ReqByClass[cls]))))
	}
	b.WriteString(labelStyle.Render("requests req/s") +
		lipgloss.NewStyle().Foreground(colGreen).Render(sparkline(reqShape, seriesMax(reqShape), barW)) + "  " +
		fgBold.Width(12).Render(fmt.Sprintf("%.2f/s", total)) + dim.Render(strings.Join(classParts, " ")) + "\n")

	errRate := 0.0
	if total > 0 {
		errRate = gcloud.Last(rm.ReqByClass["5xx"]) / total * 100
	}
	errPct := func(f float64) string { return fmt.Sprintf("%.1f%%", f) }
	// per-bucket error ratio (%) so the bar + max@time are meaningful
	errSeries := rm.ReqByClass["5xx"]
	errRatio := make([]float64, len(errSeries))
	for i := range errSeries {
		var tot float64
		for _, pts := range rm.ReqByClass {
			if i < len(pts) {
				tot += pts[i]
			}
		}
		if tot > 0 {
			errRatio[i] = errSeries[i] / tot * 100
		}
	}
	row("5xx error rate", gaugeBar(errRate/100, barW, errSev(errRate)), errSev(errRate).Render(errPct(errRate)), 0,
		errPct, errRatio, plain)

	latMax := seriesMax(rm.P50, rm.P95, rm.P99)
	row("p50 latency", sparkline(rm.P50, latMax, barW), fmtLatency(gcloud.Last(rm.P50)), 0, msF, rm.P50, lipgloss.NewStyle().Foreground(colGreen))
	row("p95 latency", sparkline(rm.P95, latMax, barW), fmtLatency(gcloud.Last(rm.P95)), 0, msF, rm.P95, lipgloss.NewStyle().Foreground(colYellow))
	row("p99 latency", sparkline(rm.P99, latMax, barW), fmtLatency(gcloud.Last(rm.P99)), 0, msF, rm.P99, lipgloss.NewStyle().Foreground(colOrange))

	b.WriteString("\n" + dim.Render("W window · a auto-refresh · r refresh · l full logs · esc back"))
	m.monVP.SetContent(b.String())
}

func severityForClass(cls string) lipgloss.Style {
	switch cls {
	case "5xx":
		return lipgloss.NewStyle().Foreground(colRed)
	case "4xx":
		return lipgloss.NewStyle().Foreground(colYellow)
	case "2xx":
		return lipgloss.NewStyle().Foreground(colGreen)
	default:
		return subtitleStyle
	}
}

func cpuStyle(frac float64) lipgloss.Style {
	switch {
	case frac >= 0.8:
		return lipgloss.NewStyle().Foreground(colRed)
	case frac >= 0.6:
		return lipgloss.NewStyle().Foreground(colYellow)
	default:
		return lipgloss.NewStyle().Foreground(colGreen)
	}
}

func (m Model) updateMonitoring(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = m.returnTo
		if m.state == viewDetail {
			m.renderDetail()
		}
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadMetrics(m.selected))

	case key.Matches(msg, m.keys.Logs):
		return m.openLogs(m.selected, viewMonitoring)

	case key.Matches(msg, m.keys.Window):
		// cycle 30m → 1h → 3h → 6h
		switch m.monWindow {
		case 30:
			m.monWindow = 60
		case 60:
			m.monWindow = 180
		case 180:
			m.monWindow = 360
		default:
			m.monWindow = 30
		}
		m.loading = true
		m.savePrefs()
		return m, tea.Batch(m.spinner.Tick, m.loadMetrics(m.selected))

	case msg.String() == "a":
		m.monAuto = !m.monAuto
		m.renderMonitoring()
		if m.monAuto {
			return m, monTick()
		}
		return m, nil
	}

	var cmd tea.Cmd
	m.monVP, cmd = m.monVP.Update(msg)
	return m, cmd
}
