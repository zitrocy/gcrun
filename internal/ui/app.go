package ui

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

func lipWidth(s string) int { return lipgloss.Width(s) }

type viewState int

const (
	viewServices viewState = iota
	viewDetail
	viewRevisions
	viewLogs
	viewYAML
	viewBastion
	viewMonitoring
	viewContext
	viewNetwork
	viewJobs
	viewJobExecs
	viewTopoAnim
)

func (v viewState) title() string {
	switch v {
	case viewServices:
		return "Services"
	case viewDetail:
		return "Service Detail"
	case viewRevisions:
		return "Revisions"
	case viewLogs:
		return "Logs"
	case viewYAML:
		return "YAML"
	case viewBastion:
		return "VPC access"
	case viewMonitoring:
		return "Monitoring"
	case viewContext:
		return "Switch context"
	case viewNetwork:
		return "Network"
	case viewJobs:
		return "Jobs"
	case viewJobExecs:
		return "Job run history"
	case viewTopoAnim:
		return "Topology (live)"
	}
	return ""
}

// sevLevels are cycled by the 's' key in the logs view. "" == all.
var sevLevels = []string{"", "INFO", "WARNING", "ERROR"}

type dialog struct {
	prompt string
	onYes  tea.Cmd
}

// Model is the single root model; sub-views are switched via `state`.
type Model struct {
	cli     gcloud.Client
	keys    keyMap
	project string
	width   int
	height  int

	state    viewState
	returnTo viewState // where logs/yaml return to on Esc
	err      error
	status   string
	loading  bool
	spinner  spinner.Model

	// services list
	services    []gcloud.Service
	table       table.Model
	filtering   bool
	filterInput textinput.Model
	filter      string

	// dashboard (left list | right: [container|instance|advisor] / monitoring / logs)
	dashFocus       int // 0 list, 1 monitor, 2 logs
	dmonVP          viewport.Model
	dlogVP          viewport.Model
	dashMetrics     gcloud.RunMetrics
	dashMetricsName string
	dashPendingName string
	dashGen         int
	dashLoading     bool
	dashLogs        []gcloud.LogEntry
	dashLogsName    string
	leftW           int // left pane width (mouse hit-testing)
	dashTopH        int // height of the container/instance/advisor row
	dashMonH        int // monitoring section height
	dashLogH        int // logs section height
	dashMonTop      int // screen row where monitoring starts
	dashLogTop      int // screen row where logs start

	// detail
	selected gcloud.Service
	detailVP viewport.Model

	// revisions
	revisions []gcloud.Revision
	revTable  table.Model

	// logs
	logSvc      gcloud.Service
	logVP       viewport.Model
	logEntries  []gcloud.LogEntry
	follow      bool
	wrap        bool
	showTS      bool
	sevFilter   int
	lastLogTime time.Time
	searching   bool
	searchInput textinput.Model
	search      string

	// yaml
	yamlVP      viewport.Model
	yamlContent string

	// bastion / VPC access
	instances    []gcloud.Instance
	bastionTable table.Model
	route        gcloud.InternalRoute

	// monitoring
	monVP     viewport.Model
	metrics   gcloud.RunMetrics
	monLoaded bool
	monAuto   bool
	monWindow int // minutes

	// context switching (profile / project / region)
	account      string
	configName   string
	regionFilter string
	configs      []gcloud.Configuration
	projects     []gcloud.Project
	serviceAccts []string
	ctxMode      int // 0=profile 1=project 2=region 3=impersonate
	ctxTable     table.Model
	ctxFiltering bool
	ctxFilter    string
	ctxInput     textinput.Model

	// network / connectivity
	netVP       viewport.Model
	topo        gcloud.Topology
	topoLoaded  bool
	connResults []gcloud.ConnResult
	connRunning bool
	netSel      int // selected backend endpoint index

	// Cloud Run Jobs
	jobs        []gcloud.Job
	jobTable    table.Model
	selectedJob gcloud.Job
	executions  []gcloud.Execution
	execTable   table.Model

	// in-TUI animated topology
	topoAnimT   float64 // animation phase (advances per tick)
	topoAnimErr float64 // 5xx error fraction for flow coloring

	showHelp bool
	helpVP   viewport.Model
	dlg      *dialog

	// command palette (:)
	paletteOpen  bool
	paletteInput textinput.Model
	paletteIdx   int

	// write actions (scale/env/image) on the detail view
	writeMode  bool
	writeKind  string // "scale" | "env" | "image"
	writeInput textinput.Model
}

