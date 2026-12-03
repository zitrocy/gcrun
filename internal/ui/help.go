package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type helpEntry struct{ key, desc string }
type helpGroup struct {
	title   string
	intro   string // optional paragraph shown under the title
	entries []helpEntry
}

// helpGroups is the full reference shown by '?'. gcon's help is sparse — this
// is intentionally exhaustive, grouped by context, and explains *why* (e.g. the
// Cloud Run no-exec caveat) rather than just listing keys.
var helpGroups = []helpGroup{
	{title: "Global", entries: []helpEntry{
		{"?", "Open/close this help · ↑↓ to scroll"},
		{"q  /  Ctrl+C", "Quit the program. Esc never quits."},
		{"Esc", "Back one screen. At the top of the service list it only clears the active filter."},
		{"r", "Refresh the current screen (re-query gcloud)."},
	}},
	{title: "Move (shared by list and viewport)", entries: []helpEntry{
		{"↑ / k", "One line up"},
		{"↓ / j", "One line down"},
		{"g / Home", "Jump to the top"},
		{"G / End", "Jump to the bottom"},
		{"PgUp / Ctrl+U", "Page up"},
		{"PgDn / Ctrl+D", "Page down"},
		{"Mouse wheel", "Scroll (mouse-capable terminals)"},
	}},
	{title: "Service list", entries: []helpEntry{
		{"1/2/3 · Tab", "Section focus: 1 resources (list) · 2 monitor · 3 logs (Cmd+number is captured by the terminal)"},
		{"Enter", "View the selected service"},
		{"l", "Log viewer (live tail)"},
		{"m", "Monitoring dashboard (metrics)"},
		{"y", "View YAML (describe)"},
		{"o", "Open the service URL in your default browser"},
		{"b", "Enter the VPC via a bastion (see 'Shell / access' below)"},
		{"p", "Start the auth proxy"},
		{"S", "Enter the context shell"},
		{"x", "Switch context (profile · project · region)"},
		{"J", "Cloud Run Jobs list (or : palette then jobs)"},
		{"/", "Live filter by name. Narrows as you type, Enter to confirm · Esc to cancel."},
	}},
	{title: "Service detail", intro: "Overview · scaling · container · env vars · traffic split on one screen.", entries: []helpEntry{
		{"v", "Go to the revisions list"},
		{"l", "Open the log viewer"},
		{"m", "Monitoring dashboard"},
		{"n", "Network topology / connectivity"},
		{"y", "View YAML"},
		{"b / p / S", "bastion enter / proxy / context shell"},
		{"t", "Move 100% traffic to the latest revision (runs after confirm)"},
		{"s", "Change scale (min,max) — the confirm dialog shows the gcloud command; runs only on y"},
		{"e", "Add/update env vars (KEY=VALUE) — deploys a new revision"},
		{"i", "Swap the image = redeploy (full image path) — new revision"},
		{"o", "Open URL in browser"},
	}},
	{title: "Revisions", intro: "Traffic split by revision and ready state.", entries: []helpEntry{
		{"R", "Roll back to the selected revision — move 100% traffic (runs after confirm)"},
		{"Esc", "Back to detail"},
	}},
	{title: "Log viewer", intro: "Polls Cloud Logging every 3s to tail. Colored by severity.", entries: []helpEntry{
		{"f", "Toggle live tail on/off. Off freezes scrolling."},
		{"s", "Severity filter cycle: ALL → INFO+ → WARN+ → ERROR+ (that level and above)"},
		{"/", "Text search. Keeps and highlights only matches as you type."},
		{"w", "Toggle line wrap"},
		{"T", "Toggle timestamps (local time)"},
		{"c", "Clear the current buffer (clears the screen; tail continues)"},
		{"r", "Reload the last hour from the start"},
		{"Esc", "Previous screen (stop tail)"},
	}},
	{title: "Shell / access  ⚠ Cloud Run has no exec into a live instance", intro: "You can't attach to a running instance the way ECS exec / kubectl exec do. Internal-ingress services are unreachable from outside the VPC, so you go in through a bastion.", entries: []helpEntry{
		{"b  enter bastion", "Pick a GCE instance in the service's VPC and SSH in over an IAP tunnel. From there curl the internal URL or reach private resources like a DB. The standard way into an internal-ingress service."},
		{"p  proxy", "gcloud run services proxy. An authenticated local proxy you call on localhost. Usually fails for internal-ingress services (outside the VPC) — meant for public ones."},
		{"S  context shell", "Drops you into your local $SHELL with $GCRUN_SERVICE/REGION/PROJECT/URL set and a gcloud cheat sheet — not a connection to the instance, just a comfortable place to type gcloud. exit to return."},
	}},
	{title: "VPC access (bastion list)", intro: "Enter with b. Shows the instances in the service's VPC. On entry it auto-detects the service's internal LB host/IP and prints a ready-to-run curl command in the SSH banner.", entries: []helpEntry{
		{"1-9", "IAP SSH straight into that instance by number"},
		{"Enter", "IAP SSH into the instance under the cursor (works without an external IP). exit/Ctrl+D to return"},
		{"i", "Image shell — run the service image with docker run on that bastion and get a shell (same container env, in-VPC). Needs docker + AR pull permission"},
		{"r", "Refresh the instance list"},
		{"Esc", "Previous screen"},
	}},
	{title: "Switch context (x)", intro: "Switch gcloud profile, project and region inside the TUI. Applying reloads the service list in that context immediately.", entries: []helpEntry{
		{"x", "Open the context-switch screen"},
		{"Tab / 1 2 3", "Switch profile ↔ project ↔ region mode"},
		{"Enter", "Apply selection (activate profile / set project / filter region)"},
		{"/", "Filter by name/ID in project mode"},
		{"Esc", "Close"},
	}},
	{title: "Monitoring (m)", intro: "Cloud Monitoring metrics as sparklines: request rate, error rate, latency (p50/p95/p99), instance count, CPU/memory.", entries: []helpEntry{
		{"m", "Open the monitoring dashboard for the selected service"},
		{"W", "Window cycle: 30m → 1h → 3h → 6h"},
		{"a", "Auto-refresh (30s) on/off"},
		{"r", "Re-query right now"},
		{"Esc", "Previous screen"},
	}},
	{title: "Network / connectivity (n)", intro: "VPC topology from the service's view (you→bastion→internal LB→service→DB/Redis/Kafka/ELK) with a connectivity test.", entries: []helpEntry{
		{"n", "Open the network topology + connectivity screen"},
		{"a", "Animated topology — request dots flowing (red=5xx). Right inside gcrun"},
		{"↑↓ / 1-9", "Reach backends (DB/Redis/Kafka/ELK) through a bastion — a shell preloaded with suggested client commands"},
		{"(auto)", "DNS/TCP/HTTP checks to run.app from your laptop — being blocked is normal for internal-ingress services"},
		{"t", "Actually reach the internal LB and backends through a bastion (one IAP SSH, batched)"},
		{"r", "Refresh topology"},
		{"Esc", "Previous screen"},
	}},
	{title: "Cloud Run Jobs (J)", intro: "Jobs, separate from services. Enter for run history, e to run now (after confirm).", entries: []helpEntry{
		{"J", "Open the Jobs list (from the service list)"},
		{"Enter", "Show run history (executions) of the selected job"},
		{"e", "Run the job now (gcloud run jobs execute after a confirm dialog)"},
		{"r / Esc", "Refresh / back"},
	}},
	{title: "Command palette ( : )", intro: "Open ':' anywhere to jump to a service or run a command. Typing filters services/commands live.", entries: []helpEntry{
		{":", "Open the palette"},
		{"Type a service name", "Jump to that service's detail"},
		{"logs/monitor/network/bastion/yaml/context", "this action on the current service"},
		{"Copy: URL / curl / image / env", "Copy to clipboard (pbcopy)"},
		{"↑↓ · Enter · Esc", "move · run · close"},
	}},
	{title: "Save settings", intro: "Saves the last project, region, impersonation and monitoring window to ~/.config (or ~/Library/Application Support)/gcrun/state.json and restores them next run. A -p flag takes precedence.", entries: nil},
	{title: "Confirm dialog", entries: []helpEntry{
		{"y / Enter", "Run"},
		{"n / Esc", "Cancel"},
	}},
}

