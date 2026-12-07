package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// TestMain isolates HOME/config so savePrefs() in tests never writes to the
// real ~/.config (or ~/Library/Application Support)/gcrun/state.json.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gcrun-test-home")
	if err == nil {
		_ = os.Setenv("HOME", dir)
		_ = os.Setenv("XDG_CONFIG_HOME", dir)
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}

func sampleService(name string, ready bool) gcloud.Service {
	var s gcloud.Service
	s.Metadata.Name = name
	s.Metadata.Labels = map[string]string{"cloud.googleapis.com/location": "asia-northeast3"}
	s.Metadata.CreationTimestamp = time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
	s.Status.URL = "https://" + name + ".a.run.app"
	s.Status.LatestReadyRevisionName = name + "-00002-abc"
	s.Status.Conditions = []gcloud.Condition{{Type: "Ready", Status: boolStr(ready), Reason: "Deploying"}}
	s.Status.Traffic = []gcloud.TrafficTarget{
		{RevisionName: name + "-00002-abc", Percent: 100, LatestRevision: true},
	}
	s.Spec.Template.Metadata.Annotations = map[string]string{
		"autoscaling.knative.dev/minScale": "1",
		"autoscaling.knative.dev/maxScale": "10",
	}
	s.Spec.Template.Spec.ContainerConcurrency = 80
	s.Spec.Template.Spec.TimeoutSeconds = 300
	s.Spec.Template.Spec.ServiceAccountName = "svc@proj.iam.gserviceaccount.com"
	c := gcloud.Container{Image: "asia-northeast3-docker.pkg.dev/p/r/app:dev-latest"}
	c.Resources.Limits = map[string]string{"cpu": "1", "memory": "3Gi"}
	c.Ports = []struct {
		Name          string `json:"name"`
		ContainerPort int    `json:"containerPort"`
	}{{Name: "http1", ContainerPort: 8080}}
	c.Env = []gcloud.EnvVar{{Name: "LOG_LEVEL", Value: "info"}, {Name: "API_KEY"}}
	s.Spec.Template.Spec.Containers = []gcloud.Container{c}
	return s
}

func boolStr(b bool) string {
	if b {
		return "True"
	}
	return "False"
}

// drive feeds a message and returns the updated model, asserting View never panics.
func drive(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	nm, _ := m.Update(msg)
	out := nm.(Model)
	_ = out.View() // must not panic
	return out
}