// New builds the initial model.
func New(cli gcloud.Client, project string) Model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = spinnerStyle

	fi := textinput.New()
	fi.Placeholder = "Filter by name…"
	fi.Prompt = "/ "

	si := textinput.New()
	si.Placeholder = "Search logs…"
	si.Prompt = "/ "

	ci := textinput.New()
	ci.Placeholder = "Project filter…"
	ci.Prompt = "/ "

	pi := textinput.New()
	pi.Placeholder = "Service name or command…"
	pi.Prompt = ": "

	wi := textinput.New()
	wi.Prompt = "› "

	return Model{
		cli:          cli,
		project:      project,
		keys:         newKeyMap(),
		state:        viewServices,
		spinner:      sp,
		loading:      true,
		filterInput:  fi,
		searchInput:  si,
		ctxInput:     ci,
		paletteInput: pi,
		writeInput:   wi,
		follow:       true,
		wrap:         true,
		showTS:       true,
		monAuto:      true,
		monWindow:    60,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.loadServices(), m.loadContextSummary())
}

// ---------------------------------------------------------------------------
// Messages & commands
// ---------------------------------------------------------------------------

type servicesMsg struct {
	svcs []gcloud.Service
	err  error
}
type revisionsMsg struct {
	revs []gcloud.Revision
	err  error
}
type yamlMsg struct {
	content string
	err     error
}
type logsMsg struct {
	entries     []gcloud.LogEntry
	incremental bool
	err         error
}
type instancesMsg struct {
	insts   []gcloud.Instance
	network string
	err     error
}
type routeMsg struct {
	route gcloud.InternalRoute
}
type metricsMsg struct {
	m   gcloud.RunMetrics
	err error
}
type monTickMsg time.Time
type dashDebounceMsg struct{ gen int }
type dashMetricsMsg struct {
	name string
	gen  int
	m    gcloud.RunMetrics
}
type dashLogsMsg struct {
	name    string
	gen     int
	entries []gcloud.LogEntry
}
type contextSummaryMsg struct {
	account, project, config string
}
type configsMsg struct {
	cfgs []gcloud.Configuration
	err  error
}
type projectsMsg struct {
	projs []gcloud.Project
	err   error
}
type serviceAcctsMsg struct {
	sas []string
	err error
}
type contextAppliedMsg struct {
	project string
	desc    string
	err     error
}
type topologyMsg struct {
	topo gcloud.Topology
	err  error
}
type connMsg struct {
	results []gcloud.ConnResult
	source  string
	err     error
}
type jobsMsg struct {
	jobs []gcloud.Job
	err  error
}
type topoTickMsg time.Time
type topoErrMsg struct{ frac float64 }
type executionsMsg struct {
	execs []gcloud.Execution
	err   error
}
type actionMsg struct {
	text string
	err  error
}
type logTickMsg time.Time
type clearStatusMsg struct{}

func (m Model) loadServices() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		svcs, err := m.cli.ListServices(ctx)
		return servicesMsg{svcs, err}
	}
}

func (m Model) loadRevisions(svc gcloud.Service) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		revs, err := m.cli.ListRevisions(ctx, svc)
		return revisionsMsg{revs, err}
	}
}

func (m Model) loadInstances(network string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		insts, err := m.cli.ListInstances(ctx, network)
		return instancesMsg{insts, network, err}
	}
}

func (m Model) loadJobs() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		jobs, err := m.cli.ListJobs(ctx)
		return jobsMsg{jobs, err}
	}
}

func (m Model) loadExecutions(job gcloud.Job) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		execs, err := m.cli.ListExecutions(ctx, job.Metadata.Name, job.Region())
		return executionsMsg{execs, err}
	}
}

