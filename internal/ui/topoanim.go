package ui

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/yourname/gcrun/internal/gcloud"
)

// In-terminal animated topology: request "packets" flow along edges as coloured
// dots (cyan = ok, red = 5xx), nodes pulse. Tick-driven, ~8 fps.

func topoTick() tea.Cmd {
	return tea.Tick(130*time.Millisecond, func(t time.Time) tea.Msg { return topoTickMsg(t) })
}

func (m Model) loadTopoErr(svc gcloud.Service) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rm, err := m.cli.FetchRunMetrics(ctx, svc, 60, 60)
		if err != nil {
			return topoErrMsg{0}
		}
		tot := gcloud.SumLast(rm.ReqByClass)
		f := 0.0
		if tot > 0 {
			f = gcloud.Last(rm.ReqByClass["5xx"]) / tot
		}
		return topoErrMsg{f}
	}
}

func (m Model) openTopoAnim(svc gcloud.Service, from viewState) (tea.Model, tea.Cmd) {
	m.selected = svc
	m.returnTo = from
	m.state = viewTopoAnim
	m.topoAnimT = 0
	cmds := []tea.Cmd{topoTick(), m.loadTopoErr(svc)}
	if m.topo.Service != svc.Metadata.Name {
		m.topoLoaded = false
		m.loading = true
		cmds = append(cmds, m.spinner.Tick, m.loadTopology(svc))
	}
	return m, tea.Batch(cmds...)
}

func (m Model) updateTopoAnim(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = m.returnTo
		if m.state == viewNetwork {
			m.renderNetwork()
		}
		return m, nil
	case key.Matches(msg, m.keys.Web):
		return m, m.openWebTopo(m.selected)
	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		m.topoLoaded = false
		return m, tea.Batch(m.spinner.Tick, m.loadTopology(m.selected), m.loadTopoErr(m.selected))
	}
	return m, nil
}

type acell struct {
	r rune
	c lipgloss.Color
	on bool
}

type anode struct {
	x, y int
	c    lipgloss.Color
	lbl  string
	sub  string
	big  bool
}

var kindColor = map[string]lipgloss.Color{
	"Cloud SQL": colAccent, "Redis": colRed, "Kafka": colAccent2,
	"ELK": colYellow, "Internal LB": colCyan, "기타": colDim,
}
var kindOrder = []string{"Cloud SQL", "Redis", "Kafka", "ELK", "Internal LB", "기타"}