func TestViewsDoNotPanic(t *testing.T) {
	cli := gcloud.Client{Project: "test-proj"}
	m := New(cli, "test-proj")

	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{
		sampleService("dev-api", true),
		sampleService("dev-worker", false),
	}})

	if got := m.View(); !strings.Contains(got, "dev-api") {
		t.Fatalf("services view missing service name:\n%s", got)
	}

	// help overlay
	help := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("?")})
	if !strings.Contains(help.View(), "Help") {
		t.Fatal("help overlay not shown")
	}
	// nav keys scroll (don't close); Esc closes
	help = drive(t, help, tea.KeyMsg{Type: tea.KeyDown})
	if !help.showHelp {
		t.Fatal("help should stay open on scroll keys")
	}
	help = drive(t, help, tea.KeyMsg{Type: tea.KeyEsc})
	if help.showHelp {
		t.Fatal("help should close on Esc")
	}

	// Esc at top level must NOT quit — model stays in services view.
	esc := drive(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if esc.state != viewServices {
		t.Fatal("Esc at top level changed state unexpectedly")
	}

	// enter -> detail
	det := drive(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if det.state != viewDetail {
		t.Fatalf("expected detail view, got %v", det.state)
	}
	if !strings.Contains(det.View(), "Env vars") {
		t.Fatal("detail view missing env section")
	}

	// detail -> logs
	logs := drive(t, det, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	if logs.state != viewLogs {
		t.Fatalf("expected logs view, got %v", logs.state)
	}
	logs = drive(t, logs, logsMsg{entries: []gcloud.LogEntry{
		{Timestamp: time.Now(), Severity: "INFO", Message: "started ok"},
		{Timestamp: time.Now(), Severity: "ERROR", Message: "boom failed"},
	}})
	// severity cycle + wrap + ts toggles must not panic
	logs = drive(t, logs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	logs = drive(t, logs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
	logs = drive(t, logs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("T")})
	logs = drive(t, logs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("f")})
	// Esc returns to detail (where we came from)
	logs = drive(t, logs, tea.KeyMsg{Type: tea.KeyEsc})
	if logs.state != viewDetail {
		t.Fatalf("logs Esc should return to detail, got %v", logs.state)
	}

	// detail -> rollback confirm dialog via revisions
	rev := drive(t, det, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("v")})
	rev = drive(t, rev, revisionsMsg{revs: []gcloud.Revision{
		{Name: "dev-api-00002-abc", Created: time.Now(), Ready: true, Percent: 100, CPU: "1", Memory: "3Gi"},
		{Name: "dev-api-00001-xyz", Created: time.Now().Add(-time.Hour), Ready: true, CPU: "1", Memory: "3Gi"},
	}})
	if rev.state != viewRevisions {
		t.Fatalf("expected revisions view, got %v", rev.state)
	}
	dlg := drive(t, rev, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("R")})
	if dlg.dlg == nil {
		t.Fatal("rollback should open confirm dialog")
	}
	if !strings.Contains(dlg.View(), "Confirm") {
		t.Fatal("dialog overlay not rendered")
	}
	// 'n' cancels
	dlg = drive(t, dlg, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if dlg.dlg != nil {
		t.Fatal("dialog should be dismissed on 'n'")
	}
}

func TestBastionView(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})

	// enter detail, then 'b' opens the VPC picker
	det := drive(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	bas := drive(t, det, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")})
	if bas.state != viewBastion {
		t.Fatalf("expected bastion view, got %v", bas.state)
	}
	bas = drive(t, bas, instancesMsg{insts: []gcloud.Instance{
		{Name: "devops-bastion", Zone: "asia-northeast3-a", Network: "vpc", InternalIP: "198.51.100.2", Status: "RUNNING"},
		{Name: "devops-proxy", Zone: "asia-northeast3-a", Network: "vpc", InternalIP: "198.51.100.3", ExternalIP: "203.0.113.1", Status: "RUNNING"},
	}})
	if !strings.Contains(bas.View(), "devops-bastion") {
		t.Fatalf("bastion view missing instance:\n%s", bas.View())
	}
	// Enter must produce an SSH command without panicking (cmd not executed here)
	_, cmd := bas.updateBastion(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("Enter on a bastion row should return an SSH command")
	}
	// number key connects directly to that row
	num2, ncmd := bas.updateBastion(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if ncmd == nil {
		t.Fatal("number key should start an SSH command")
	}
	if num2.(Model).bastionTable.Cursor() != 1 {
		t.Fatalf("number '2' should move cursor to row 1, got %d", num2.(Model).bastionTable.Cursor())
	}
	// Esc returns to detail
	back := drive(t, bas, tea.KeyMsg{Type: tea.KeyEsc})
	if back.state != viewDetail {
		t.Fatalf("bastion Esc should return to detail, got %v", back.state)
	}
}

func TestMonitoringView(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})

	mon := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m")})
	if mon.state != viewMonitoring {
		t.Fatalf("expected monitoring view, got %v", mon.state)
	}
	mon = drive(t, mon, metricsMsg{m: gcloud.RunMetrics{
		ReqByClass: map[string][]float64{
			"2xx": {0.1, 0.2, 0.4, 0.3},
			"5xx": {0, 0, 0.1, 0.2},
		},
		P50: []float64{100, 120, 110, 130}, P95: []float64{300, 350, 400, 380}, P99: []float64{800, 900, 1200, 1100},
		InstActive: []float64{1, 2, 2, 3}, InstIdle: []float64{0, 0, 1, 0},
		CPU: []float64{0.2, 0.3, 0.45, 0.5}, Mem: []float64{0.5, 0.55, 0.6, 0.62},
		AlignSec: 60, WindowMin: 60,
	}})
	v := mon.View()
	for _, want := range []string{"requests", "error rate", "p95", "CPU"} {
		if !strings.Contains(v, want) {
			t.Fatalf("monitoring view missing %q:\n%s", want, v)
		}
	}
	// window cycle + auto toggle must not panic
	mon = drive(t, mon, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("W")})
	mon = drive(t, mon, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	back := drive(t, mon, tea.KeyMsg{Type: tea.KeyEsc})
	if back.state != viewServices {
		t.Fatalf("monitoring Esc should return to services, got %v", back.state)
	}
}

