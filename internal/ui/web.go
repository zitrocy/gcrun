package ui

import (
	"fmt"
	"net/url"
	"os/exec"
	"runtime"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yourname/gcrun/internal/gcloud"
	"github.com/yourname/gcrun/internal/server"
)

// openWebTopo starts gcrun's in-process web server (once, on a free localhost
// port) and opens the live animated topology page for the service in a browser.
func (m Model) openWebTopo(svc gcloud.Service) tea.Cmd {
	proj := m.project
	name := svc.Metadata.Name
	return func() tea.Msg {
		addr, err := server.EnsureRunning(proj)
		if err != nil {
			return actionMsg{err: fmt.Errorf("웹 서버 시작 실패: %w", err)}
		}
		u := fmt.Sprintf("http://%s/topo?name=%s&project=%s",
			addr, url.QueryEscape(name), url.QueryEscape(proj))
		var c *exec.Cmd
		switch runtime.GOOS {
		case "darwin":
			c = exec.Command("open", u)
		case "windows":
			c = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
		default:
			c = exec.Command("xdg-open", u)
		}
		if err := c.Start(); err != nil {
			return actionMsg{err: err}
		}
		return actionMsg{text: "웹 토폴로지 열림 → " + u}
	}
}