func (m Model) loadContextSummary() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		a, p, c := m.cli.ActiveContext(ctx)
		return contextSummaryMsg{a, p, c}
	}
}

func (m Model) loadConfigs() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cfgs, err := m.cli.ListConfigurations(ctx)
		return configsMsg{cfgs, err}
	}
}

func (m Model) loadProjects() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		ps, err := m.cli.ListProjects(ctx)
		return projectsMsg{ps, err}
	}
}

func (m Model) loadServiceAccounts() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		sas, err := m.cli.ListServiceAccounts(ctx)
		return serviceAcctsMsg{sas, err}
	}
}

// activateConfig switches gcloud configuration, then resolves its project.
func (m Model) activateConfig(cfg gcloud.Configuration) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := m.cli.ActivateConfiguration(ctx, cfg.Name); err != nil {
			return contextAppliedMsg{err: err}
		}
		proj := cfg.Project
		if proj == "" {
			proj = gcloud.ActiveProject(ctx)
		}
		return contextAppliedMsg{project: proj, desc: "Profile → " + cfg.Name + " (" + proj + ")"}
	}
}

// setProject changes the active configuration's project.
func (m Model) setProject(p gcloud.Project) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := m.cli.SetProject(ctx, p.ID); err != nil {
			return contextAppliedMsg{err: err}
		}
		return contextAppliedMsg{project: p.ID, desc: "Project → " + p.ID}
	}
}

func (m Model) loadTopology(svc gcloud.Service) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		t, err := m.cli.BuildTopology(ctx, svc)
		return topologyMsg{t, err}
	}
}

func (m Model) runLaptopProbes(svc gcloud.Service) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return connMsg{results: m.cli.LaptopProbes(ctx, svc), source: "laptop"}
	}
}

func (m Model) runBastionProbes(bastion gcloud.Instance, topo gcloud.Topology) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		r, err := m.cli.BastionProbes(ctx, bastion, topo)
		return connMsg{results: r, source: "bastion", err: err}
	}
}

func (m Model) loadRoute(svc gcloud.Service) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := m.cli.FindInternalRoute(ctx, svc)
		if err != nil {
			return routeMsg{}
		}
		return routeMsg{r}
	}
}

func (m Model) loadMetrics(svc gcloud.Service) tea.Cmd {
	window := m.monWindow
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		align := 60
		if window > 120 {
			align = 300
		}
		rm, err := m.cli.FetchRunMetrics(ctx, svc, window, align)
		return metricsMsg{rm, err}
	}
}

func monTick() tea.Cmd {
	return tea.Tick(30*time.Second, func(t time.Time) tea.Msg { return monTickMsg(t) })
}

// dashDebounce delays a metric fetch so rapid cursor movement doesn't spam the API.
func dashDebounce(gen int) tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(time.Time) tea.Msg { return dashDebounceMsg{gen} })
}

func (m Model) loadDashMetrics(svc gcloud.Service, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rm, err := m.cli.FetchRunMetrics(ctx, svc, 60, 60)
		if err != nil {
			return dashMetricsMsg{name: svc.Metadata.Name, gen: gen, m: gcloud.RunMetrics{}}
		}
		return dashMetricsMsg{name: svc.Metadata.Name, gen: gen, m: rm}
	}
}

func (m Model) loadDashLogs(svc gcloud.Service, gen int) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		entries, err := m.cli.ReadLogs(ctx, svc, time.Now().Add(-2*time.Hour), 100)
		if err != nil {
			return dashLogsMsg{name: svc.Metadata.Name, gen: gen}
		}
		return dashLogsMsg{name: svc.Metadata.Name, gen: gen, entries: entries}
	}
}

// scheduleDashMetrics fires a debounced metric load when the highlighted service
// changes. Returns nil if metrics are already loaded/pending for it.
func (m *Model) scheduleDashMetrics() tea.Cmd {
	s, ok := m.currentService()
	if !ok {
		return nil
	}
	if s.Metadata.Name == m.dashMetricsName || s.Metadata.Name == m.dashPendingName {
		return nil
	}
	m.dashPendingName = s.Metadata.Name
	m.dashGen++
	return dashDebounce(m.dashGen)
}