func TestContextView(t *testing.T) {
	m := New(gcloud.Client{Project: "demo-dev"}, "demo-dev")
	m = drive(t, m, tea.WindowSizeMsg{Width: 130, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})

	cx := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if cx.state != viewContext {
		t.Fatalf("expected context view, got %v", cx.state)
	}
	cx = drive(t, cx, configsMsg{cfgs: []gcloud.Configuration{
		{Name: "default", Active: true, Account: "dev@example.com", Project: "demo-dev"},
		{Name: "prod", Project: "demo-prod"},
	}})
	if !strings.Contains(cx.View(), "Profile") || !strings.Contains(cx.View(), "default") {
		t.Fatalf("context view missing profile content:\n%s", cx.View())
	}
	// Tab to project mode, then region mode — must not panic
	cx = drive(t, cx, tea.KeyMsg{Type: tea.KeyTab})
	if cx.ctxMode != 1 {
		t.Fatalf("Tab should move to project mode, got %d", cx.ctxMode)
	}
	cx = drive(t, cx, tea.KeyMsg{Type: tea.KeyTab})
	if cx.ctxMode != 2 {
		t.Fatalf("Tab should move to region mode, got %d", cx.ctxMode)
	}
	if !strings.Contains(cx.View(), "(all)") {
		t.Fatalf("region mode should list all:\n%s", cx.View())
	}
	// applying a profile switch returns a command
	cx.ctxMode = 0
	cx.rebuildContextTable()
	_, cmd := cx.applyContextSelection()
	if cmd == nil {
		t.Fatal("applying a profile should return a reload command")
	}
}

func TestNetworkView(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 130, Height: 44})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})

	n := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	if n.state != viewNetwork {
		t.Fatalf("expected network view, got %v", n.state)
	}
	n = drive(t, n, topologyMsg{topo: gcloud.Topology{
		Service: "dev-api", VPC: "demo-vpc", Ingress: "internal-and-cloud-load-balancing",
		LB:       gcloud.InternalRoute{Host: "api.dev.example.com", LBIP: "192.0.2.10"},
		Bastions: []gcloud.Instance{{Name: "devops-bastion", Zone: "z-a", InternalIP: "192.0.2.58"}},
		Endpoints: []gcloud.Endpoint{
			{Name: "dev-auth-db-psc", Kind: "Cloud SQL", IP: "192.0.2.46", Port: 5432},
			{Name: "elk-01", Kind: "ELK", IP: "192.0.2.43", Port: 9200},
		},
	}})
	v := n.View()
	for _, want := range []string{"Topology", "Internal LB", "192.0.2.10", "Cloud SQL", "devops-bastion"} {
		if !strings.Contains(v, want) {
			t.Fatalf("network view missing %q:\n%s", want, v)
		}
	}
	// laptop results render
	n = drive(t, n, connMsg{source: "laptop", results: []gcloud.ConnResult{
		{Label: "DNS api", Source: "laptop", OK: true, Detail: "203.0.113.4"},
	}})
	// pressing t with a bastion present should kick a probe (returns a cmd)
	_, cmd := n.updateNetwork(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("t")})
	if cmd == nil {
		t.Fatal("t should start bastion probe when a bastion exists")
	}
	back := drive(t, n, tea.KeyMsg{Type: tea.KeyEsc})
	if back.state != viewServices {
		t.Fatalf("network Esc should return to services, got %v", back.state)
	}
}

func TestSparkline(t *testing.T) {
	if got := sparkline(nil, 0, 10); got == "" {
		t.Fatal("empty sparkline should render placeholder")
	}
	s := sparkline([]float64{0, 5, 10}, 10, 3)
	r := []rune(s)
	if len(r) != 3 {
		t.Fatalf("sparkline should be fixed width 3, got %d: %q", len(r), s)
	}
	if r[0] != '▁' || r[2] != '█' {
		t.Fatalf("sparkline scaling wrong: %q", s)
	}
	// resampling: many points → still fixed width
	long := make([]float64, 200)
	if len([]rune(sparkline(long, 1, 24))) != 24 {
		t.Fatal("resample to fixed width failed")
	}
}

func TestDashboard(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 140, Height: 44})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{
		sampleService("dev-api", true), sampleService("dev-worker", false),
	}})

	v := m.View()
	for _, want := range []string{"Services", "Container", "Instances", "Advisor", "Monitoring", "Logs", "dev-api"} {
		if !strings.Contains(v, want) {
			t.Fatalf("dashboard missing %q", want)
		}
	}

	// Tab cycles focus 0→1→2→0 (list → monitor → logs)
	m1 := drive(t, m, tea.KeyMsg{Type: tea.KeyTab})
	if m1.dashFocus != 1 {
		t.Fatalf("Tab should focus monitor, got %d", m1.dashFocus)
	}
	m2 := drive(t, m1, tea.KeyMsg{Type: tea.KeyTab})
	m3 := drive(t, m2, tea.KeyMsg{Type: tea.KeyTab})
	if m3.dashFocus != 0 {
		t.Fatalf("Tab x3 should return to list, got %d", m3.dashFocus)
	}

	// mouse click on the logs area (bottom) focuses logs
	clicked, _ := m.handleDashMouse(tea.MouseMsg{
		Action: tea.MouseActionPress, Button: tea.MouseButtonLeft,
		X: m.leftW + 5, Y: m.dashLogTop + 1,
	})
	if clicked.(Model).dashFocus != 2 {
		t.Fatalf("click on logs area should focus logs, got %d", clicked.(Model).dashFocus)
	}
}