func (m Model) renderTopoAnim() string {
	gw := m.width
	gh := m.height - 2
	if gw < 20 || gh < 8 {
		return "화면이 너무 작습니다"
	}
	if !m.topoLoaded || m.topo.Service != m.selected.Metadata.Name {
		return subtitleStyle.Render(m.spinner.View() + " 토폴로지 수집 중…")
	}
	t := m.topo

	// grid
	grid := make([][]acell, gh)
	for i := range grid {
		grid[i] = make([]acell, gw)
	}
	plot := func(x, y int, r rune, c lipgloss.Color) {
		if x >= 0 && x < gw && y >= 0 && y < gh {
			grid[y][x] = acell{r, c, true}
		}
	}
	text := func(x, y int, s string, c lipgloss.Color) {
		for i, r := range s {
			plot(x+i, y, r, c)
		}
	}
	cx := func(f float64) int { return int(f * float64(gw)) }
	cy := func(f float64) int { return int(f * float64(gh)) }

	// nodes
	nodes := map[string]anode{
		"ingress": {cx(.05), cy(.28), colFg, "요청", "ingress", false},
		"lb":      {cx(.24), cy(.28), colCyan, "LB", orDash(t.LB.LBIP), false},
		"svc":     {cx(.42), cy(.46), flowColor(m.topoAnimErr), t.Service, fmt.Sprintf("5xx %.0f%%", m.topoAnimErr*100), true},
		"you":     {cx(.05), cy(.85), colFg, "당신", "laptop", false},
	}
	if len(t.Bastions) > 0 {
		nodes["bastion"] = anode{cx(.24), cy(.85), colGreen, "bastion", t.Bastions[0].InternalIP, false}
	}
	// backend clusters
	groups := map[string][]gcloud.Endpoint{}
	for _, e := range t.Endpoints {
		groups[e.Kind] = append(groups[e.Kind], e)
	}
	var present []string
	for _, k := range kindOrder {
		if len(groups[k]) > 0 {
			present = append(present, k)
		}
	}
	edges := [][3]interface{}{ // {from, to, err}
		{"ingress", "lb", m.topoAnimErr}, {"lb", "svc", m.topoAnimErr},
	}
	for i, k := range present {
		fy := .46
		if len(present) > 1 {
			fy = .12 + float64(i)*(.74/float64(len(present)-1))
		}
		id := "g" + fmt.Sprint(i)
		lbl := k
		if len(groups[k]) > 1 {
			lbl = fmt.Sprintf("%s ×%d", k, len(groups[k]))
		}
		names := ""
		for j, e := range groups[k] {
			if j > 2 {
				break
			}
			if j > 0 {
				names += "·"
			}
			names += e.Name
		}
		nodes[id] = anode{cx(.66), cy(fy), kindColor[k], lbl, names, false}
		edges = append(edges, [3]interface{}{"svc", id, 0.02})
	}
	ctrlEdges := [][2]string{{"you", "bastion"}, {"bastion", "lb"}}

	// edges: faint dotted path
	drawLine := func(a, b anode, c lipgloss.Color, ch rune, step int) {
		x0, y0, x1, y1 := a.x, a.y, b.x, b.y
		dx := abs(x1 - x0)
		dy := -abs(y1 - y0)
		sx, sy := sign(x1-x0), sign(y1-y0)
		err := dx + dy
		i := 0
		for {
			if i%step == 0 && !(x0 == a.x && y0 == a.y) && !(x0 == b.x && y0 == b.y) {
				plot(x0, y0, ch, c)
			}
			if x0 == x1 && y0 == y1 {
				break
			}
			e2 := 2 * err
			if e2 >= dy {
				err += dy
				x0 += sx
			}
			if e2 <= dx {
				err += dx
				y0 += sy
			}
			i++
		}
	}
	for _, e := range edges {
		a, b := nodes[e[0].(string)], nodes[e[1].(string)]
		drawLine(a, b, colDimmer, '·', 2)
	}
	for _, e := range ctrlEdges {
		if a, ok := nodes[e[0]]; ok {
			if b, ok2 := nodes[e[1]]; ok2 {
				drawLine(a, b, lipgloss.Color("#2a4a30"), '·', 3)
			}
		}
	}

	// particles
	phase := m.topoAnimT * 0.06
	const nP = 4
	drawParts := func(a, b anode, errFrac float64, speed float64, ctrl bool) {
		errCount := int(math.Round(nP * errFrac))
		for k := 0; k < nP; k++ {
			tt := math.Mod(phase*speed+float64(k)/nP, 1.0)
			x := a.x + int(math.Round(float64(b.x-a.x)*tt))
			y := a.y + int(math.Round(float64(b.y-a.y)*tt))
			c := colCyan
			if ctrl {
				c = colGreen
			} else if k < errCount {
				c = colRed
			}
			plot(x, y, '●', c)
		}
	}
	for _, e := range edges {
		a, b := nodes[e[0].(string)], nodes[e[1].(string)]
		sp := 1.0
		if e[0].(string) == "svc" {
			sp = 0.8
		}
		drawParts(a, b, e[2].(float64), sp, false)
	}
	for _, e := range ctrlEdges {
		if a, ok := nodes[e[0]]; ok {
			if b, ok2 := nodes[e[1]]; ok2 {
				drawParts(a, b, 0, 0.6, true)
			}
		}
	}

	// nodes on top
	pulse := 0.5 + 0.5*math.Sin(m.topoAnimT*0.4)
	for _, n := range nodes {
		marker := '●'
		if n.big {
			marker = '◉'
			if pulse > 0.6 {
				marker = '◎'
			}
		}
		plot(n.x, n.y, marker, n.c)
		text(n.x+2, n.y, n.lbl, colFg)
		if n.sub != "" {
			text(n.x+2, n.y+1, n.sub, colDim)
		}
	}
	// VPC label
	text(cx(.19), cy(.05), "VPC "+t.VPC, colDim)

	return renderGrid(grid)
}

func renderGrid(grid [][]acell) string {
	var b strings.Builder
	for y, row := range grid {
		i := 0
		for i < len(row) {
			if !row[i].on {
				b.WriteByte(' ')
				i++
				continue
			}
			c := row[i].c
			var run strings.Builder
			for i < len(row) && row[i].on && row[i].c == c {
				run.WriteRune(row[i].r)
				i++
			}
			b.WriteString(lipgloss.NewStyle().Foreground(c).Render(run.String()))
		}
		if y < len(grid)-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func flowColor(errFrac float64) lipgloss.Color {
	if errFrac >= 0.05 {
		return colRed
	}
	return colCyan
}
func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
func sign(a int) int {
	if a > 0 {
		return 1
	}
	if a < 0 {
		return -1
	}
	return 0
}