func (m Model) loadYAML(svc gcloud.Service) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		y, err := m.cli.DescribeYAML(ctx, svc.Metadata.Name, svc.Region())
		return yamlMsg{y, err}
	}
}

func (m Model) loadLogs(svc gcloud.Service, since time.Time, incremental bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		limit := 300
		if incremental {
			limit = 200
		}
		entries, err := m.cli.ReadLogs(ctx, svc, since, limit)
		return logsMsg{entries, incremental, err}
	}
}

func logTick() tea.Cmd {
	return tea.Tick(3*time.Second, func(t time.Time) tea.Msg { return logTickMsg(t) })
}

func clearStatusLater() tea.Cmd {
	return tea.Tick(4*time.Second, func(time.Time) tea.Msg { return clearStatusMsg{} })
}

// ---------------------------------------------------------------------------
// Update
// ---------------------------------------------------------------------------

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
		return m, nil

	case spinner.TickMsg:
		if m.loading {
			var c tea.Cmd
			m.spinner, c = m.spinner.Update(msg)
			return m, c
		}
		return m, nil

	case servicesMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.services = msg.svcs
		m.rebuildServiceTable()
		m.renderDashboard()
		return m, m.scheduleDashMetrics()

	case revisionsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.revisions = msg.revs
		m.rebuildRevisionTable()
		return m, nil

	case yamlMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.yamlContent = msg.content
		m.yamlVP.SetContent(msg.content)
		m.yamlVP.GotoTop()
		return m, nil

	case instancesMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.instances = msg.insts
		m.rebuildInstanceTable()
		return m, nil

	case routeMsg:
		m.route = msg.route
		return m, nil

	case topologyMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.topo = msg.topo
		m.topoLoaded = true
		if m.state == viewNetwork {
			m.renderNetwork()
		}
		return m, nil

	case topoTickMsg:
		if m.state == viewTopoAnim {
			m.topoAnimT += 1
			return m, topoTick()
		}
		return m, nil

	case topoErrMsg:
		m.topoAnimErr = msg.frac
		return m, nil

	case connMsg:
		if msg.source == "bastion" {
			m.connRunning = false
		}
		if msg.err != nil {
			m.err = msg.err
			m.renderNetwork()
			return m, nil
		}
		// replace results for that source, keep the other
		var kept []gcloud.ConnResult
		for _, r := range m.connResults {
			if r.Source != msg.source {
				kept = append(kept, r)
			}
		}
		m.connResults = append(kept, msg.results...)
		m.renderNetwork()
		return m, nil

	case contextSummaryMsg:
		m.account = msg.account
		m.configName = msg.config
		if msg.project != "" {
			m.project = msg.project
		}
		return m, nil

	case configsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.configs = msg.cfgs
		if m.ctxMode == 0 {
			m.rebuildContextTable()
		}
		return m, nil

	case projectsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.projects = msg.projs
		if m.ctxMode == 1 {
			m.rebuildContextTable()
		}
		return m, nil

	case serviceAcctsMsg:
		m.loading = false
		if msg.err == nil {
			m.serviceAccts = msg.sas
		}
		if m.ctxMode == 3 {
			m.rebuildContextTable()
		}
		return m, nil

	case contextAppliedMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, clearStatusLater()
		}
		// New context: rescope the client, reset to a clean services list.
		m.cli.Project = msg.project
		m.project = msg.project
		m.regionFilter = ""
		m.filter = ""
		m.status = msg.desc
		m.state = viewServices
		m.services = nil
		m.loading = true
		m.savePrefs()
		return m, tea.Batch(m.spinner.Tick, m.loadServices(), m.loadContextSummary(), clearStatusLater())

	case metricsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.metrics = msg.m
		m.monLoaded = true
		m.renderMonitoring()
		return m, nil

	case monTickMsg:
		if m.state == viewMonitoring && m.monAuto {
			return m, tea.Batch(m.loadMetrics(m.selected), monTick())
		}
		if m.state == viewMonitoring {
			return m, monTick()
		}
		return m, nil

	case dashDebounceMsg:
		if msg.gen != m.dashGen {
			return m, nil
		}
		s, ok := m.currentService()
		if !ok || s.Metadata.Name != m.dashPendingName {
			return m, nil
		}
		m.dashLoading = true
		m.renderDashboard()
		return m, tea.Batch(m.loadDashMetrics(s, m.dashGen), m.loadDashLogs(s, m.dashGen))

	case dashMetricsMsg:
		if msg.gen != m.dashGen {
			return m, nil // stale (cursor moved on)
		}
		m.dashMetrics = msg.m
		m.dashMetricsName = msg.name
		m.dashPendingName = ""
		m.dashLoading = false
		m.renderDashboard()
		return m, nil

	case dashLogsMsg:
		if msg.gen != m.dashGen {
			return m, nil
		}
		m.dashLogs = msg.entries
		m.dashLogsName = msg.name
		m.renderDashboard()
		return m, nil

	case jobsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		m.jobs = msg.jobs
		m.rebuildJobTable()
		return m, nil

	case executionsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.executions = msg.execs
		m.rebuildExecTable()
		return m, nil

	case logsMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.err = nil
		if msg.incremental {
			m.appendLogs(msg.entries)
		} else {
			m.logEntries = msg.entries
			if n := len(msg.entries); n > 0 {
				m.lastLogTime = msg.entries[n-1].Timestamp
			}
		}
		m.renderLogs()
		if m.follow {
			m.logVP.GotoBottom()
		}
		return m, nil

	case logTickMsg:
		if m.state == viewLogs && m.follow {
			return m, tea.Batch(m.loadLogs(m.logSvc, m.lastLogTime, true), logTick())
		}
		if m.state == viewLogs {
			return m, logTick()
		}
		return m, nil

	case actionMsg:
		m.loading = false
		if msg.err != nil {
			m.err = msg.err
			return m, clearStatusLater()
		}
		m.status = msg.text
		// refresh the underlying list so traffic % reflects the change.
		return m, tea.Batch(m.loadServices(), clearStatusLater())

	case clearStatusMsg:
		m.status = ""
		return m, nil

	case tea.MouseMsg:
		if m.state == viewServices && !m.filtering && !m.showHelp && m.dlg == nil {
			return m.handleDashMouse(msg)
		}
		return m.updateActiveComponent(msg, cmds)

	case tea.KeyMsg:
		return m.handleKey(msg)
	}

	// fall-through: feed scrollable components
	return m.updateActiveComponent(msg, cmds)
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// 1. help overlay: scroll with nav keys, close on ?/Esc/q
	if m.showHelp {
		switch {
		case key.Matches(msg, m.keys.Help), key.Matches(msg, m.keys.Back), key.Matches(msg, m.keys.Quit):
			m.showHelp = false
			return m, nil
		}
		var cmd tea.Cmd
		m.helpVP, cmd = m.helpVP.Update(msg)
		return m, cmd
	}

	// 2. confirm dialog
	if m.dlg != nil {
		switch msg.String() {
		case "y", "Y", "enter":
			cmd := m.dlg.onYes
			m.dlg = nil
			m.loading = true
			return m, cmd
		case "n", "N", "esc":
			m.dlg = nil
			m.status = "Canceled"
			return m, clearStatusLater()
		}
		return m, nil
	}

	// 2.5 command palette (modal)
	if m.paletteOpen {
		return m.updatePalette(msg)
	}
	if m.writeMode {
		return m.updateWriteInput(msg)
	}

	// 3. text input modes
	if m.filtering {
		return m.updateFilterInput(msg)
	}
	if m.searching {
		return m.updateSearchInput(msg)
	}

	// 4. global keys
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Help):
		m.openHelp()
		return m, nil
	case msg.String() == ":":
		m.openPalette()
		return m, nil
	}

	// 5. per-view
	switch m.state {
	case viewServices:
		return m.updateServices(msg)
	case viewDetail:
		return m.updateDetail(msg)
	case viewRevisions:
		return m.updateRevisions(msg)
	case viewLogs:
		return m.updateLogs(msg)
	case viewYAML:
		return m.updateYAML(msg)
	case viewBastion:
		return m.updateBastion(msg)
	case viewMonitoring:
		return m.updateMonitoring(msg)
	case viewContext:
		return m.updateContext(msg)
	case viewNetwork:
		return m.updateNetwork(msg)
	case viewJobs:
		return m.updateJobs(msg)
	case viewJobExecs:
		return m.updateJobExecs(msg)
	case viewTopoAnim:
		return m.updateTopoAnim(msg)
	}
	return m, nil
}

