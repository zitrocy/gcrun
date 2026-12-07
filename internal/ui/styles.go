package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Palette — Tokyo Night inspired truecolor. lipgloss degrades gracefully on
// terminals without 24-bit color.
var (
	colBase    = lipgloss.Color("#1a1b26") // deep background / ink-on-light text
	colSurface = lipgloss.Color("#24283b") //nolint:unused // header/footer bar surface, kept with the palette
	colFg      = lipgloss.Color("#c0caf5") // primary text
	colDim     = lipgloss.Color("#7982a9") // secondary text
	colDimmer  = lipgloss.Color("#3b4261") // faint / track

	colAccent  = lipgloss.Color("#7aa2f7") // blue
	colAccent2 = lipgloss.Color("#bb9af7") // purple
	colCyan    = lipgloss.Color("#7dcfff")
	colGreen   = lipgloss.Color("#9ece6a")
	colYellow  = lipgloss.Color("#e0af68")
	colRed     = lipgloss.Color("#f7768e")
	colOrange  = lipgloss.Color("#ff9e64")
)

var (
	// title badge: ☁ gcrun  — ink on blue
	titleStyle = lipgloss.NewStyle().
			Foreground(colBase).
			Background(colAccent).
			Bold(true).
			Padding(0, 1)

	crumbStyle    = lipgloss.NewStyle().Foreground(colFg).Bold(true)
	subtitleStyle = lipgloss.NewStyle().Foreground(colDim)

	footerStyle    = lipgloss.NewStyle().Foreground(colDim)
	footerKeyStyle = lipgloss.NewStyle().Foreground(colCyan).Bold(true)

	errStyle  = lipgloss.NewStyle().Foreground(colRed).Bold(true)
	okStyle   = lipgloss.NewStyle().Foreground(colGreen).Bold(true)
	warnStyle = lipgloss.NewStyle().Foreground(colYellow).Bold(true)

	// detail view
	sectionStyle = lipgloss.NewStyle().Foreground(colAccent2).Bold(true).MarginTop(1)
	labelStyle   = lipgloss.NewStyle().Foreground(colDim).Width(16)
	valueStyle   = lipgloss.NewStyle().Foreground(colFg)

	// help overlay
	helpTitleStyle   = lipgloss.NewStyle().Foreground(colCyan).Bold(true)
	helpSectionStyle = lipgloss.NewStyle().Foreground(colAccent2).Bold(true)
	helpKeyStyle     = lipgloss.NewStyle().Foreground(colCyan).Bold(true)
	helpDescStyle    = lipgloss.NewStyle().Foreground(colDim)
	helpBoxStyle     = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colAccent).
				Padding(1, 2)

	// dialog
	dialogBoxStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colYellow).
			Padding(1, 3)

	spinnerStyle = lipgloss.NewStyle().Foreground(colCyan)
)

// severityStyle colors a log message by its severity.
//
//nolint:unused // full-line coloring; log rows currently use sevPill instead
func severityStyle(sev string) lipgloss.Style {
	switch sev {
	case "ERROR", "CRITICAL", "ALERT", "EMERGENCY":
		return lipgloss.NewStyle().Foreground(colRed)
	case "WARNING":
		return lipgloss.NewStyle().Foreground(colYellow)
	case "INFO", "NOTICE":
		return lipgloss.NewStyle().Foreground(colFg)
	case "DEBUG":
		return lipgloss.NewStyle().Foreground(colDim)
	default:
		return lipgloss.NewStyle().Foreground(colDim)
	}
}

// sevPill renders a fixed-width colored badge for a severity, k9s-style.
func sevPill(sev string) string {
	var fg, bg lipgloss.Color
	switch sev {
	case "ERROR", "CRITICAL", "ALERT", "EMERGENCY":
		fg, bg = colBase, colRed
	case "WARNING":
		fg, bg = colBase, colYellow
	case "INFO", "NOTICE":
		fg, bg = colBase, colGreen
	case "DEBUG":
		fg, bg = colFg, colDimmer
	default:
		fg, bg = colFg, colDimmer
	}
	return lipgloss.NewStyle().Foreground(fg).Background(bg).Bold(true).
		Render(" " + abbrevSev(sev) + " ")
}

func abbrevSev(sev string) string {
	switch sev {
	case "ERROR":
		return "ERR"
	case "CRITICAL", "ALERT", "EMERGENCY":
		return "CRT"
	case "WARNING":
		return "WRN"
	case "INFO":
		return "INF"
	case "NOTICE":
		return "NTC"
	case "DEBUG":
		return "DBG"
	default:
		return "···"
	}
}

// gradientBar renders a progress bar that fades blue→cyan as it fills.
func gradientBar(pct, width int) string {
	if width < 1 {
		width = 1
	}
	filled := pct * width / 100
	if filled > width {
		filled = width
	}
	var b strings.Builder
	for i := 0; i < filled; i++ {
		// blend toward cyan near the end of the filled region
		c := colAccent
		if width > 1 && i >= filled-(filled/3)-1 {
			c = colCyan
		}
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render("█"))
	}
	b.WriteString(lipgloss.NewStyle().Foreground(colDimmer).Render(strings.Repeat("░", width-filled)))
	return b.String()
}

// statusDot returns a colored ● for ready/not-ready.
func statusDot(ready bool) string {
	if ready {
		return lipgloss.NewStyle().Foreground(colGreen).Render("●")
	}
	return lipgloss.NewStyle().Foreground(colRed).Render("●")
}
