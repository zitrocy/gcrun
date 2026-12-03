package ui

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ctxTimeout returns a 60s background context for one-off mutating commands.
func ctxTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 60*time.Second)
}

// copyToClipboard copies text using the OS clipboard tool.
func copyToClipboard(text, what string) tea.Cmd {
	return func() tea.Msg {
		var c *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			c = exec.Command("pbcopy")
		case "windows":
			c = exec.Command("clip")
		default:
			if _, err := exec.LookPath("wl-copy"); err == nil {
				c = exec.Command("wl-copy")
			} else {
				c = exec.Command("xclip", "-selection", "clipboard")
			}
		}
		c.Stdin = strings.NewReader(text)
		if err := c.Run(); err != nil {
			return actionMsg{err: fmt.Errorf("Clipboard copy failed: %w", err)}
		}
		return actionMsg{text: what + " copied"}
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// lastLogStart bounds the initial log query to the recent past so the first
// fetch is fast and relevant.
func lastLogStart() time.Time {
	return time.Now().Add(-1 * time.Hour)
}

// openBrowser opens a URL using the OS default handler.
func openBrowser(url string) tea.Cmd {
	if url == "" {
		return nil
	}
	return func() tea.Msg {
		var cmd *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			cmd = exec.Command("open", url)
		case "windows":
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		default:
			cmd = exec.Command("xdg-open", url)
		}
		if err := cmd.Start(); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{text: "Opened in the browser: " + url}
	}
}

// truncate clips a (possibly styled) string to a display width, adding an ellipsis.
// Note: operates on runes; ANSI styling within a line stays intact for the
// common case where styling wraps the whole line.
func truncate(s string, width int) string {
	if width <= 1 || lipgloss.Width(s) <= width {
		return s
	}
	r := []rune(s)
	if len(r) > width-1 {
		r = r[:width-1]
	}
	return string(r) + "…"
}

// wrapText hard-wraps plain text at the given width, preserving leading spaces
// for continuation lines so wrapped log lines stay readable.
func wrapText(s string, width int) string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return s
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		for lipgloss.Width(line) > width {
			r := []rune(line)
			cut := width
			if cut > len(r) {
				cut = len(r)
			}
			out = append(out, string(r[:cut]))
			line = "  " + string(r[cut:])
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