func (m Model) updateActiveComponent(msg tea.Msg, cmds []tea.Cmd) (tea.Model, tea.Cmd) {
	var c tea.Cmd
	switch m.state {
	case viewServices:
		m.table, c = m.table.Update(msg)
	case viewRevisions:
		m.revTable, c = m.revTable.Update(msg)
	case viewDetail:
		m.detailVP, c = m.detailVP.Update(msg)
	case viewLogs:
		m.logVP, c = m.logVP.Update(msg)
	case viewYAML:
		m.yamlVP, c = m.yamlVP.Update(msg)
	case viewBastion:
		m.bastionTable, c = m.bastionTable.Update(msg)
	case viewMonitoring:
		m.monVP, c = m.monVP.Update(msg)
	case viewContext:
		m.ctxTable, c = m.ctxTable.Update(msg)
	case viewNetwork:
		m.netVP, c = m.netVP.Update(msg)
	case viewJobs:
		m.jobTable, c = m.jobTable.Update(msg)
	case viewJobExecs:
		m.execTable, c = m.execTable.Update(msg)
	}
	cmds = append(cmds, c)
	return m, tea.Batch(cmds...)
}

// resize recomputes component dimensions. Reserves 1 line for the title and
// 1 for the footer.
func (m *Model) resize() {
	bodyH := m.height - 2
	if bodyH < 3 {
		bodyH = 3
	}
	// dashboard geometry:
	//   left = list (full height)
	//   right = [container|instances|advisor] (topH) / monitoring (monH) / logs (logH)
	leftW := clampInt(m.width*44/100, 38, m.width-36)
	if m.width < 80 {
		leftW = m.width // narrow terminals: list only
	}
	rightW := m.width - leftW
	topH := 8 // container/instance/advisor: ~5 content rows
	if bodyH < 26 {
		topH = clampInt(bodyH/4, 5, 8)
	}
	rem := bodyH - topH
	monH := clampInt(rem*48/100, 12, rem-8) // monitoring: ~half, comfortably large
	logH := rem - monH                      // logs: the rest
	m.leftW = leftW
	m.dashTopH, m.dashMonH, m.dashLogH = topH, monH, logH
	m.dashMonTop = 1 + topH        // header row + top section
	m.dashLogTop = 1 + topH + monH // + monitoring section
	m.table.SetHeight(bodyH - 3)   // box border(2) + title(1)
	m.table.SetWidth(leftW - 2)
	m.table.SetColumns(serviceColumns(leftW - 2))
	if rightW > 4 {
		m.dmonVP.Width = rightW - 2
		m.dmonVP.Height = monH - 3
		m.dlogVP.Width = rightW - 2
		m.dlogVP.Height = logH - 3
	}
	if m.state == viewServices {
		m.renderDashboard()
	}
	m.revTable.SetHeight(bodyH - 1)
	m.revTable.SetWidth(m.width)
	m.bastionTable.SetHeight(bodyH - 2)
	m.bastionTable.SetWidth(m.width)
	m.ctxTable.SetHeight(bodyH - 3)
	m.ctxTable.SetWidth(m.width)
	m.jobTable.SetHeight(bodyH - 1)
	m.jobTable.SetWidth(m.width)
	m.execTable.SetHeight(bodyH - 2)
	m.execTable.SetWidth(m.width)
	m.detailVP.Width = m.width
	m.detailVP.Height = bodyH
	m.logVP.Width = m.width
	m.logVP.Height = bodyH
	m.yamlVP.Width = m.width
	m.yamlVP.Height = bodyH
	m.monVP.Width = m.width
	m.monVP.Height = bodyH
	m.netVP.Width = m.width
	m.netVP.Height = bodyH
	if m.state == viewMonitoring {
		m.renderMonitoring()
	}
	if m.state == viewNetwork {
		m.renderNetwork()
	}
	// help box has a border (2) + padding (2) + title/footer lines (~4)
	m.helpVP.Width = clampInt(m.width-8, 20, 100)
	m.helpVP.Height = clampInt(m.height-8, 5, 40)
	if m.showHelp {
		m.helpVP.SetContent(buildHelpContent(m.helpVP.Width))
	}
	if m.state == viewDetail {
		m.renderDetail()
	}
	if m.state == viewLogs {
		m.renderLogs()
	}
}