func sampleJob(name string) gcloud.Job {
	var j gcloud.Job
	j.Metadata.Name = name
	j.Metadata.Labels = map[string]string{"cloud.googleapis.com/location": "asia-northeast3"}
	j.Status.ExecutionCount = 3
	j.Status.Conditions = []gcloud.Condition{{Type: "Ready", Status: "True"}}
	c := gcloud.Container{Image: "asia-northeast3-docker.pkg.dev/p/r/job:dev-latest"}
	j.Spec.Template.Spec.Template.Spec.Containers = []gcloud.Container{c}
	j.Spec.Template.Spec.Template.Spec.TaskCount = 2
	return j
}

func TestJobsView(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})

	jv := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("J")})
	if jv.state != viewJobs {
		t.Fatalf("J should open jobs, got %v", jv.state)
	}
	jv = drive(t, jv, jobsMsg{jobs: []gcloud.Job{sampleJob("nightly-sync"), sampleJob("cleanup")}})
	if !strings.Contains(jv.View(), "nightly-sync") {
		t.Fatalf("jobs view missing job:\n%s", jv.View())
	}
	// e → execute confirm dialog
	dlg := drive(t, jv, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("e")})
	if dlg.dlg == nil {
		t.Fatal("e should open an execute confirm dialog")
	}
	// Enter → executions view
	ex := drive(t, jv, tea.KeyMsg{Type: tea.KeyEnter})
	if ex.state != viewJobExecs {
		t.Fatalf("Enter should open executions, got %v", ex.state)
	}
	ex = drive(t, ex, executionsMsg{execs: []gcloud.Execution{
		{Metadata: struct {
			Name              string `json:"name"`
			CreationTimestamp string `json:"creationTimestamp"`
		}{Name: "cleanup-abc12", CreationTimestamp: time.Now().Format(time.RFC3339)}},
	}})
	if !strings.Contains(ex.View(), "cleanup-abc12") {
		t.Fatalf("executions view missing execution:\n%s", ex.View())
	}
	back := drive(t, ex, tea.KeyMsg{Type: tea.KeyEsc})
	if back.state != viewJobs {
		t.Fatalf("Esc from executions should return to jobs, got %v", back.state)
	}
}

func TestPalette(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{
		sampleService("dev-api", true), sampleService("dev-worker", true),
	}})

	// ':' opens the palette
	pal := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":")})
	if !pal.paletteOpen {
		t.Fatal("':' should open the palette")
	}
	if !strings.Contains(pal.View(), "Command palette") {
		t.Fatal("palette view not shown")
	}
	// type a service name → it appears in items
	pal = drive(t, pal, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("worker")})
	items := pal.paletteItems()
	if len(items) == 0 || items[0].kind != "svc" || items[0].arg != "dev-worker" {
		t.Fatalf("palette should match service: %#v", items)
	}
	// Enter jumps to that service's detail
	jumped, _ := pal.execPalette(items[0])
	jm := jumped.(Model)
	if jm.state != viewDetail || jm.selected.Metadata.Name != "dev-worker" {
		t.Fatalf("palette enter should open dev-worker detail, got %v / %s", jm.state, jm.selected.Metadata.Name)
	}
	// a command item returns a cmd (copy URL)
	m2 := pal
	m2.paletteInput.SetValue("URL")
	cmds := m2.paletteItems()
	var found *palItem
	for i := range cmds {
		if cmds[i].arg == "cp-url" {
			found = &cmds[i]
		}
	}
	if found == nil {
		t.Fatal("palette should expose cp-url command")
	}
	_, c := m2.execPalette(*found)
	if c == nil {
		t.Fatal("cp-url should return a clipboard command")
	}
}

func TestPersistedRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)            // darwin: UserConfigDir = HOME/Library/Application Support
	t.Setenv("XDG_CONFIG_HOME", tmp) // linux: UserConfigDir = XDG_CONFIG_HOME
	want := Persisted{Project: "demo-prod", Region: "asia-northeast3", Impersonate: "sa@example.iam", MonWindow: 180}
	want.Save()
	got := LoadState()
	if got != want {
		t.Fatalf("persisted state round-trip mismatch: got %+v want %+v", got, want)
	}
}

