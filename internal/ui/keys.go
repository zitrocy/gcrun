package ui

import "github.com/charmbracelet/bubbles/key"

// keyMap holds every binding in the app. Bindings are grouped so the help
// overlay can present them by context — addressing gcon's thin help.
type keyMap struct {
	// global
	Quit    key.Binding
	Help    key.Binding
	Back    key.Binding
	Refresh key.Binding

	// navigation
	Up       key.Binding
	Down     key.Binding
	Enter    key.Binding
	Top      key.Binding
	Bottom   key.Binding
	PageUp   key.Binding
	PageDown key.Binding

	// list
	Filter key.Binding
	Logs   key.Binding
	YAML   key.Binding
	Open   key.Binding

	// detail
	Revisions key.Binding
	Rollback  key.Binding
	ToLatest  key.Binding

	// shell / connect
	Proxy    key.Binding
	Shell    key.Binding
	Bastion  key.Binding
	ImgShell key.Binding

	// monitoring
	Monitor key.Binding
	Window  key.Binding

	// context switching
	Context key.Binding

	// jobs
	Jobs    key.Binding
	Execute key.Binding

	// network
	Network key.Binding
	Probe   key.Binding
	Animate key.Binding

	// logs view
	Search     key.Binding
	NextMatch  key.Binding
	PrevMatch  key.Binding
	Follow     key.Binding
	Wrap       key.Binding
	Timestamps key.Binding
	SevFilter  key.Binding
	Clear      key.Binding
}

func newKeyMap() keyMap {
	return keyMap{
		Quit:    key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "Quit")),
		Help:    key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "Help")),
		Back:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "Back")),
		Refresh: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "Refresh")),

		Up:       key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "Up")),
		Down:     key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "Down")),
		Enter:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "Select/detail")),
		Top:      key.NewBinding(key.WithKeys("g", "home"), key.WithHelp("g", "Top")),
		Bottom:   key.NewBinding(key.WithKeys("G", "end"), key.WithHelp("G", "Bottom")),
		PageUp:   key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("PgUp", "Page up")),
		PageDown: key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("PgDn", "Page down")),

		Filter: key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "Filter")),
		Logs:   key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "Logs")),
		YAML:   key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "View YAML")),
		Open:   key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "Open browser")),

		Revisions: key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "Revisions list")),
		Rollback:  key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "Roll back to this revision")),
		ToLatest:  key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "Traffic→latest")),

		Proxy:    key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "Auth proxy (localhost)")),
		Shell:    key.NewBinding(key.WithKeys("S"), key.WithHelp("S", "Enter the context shell")),
		Bastion:  key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "Enter the VPC via a bastion")),
		ImgShell: key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "Image shell on the bastion (docker run)")),

		Monitor: key.NewBinding(key.WithKeys("m"), key.WithHelp("m", "Monitoring (metrics)")),
		Window:  key.NewBinding(key.WithKeys("W"), key.WithHelp("W", "Window cycle")),

		Context: key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "Switch context (profile · project · region)")),

		Jobs:    key.NewBinding(key.WithKeys("J"), key.WithHelp("J", "Cloud Run Jobs")),
		Execute: key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "Run the job now")),

		Network: key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "Network topology / connectivity")),
		Probe:   key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "bastion connectivity test")),
		Animate: key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "Animated terminal topology")),

		Search:     key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "Search")),
		NextMatch:  key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "Next match")),
		PrevMatch:  key.NewBinding(key.WithKeys("N"), key.WithHelp("N", "Previous match")),
		Follow:     key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "live tail on/off")),
		Wrap:       key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "Toggle wrap")),
		Timestamps: key.NewBinding(key.WithKeys("T"), key.WithHelp("T", "Toggle timestamps")),
		SevFilter:  key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "Severity filter cycle")),
		Clear:      key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "Clear the screen")),
	}
}