// buildHelpContent renders the scrollable body of the help overlay.
func buildHelpContent(width int) string {
	var b strings.Builder
	keyW := 14
	for i, g := range helpGroups {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(helpSectionStyle.Render(g.title) + "\n")
		if g.intro != "" {
			b.WriteString(helpDescStyle.Render(wrapText(g.intro, width)) + "\n")
		}
		for _, e := range g.entries {
			k := helpKeyStyle.Render(padRight(e.key, keyW))
			indent := keyW + 2
			desc := e.desc
			// wrap long descriptions, indenting continuation under the description column
			if lipgloss.Width(k+desc) > width {
				desc = wrapIndent(desc, width-indent, indent)
			}
			b.WriteString("  " + k + helpDescStyle.Render(desc) + "\n")
		}
	}
	return b.String()
}

func (m *Model) openHelp() {
	m.showHelp = true
	m.helpVP.SetContent(buildHelpContent(m.helpVP.Width))
	m.helpVP.GotoTop()
}

func (m Model) helpView() string {
	title := helpTitleStyle.Render("gcrun — Cloud Run TUI  ·  Help")
	sub := helpDescStyle.Render("Uses your gcloud auth as-is · every change is confirmed before it runs")
	foot := helpDescStyle.Render("↑↓ scroll  ·  ? / Esc / q to close")
	body := title + "\n" + sub + "\n\n" + m.helpVP.View() + "\n\n" + foot
	box := helpBoxStyle.Render(body)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

func padRight(s string, w int) string {
	if lipgloss.Width(s) >= w {
		return s + "  "
	}
	return s + strings.Repeat(" ", w-lipgloss.Width(s))
}

// wrapIndent wraps text to width and indents continuation lines by `indent` spaces.
func wrapIndent(s string, width, indent int) string {
	if width < 10 {
		width = 10
	}
	words := strings.Fields(s)
	var lines []string
	cur := ""
	for _, w := range words {
		if cur == "" {
			cur = w
		} else if lipgloss.Width(cur+" "+w) > width {
			lines = append(lines, cur)
			cur = w
		} else {
			cur += " " + w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	pad := strings.Repeat(" ", indent)
	for i := 1; i < len(lines); i++ {
		lines[i] = pad + lines[i]
	}
	return strings.Join(lines, "\n")
}

func (m Model) dialogOverlay(bg string) string {
	if m.dlg == nil {
		return bg
	}
	maxw := clampInt(m.width-12, 30, 90)
	var wrapped []string
	for _, ln := range strings.Split(m.dlg.prompt, "\n") {
		wrapped = append(wrapped, wrapText(ln, maxw))
	}
	content := warnStyle.Render("⚠  Confirm") + "\n\n" +
		strings.Join(wrapped, "\n") + "\n\n" +
		helpKeyStyle.Render("y/Enter") + helpDescStyle.Render(" run    ") +
		helpKeyStyle.Render("n/Esc") + helpDescStyle.Render(" cancel")
	box := dialogBoxStyle.MaxWidth(maxw + 8).Render(content)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}