func (m Model) currentService() (gcloud.Service, bool) {
	cur := m.table.Cursor()
	if cur < 0 || cur >= len(m.filteredServices()) {
		return gcloud.Service{}, false
	}
	return m.filteredServices()[cur], true
}

func (m Model) filteredServices() []gcloud.Service {
	if m.filter == "" && m.regionFilter == "" {
		return m.services
	}
	var out []gcloud.Service
	f := strings.ToLower(m.filter)
	for _, s := range m.services {
		if f != "" && !strings.Contains(strings.ToLower(s.Metadata.Name), f) {
			continue
		}
		if m.regionFilter != "" && s.Region() != m.regionFilter {
			continue
		}
		out = append(out, s)
	}
	return out
}

// ---------------------------------------------------------------------------
// View
// ---------------------------------------------------------------------------

func (m Model) View() string {
	if m.width == 0 {
		return "loading…"
	}
	if m.showHelp {
		return m.helpView()
	}

	var body string
	switch m.state {
	case viewServices:
		body = m.servicesView()
	case viewDetail:
		if m.writeMode {
			body = m.writePromptView() + "\n" + m.detailVP.View()
		} else {
			body = m.detailVP.View()
		}
	case viewRevisions:
		body = m.revisionsView()
	case viewLogs:
		if m.searching {
			body = m.searchInput.View() + "\n" + m.logVP.View()
		} else {
			body = m.logVP.View()
		}
	case viewYAML:
		body = m.yamlVP.View()
	case viewBastion:
		body = m.bastionView()
	case viewMonitoring:
		body = m.monVP.View()
	case viewContext:
		body = m.contextView()
	case viewNetwork:
		body = m.netVP.View()
	case viewJobs:
		body = m.jobsView()
	case viewJobExecs:
		body = m.jobExecsView()
	case viewTopoAnim:
		body = m.renderTopoAnim()
	}

	header := m.headerView()
	footer := m.footerView()

	// overlay dialog/palette centered if present
	view := lipJoin(header, body, footer)
	if m.dlg != nil {
		return m.dialogOverlay(view)
	}
	if m.paletteOpen {
		return m.paletteView()
	}
	return view
}

