package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func (m *Model) renderDetail() {
	s := m.selected
	var b strings.Builder

	row := func(label, val string) {
		b.WriteString(labelStyle.Render(label) + valueStyle.Render(val) + "\n")
	}
	section := func(name string) {
		b.WriteString(sectionStyle.Render("▌ "+name) + "\n")
	}

	// Header status line
	status := okStyle.Render("Ready")
	if !s.Ready() {
		status = errStyle.Render(s.ReadyReason())
	}
	b.WriteString(lipgloss.NewStyle().Foreground(colCyan).Bold(true).Render(s.Metadata.Name) +
		"   " + statusDot(s.Ready()) + " " + status + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(colAccent).Underline(true).Render(s.Status.URL) + "\n")

	section("개요")
	row("Region", s.Region())
	row("Project", m.project)
	ingress := s.Ingress()
	if s.InternalOnly() {
		ingress += warnStyle.Render("  · 외부 비공개 (b로 bastion 진입)")
	}
	row("Ingress", ingress)
	if v := s.VPCNetwork(); v != "" {
		row("VPC", v)
	}
	row("Latest ready", s.Status.LatestReadyRevisionName)
	row("Latest created", s.Status.LatestCreatedRevisionName)
	row("Service acct", s.Template().Spec.ServiceAccountName)
	row("Created", humanAge(s.Created()))

	section("스케일링 & 실행")
	row("Min / Max", s.MinScale()+" / "+s.MaxScale())
	row("Concurrency", fmt.Sprintf("%d", s.Template().Spec.ContainerConcurrency))
	row("Timeout", fmt.Sprintf("%ds", s.Template().Spec.TimeoutSeconds))

	section("컨테이너")
	c := s.Container()
	row("Image", c.Image)
	row("CPU / Mem", s.CPU()+" / "+s.Memory())
	if len(c.Ports) > 0 {
		row("Port", fmt.Sprintf("%d (%s)", c.Ports[0].ContainerPort, c.Ports[0].Name))
	}

	section(fmt.Sprintf("환경변수 (%d)", len(c.Env)))
	if len(c.Env) == 0 {
		b.WriteString(subtitleStyle.Render("  (없음)") + "\n")
	}
	for _, e := range c.Env {
		val := e.Value
		if e.ValueFrom != nil && e.ValueFrom.SecretKeyRef != nil {
			val = warnStyle.Render(fmt.Sprintf("🔒 secret:%s/%s", e.ValueFrom.SecretKeyRef.Name, e.ValueFrom.SecretKeyRef.Key))
		}
		b.WriteString(labelStyle.Foreground(colAccent2).Render("  "+e.Name) + valueStyle.Render(val) + "\n")
	}

	section("트래픽 분할")
	if len(s.Status.Traffic) == 0 {
		b.WriteString(subtitleStyle.Render("  (정보 없음)") + "\n")
	}
	for _, t := range s.Status.Traffic {
		name := t.RevisionName
		if t.LatestRevision {
			name += " (latest)"
		}
		tag := ""
		if t.Tag != "" {
			tag = "  #" + t.Tag
		}
		bar := trafficBar(t.Percent, 20)
		b.WriteString(fmt.Sprintf("  %s %3d%%  %s%s\n", bar, t.Percent, name, tag))
	}

	m.detailVP.SetContent(b.String())
	m.detailVP.GotoTop()
}

func trafficBar(pct, width int) string {
	return gradientBar(pct, width)
}

func humanAge(t time.Time) string {
	if t.IsZero() {
		return "?"
	}
	return t.Local().Format("2006-01-02 15:04") + "  (" + relTime(t) + ")"
}

func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "방금"
	case d < time.Hour:
		return fmt.Sprintf("%d분 전", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d시간 전", int(d.Hours()))
	default:
		return fmt.Sprintf("%d일 전", int(d.Hours()/24))
	}
}

func (m Model) updateDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.state = viewServices
		return m, nil

	case key.Matches(msg, m.keys.Revisions):
		m.state = viewRevisions
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadRevisions(m.selected))

	case key.Matches(msg, m.keys.Logs):
		return m.openLogs(m.selected, viewDetail)

	case key.Matches(msg, m.keys.YAML):
		m.returnTo = viewDetail
		m.state = viewYAML
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadYAML(m.selected))

	case key.Matches(msg, m.keys.ToLatest):
		svc := m.selected
		m.dlg = &dialog{
			prompt: fmt.Sprintf("%s 의 트래픽을 100%% 최신 리비전으로 보낼까요?", svc.Metadata.Name),
			onYes: func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				_, err := m.cli.MigrateTrafficLatest(ctx, svc)
				if err != nil {
					return actionMsg{err: err}
				}
				return actionMsg{text: svc.Metadata.Name + " 트래픽을 최신 리비전으로 이동했습니다"}
			},
		}
		return m, nil

	case key.Matches(msg, m.keys.Open):
		return m, openBrowser(m.selected.Status.URL)

	case key.Matches(msg, m.keys.Proxy):
		return m, m.startProxy(m.selected)

	case key.Matches(msg, m.keys.Shell):
		return m, m.startShell(m.selected)

	case key.Matches(msg, m.keys.Bastion):
		return m.openBastion(m.selected, viewDetail)

	case key.Matches(msg, m.keys.Monitor):
		return m.openMonitoring(m.selected, viewDetail)

	case key.Matches(msg, m.keys.Context):
		return m.openContext()

	case key.Matches(msg, m.keys.Network):
		return m.openNetwork(m.selected, viewDetail)

	case key.Matches(msg, m.keys.Web):
		return m, m.openWebTopo(m.selected)

	// write actions (confirm dialog shows the exact gcloud command)
	case msg.String() == "s":
		m.openWrite("scale")
		return m, nil
	case msg.String() == "e":
		m.openWrite("env")
		return m, nil
	case msg.String() == "i":
		m.openWrite("image")
		return m, nil

	case key.Matches(msg, m.keys.Refresh):
		m.loading = true
		return m, tea.Batch(m.spinner.Tick, m.loadServices())
	}

	var cmd tea.Cmd
	m.detailVP, cmd = m.detailVP.Update(msg)
	return m, cmd
}