func TestWriteScale(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})
	det := drive(t, m, tea.KeyMsg{Type: tea.KeyEnter})

	// 's' enters scale write mode
	w := drive(t, det, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if !w.writeMode || w.writeKind != "scale" {
		t.Fatalf("'s' should open scale write mode, got mode=%v kind=%q", w.writeMode, w.writeKind)
	}
	// valid input → confirm dialog showing the gcloud command
	ok, _ := w.confirmWrite("2,8")
	okm := ok.(Model)
	if okm.dlg == nil || !strings.Contains(okm.dlg.prompt, "--min-instances 2") || !strings.Contains(okm.dlg.prompt, "--max-instances 8") {
		t.Fatalf("scale confirm should preview gcloud command:\n%v", okm.dlg)
	}
	// invalid input → no dialog, status set
	bad, _ := w.confirmWrite("abc")
	if bad.(Model).dlg != nil {
		t.Fatal("invalid scale input should not open a dialog")
	}
	// env requires KEY=VALUE
	w.writeKind = "env"
	ev, _ := w.confirmWrite("LOG_LEVEL=debug")
	if ev.(Model).dlg == nil || !strings.Contains(ev.(Model).dlg.prompt, "--update-env-vars LOG_LEVEL=debug") {
		t.Fatal("env confirm should preview update-env-vars command")
	}
}

func TestAdvisor(t *testing.T) {
	notReady := sampleService("x", false)
	fs := analyze(notReady, gcloud.RunMetrics{}, false)
	if worstSev(fs) != 2 {
		t.Fatalf("not-ready service should yield a critical finding, got sev %d", worstSev(fs))
	}
}

func TestTopoAnim(t *testing.T) {
	m := New(gcloud.Client{Project: "p"}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{sampleService("dev-api", true)}})
	// open via network → animate
	nv := drive(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	an := drive(t, nv, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if an.state != viewTopoAnim {
		t.Fatalf("'a' should open animated topology, got %v", an.state)
	}
	// feed topology + a tick; view must render without panic
	an = drive(t, an, topologyMsg{topo: gcloud.Topology{
		Service: "dev-api", VPC: "vpc", LB: gcloud.InternalRoute{LBIP: "198.51.100.3"},
		Bastions:  []gcloud.Instance{{Name: "bastion", InternalIP: "198.51.100.2"}},
		Endpoints: []gcloud.Endpoint{{Kind: "Cloud SQL", IP: "198.51.100.4", Port: 5432, Name: "db"}, {Kind: "Redis", IP: "198.51.100.5", Port: 6379, Name: "cache"}},
	}})
	an = drive(t, an, topoErrMsg{0.9})
	an = drive(t, an, topoTickMsg(time.Now()))
	if !strings.Contains(an.View(), "dev-api") {
		t.Fatal("animated topology should render the service name")
	}
	back := drive(t, an, tea.KeyMsg{Type: tea.KeyEsc})
	if back.state != viewNetwork {
		t.Fatalf("Esc should return to network, got %v", back.state)
	}
}

func TestGaugeBar(t *testing.T) {
	plain := lipgloss.NewStyle()
	empty := stripANSI(gaugeBar(0, 10, plain))
	if strings.Count(empty, "█") != 0 {
		t.Fatalf("0%% gauge should have no full blocks: %q", empty)
	}
	full := stripANSI(gaugeBar(1, 10, plain))
	if strings.Count(full, "█") != 10 {
		t.Fatalf("100%% gauge should be 10 full blocks: %q", full)
	}
	half := stripANSI(gaugeBar(0.5, 10, plain))
	if strings.Count(half, "█") != 5 {
		t.Fatalf("50%% of 10 should be 5 full blocks: %q", half)
	}
}

func stripANSI(s string) string {
	var b strings.Builder
	inEsc := false
	for _, r := range s {
		if r == '\x1b' {
			inEsc = true
			continue
		}
		if inEsc {
			if r == 'm' {
				inEsc = false
			}
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestFilter(t *testing.T) {
	m := New(gcloud.Client{}, "p")
	m = drive(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = drive(t, m, servicesMsg{svcs: []gcloud.Service{
		sampleService("alpha", true), sampleService("beta", true),
	}})
	m.filter = "alph"
	if got := m.filteredServices(); len(got) != 1 || got[0].Metadata.Name != "alpha" {
		t.Fatalf("filter failed: %#v", got)
	}
}