func lipJoin(parts ...string) string {
	return strings.Join(parts, "\n")
}

func (m Model) headerView() string {
	badge := titleStyle.Render("☁ gcrun")

	sep := subtitleStyle.Render(" › ")
	crumb := subtitleStyle.Render("Cloud Run")
	if m.state != viewServices {
		crumb += sep + crumbStyle.Render(m.selected.Metadata.Name) +
			sep + lipgloss.NewStyle().Foreground(colAccent2).Render(m.state.title())
	} else {
		crumb += sep + lipgloss.NewStyle().Foreground(colAccent2).Render(m.state.title())
	}
	left := badge + " " + crumb

	right := ""
	if m.configName != "" {
		right += subtitleStyle.Render("⚙ "+m.configName) + subtitleStyle.Render(" · ")
	}
	right += lipgloss.NewStyle().Foreground(colDim).Render("⛁ ") +
		lipgloss.NewStyle().Foreground(colCyan).Render(m.project)
	if m.regionFilter != "" {
		right += subtitleStyle.Render(" · ") + lipgloss.NewStyle().Foreground(colAccent2).Render(m.regionFilter)
	}
	if m.cli.Impersonate != "" {
		sa := m.cli.Impersonate
		if i := strings.IndexByte(sa, '@'); i > 0 {
			sa = sa[:i] // short form
		}
		right += subtitleStyle.Render(" · ") + warnStyle.Render("🎭"+sa)
	}
	gap := m.width - lipWidth(left) - lipWidth(right) - 1
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) footerView() string {
	if m.filtering {
		return m.filterInput.View()
	}
	if m.loading {
		return footerStyle.Render(m.spinner.View() + " loading…  " + m.footerHints())
	}
	if m.err != nil {
		msg := m.err.Error()
		hint := ""
		if low := strings.ToLower(msg); strings.Contains(low, "permission") || strings.Contains(low, "denied") || strings.Contains(low, "not found") {
			hint = "   → x: switch project · or gcrun -p <project>"
		}
		max := m.width - 4 - lipWidth(hint)
		if max > 8 && len(msg) > max {
			msg = msg[:max] + "…"
		}
		return errStyle.Render("✗ "+msg) + warnStyle.Render(hint)
	}
	if m.status != "" {
		return okStyle.Render("✓ " + m.status)
	}
	return footerStyle.Render(m.footerHints())
}

// footerHints shows the most relevant keys for the current view.
func (m Model) footerHints() string {
	k := func(key, desc string) string {
		return footerKeyStyle.Render(key) + " " + desc
	}
	sep := footerStyle.Render("  ·  ")
	var parts []string
	switch m.state {
	case viewServices:
		focusName := []string{"Resources", "Monitor", "Logs"}[m.dashFocus]
		fctl := footerKeyStyle.Render("1/2/3·Tab") + " " + focusName
		parts = []string{fctl, k("enter", "Detail"), k("l", "Logs"), k("m", "Monitor"), k("b", "bastion"), k("x", "Context"), k("/", "Filter"), k("?", "Help")}
	case viewContext:
		parts = []string{k("Tab", "Mode"), k("enter", "Apply"), k("/", "Filter"), k("esc", "Close")}
	case viewNetwork:
		parts = []string{k("↑↓·enter", "Reach backends"), k("t", "Connectivity"), k("r", "Refresh"), k("esc", "Back")}
	case viewJobs:
		parts = []string{k("enter", "Run history"), k("e", "Run now"), k("r", "Refresh"), k("esc", "Back")}
	case viewJobExecs:
		parts = []string{k("r", "Refresh"), k("esc", "Back"), k("?", "Help")}
	case viewTopoAnim:
		parts = []string{k("w", "to browser"), k("r", "Refresh"), k("esc", "Back")}
	case viewDetail:
		parts = []string{k("v", "Revisions"), k("l", "Logs"), k("m", "Monitor"), k("n", "Network"), k("b", "bastion"), k("s/e/i", "scale/env/image"), k("t", "Traffic"), k("esc", "Back")}
	case viewBastion:
		parts = []string{k("1-9", "Connect by number"), k("enter", "SSH"), k("i", "Image shell"), k("r", "Refresh"), k("esc", "Back")}
	case viewMonitoring:
		parts = []string{k("W", "Window"), k("a", "Auto-refresh"), k("r", "Refresh"), k("esc", "Back"), k("?", "Help")}
	case viewRevisions:
		parts = []string{k("R", "Rollback"), k("esc", "Back"), k("?", "Help")}
	case viewLogs:
		fl := "OFF"
		if m.follow {
			fl = "ON"
		}
		sevName := "ALL"
		if sevLevels[m.sevFilter] != "" {
			sevName = sevLevels[m.sevFilter] + "+"
		}
		parts = []string{
			footerKeyStyle.Render("f") + " tail:" + fl,
			footerKeyStyle.Render("s") + " " + sevName,
			k("/", "Search"), k("w", "Wrap"), k("T", "Time"), k("c", "Clear"), k("esc", "Back"),
		}
	case viewYAML:
		parts = []string{k("↑↓", "Scroll"), k("esc", "Back"), k("?", "Help")}
	}
	return strings.Join(parts, sep)
}
