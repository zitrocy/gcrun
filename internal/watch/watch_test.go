package watch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSampler struct {
	samples []Sample
	err     error
	i       int
}

func (f *fakeSampler) Sample(_ context.Context, name, _ string) (Sample, error) {
	if f.err != nil {
		return Sample{}, f.err
	}
	if len(f.samples) == 0 {
		return Sample{Service: name}, nil
	}
	i := f.i
	if i >= len(f.samples) {
		i = len(f.samples) - 1
	}
	f.i++
	s := f.samples[i]
	if s.Service == "" {
		s.Service = name
	}
	return s, nil
}

func badSample() Sample {
	return Sample{
		Service: "api", Project: "demo", Region: "asia-northeast3",
		Ready: true, ReadyReason: "Ready",
		Requests: 20, ErrorRate: 25, P95Ms: 300, Instances: 2, MaxScale: 20,
		At: time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC),
	}
}

func TestEvaluateErrorRateAndInstances(t *testing.T) {
	w := NewWatcher("api", &fakeSampler{}, nil)
	w.Rules = DefaultRules()
	s := badSample()
	s.Instances = 19 // 95% of max 20
	alerts := w.Evaluate(s)
	if len(alerts) != 2 {
		t.Fatalf("expected 5xx + instance alerts, got %+v", alerts)
	}
	byRule := map[string]Alert{}
	for _, a := range alerts {
		byRule[a.Rule] = a
	}
	if a := byRule["5xx"]; a.Severity != "critical" {
		t.Fatalf("25%% 5xx should be critical: %+v", a)
	}
	if a := byRule["instances"]; !strings.Contains(a.Message, "near scale cap") {
		t.Fatalf("instance ceiling message wrong: %+v", a)
	}
	if !strings.Contains(byRule["5xx"].Title(), "api") {
		t.Fatalf("title should name the service: %q", byRule["5xx"].Title())
	}
}

func TestEvaluateWarningBelowCritical(t *testing.T) {
	w := NewWatcher("api", &fakeSampler{}, nil)
	w.Rules = DefaultRules()
	s := badSample()
	s.ErrorRate = 7
	s.Instances = 1
	alerts := w.Evaluate(s)
	if len(alerts) != 1 || alerts[0].Severity != "warning" {
		t.Fatalf("7%% should be a warning: %+v", alerts)
	}
}

func TestEvaluateIgnoresIdleTraffic(t *testing.T) {
	w := NewWatcher("api", &fakeSampler{}, nil)
	w.Rules = DefaultRules()
	s := badSample()
	s.Requests = 0.001
	s.ErrorRate = 100
	s.Instances = 0
	if alerts := w.Evaluate(s); len(alerts) != 0 {
		t.Fatalf("idle service should not page: %+v", alerts)
	}
}

func TestEvaluateNotReady(t *testing.T) {
	w := NewWatcher("api", &fakeSampler{}, nil)
	w.Rules = DefaultRules()
	s := badSample()
	s.Ready = false
	s.ReadyReason = "RevisionFailed"
	s.ErrorRate, s.Instances = 0, 0
	alerts := w.Evaluate(s)
	if len(alerts) != 1 || alerts[0].Rule != "ready" || alerts[0].Severity != "critical" {
		t.Fatalf("unready service must alert: %+v", alerts)
	}
	if !strings.Contains(alerts[0].Message, "RevisionFailed") {
		t.Fatalf("reason missing: %s", alerts[0].Message)
	}
}

func TestCooldownSuppressesDuplicates(t *testing.T) {
	sampler := &fakeSampler{samples: []Sample{badSample()}}
	w := NewWatcher("api", sampler, nil)
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	w.Now = func() time.Time { return now }
	w.Cooldown = 10 * time.Minute
	w.Rules = DefaultRules()

	first, err := w.CheckOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("first check should emit the 5xx alert, got %d", len(first))
	}
	now = now.Add(time.Minute)
	second, err := w.CheckOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 0 {
		t.Fatalf("duplicate inside cooldown must be suppressed, got %+v", second)
	}
	now = now.Add(10 * time.Minute)
	third, err := w.CheckOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(third) != 1 {
		t.Fatalf("after cooldown the alert should repeat, got %d", len(third))
	}
}

func TestInstanceSpike(t *testing.T) {
	first := badSample()
	first.Instances = 2
	first.ErrorRate = 0
	first.Requests = 10
	second := first
	second.Instances = 7
	sampler := &fakeSampler{samples: []Sample{first, second}}
	w := NewWatcher("api", sampler, nil)
	w.Rules = DefaultRules()
	w.Rules.MaxP95 = 0
	w.Cooldown = time.Minute

	if _, err := w.CheckOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	alerts, err := w.CheckOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(alerts) != 1 || alerts[0].Rule != "instances" {
		t.Fatalf("expected an instance spike alert, got %+v", alerts)
	}
	if !strings.Contains(alerts[0].Message, "spike") || !strings.Contains(alerts[0].Message, "2 → 7") {
		t.Fatalf("spike message wrong: %s", alerts[0].Message)
	}
}

func TestSamplerErrorPropagates(t *testing.T) {
	w := NewWatcher("api", &fakeSampler{err: errors.New("gcloud failed")}, nil)
	if _, err := w.CheckOnce(context.Background()); err == nil {
		t.Fatal("sampler errors must surface")
	}
}

// ---- webhook payloads -------------------------------------------------------

type capture struct {
	mu   sync.Mutex
	body []byte
	hits int
}

func captureServer(t *testing.T) (*httptest.Server, *capture) {
	t.Helper()
	c := &capture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		c.body = b
		c.hits++
		c.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

func TestSlackPayload(t *testing.T) {
	srv, c := captureServer(t)
	w := NewWatcher("api", &fakeSampler{samples: []Sample{badSample()}}, []Notifier{&Slack{URL: srv.URL}})
	w.Rules = DefaultRules()
	if _, err := w.CheckOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(c.body, &payload); err != nil {
		t.Fatalf("payload: %v (%s)", err, c.body)
	}
	if !strings.Contains(payload.Text, "api") || !strings.Contains(payload.Text, "5xx") {
		t.Fatalf("slack text missing details: %q", payload.Text)
	}
	if !strings.Contains(payload.Text, "25.0%") {
		t.Fatalf("slack text should carry the measured value: %q", payload.Text)
	}
}

func TestDiscordPayload(t *testing.T) {
	srv, c := captureServer(t)
	w := NewWatcher("api", &fakeSampler{samples: []Sample{badSample()}}, []Notifier{&Discord{URL: srv.URL}})
	w.Rules = DefaultRules()
	if _, err := w.CheckOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Username string `json:"username"`
		Embeds   []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			Color       int    `json:"color"`
		} `json:"embeds"`
	}
	if err := json.Unmarshal(c.body, &payload); err != nil {
		t.Fatalf("payload: %v (%s)", err, c.body)
	}
	if len(payload.Embeds) != 1 {
		t.Fatalf("expected one embed, got %d", len(payload.Embeds))
	}
	e := payload.Embeds[0]
	if !strings.Contains(e.Title, "CRITICAL") || !strings.Contains(e.Title, "api") {
		t.Fatalf("embed title wrong: %q", e.Title)
	}
	if e.Color != colorCritical {
		t.Fatalf("critical alerts should be red, got %#x", e.Color)
	}
	if !strings.Contains(e.Description, "5xx") {
		t.Fatalf("embed description wrong: %q", e.Description)
	}
}

func TestGenericPayloadIsTheAlert(t *testing.T) {
	srv, c := captureServer(t)
	w := NewWatcher("api", &fakeSampler{samples: []Sample{badSample()}}, []Notifier{&Generic{URL: srv.URL}})
	w.Rules = DefaultRules()
	if _, err := w.CheckOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var a Alert
	if err := json.Unmarshal(c.body, &a); err != nil {
		t.Fatalf("payload: %v (%s)", err, c.body)
	}
	if a.Kind != "alert" || a.Service != "api" || a.Rule != "5xx" || a.Severity != "critical" {
		t.Fatalf("generic payload should be the alert itself: %+v", a)
	}
	if a.Value != 25 || a.Threshold != 5 {
		t.Fatalf("value/threshold wrong: %+v", a)
	}
	if a.Source != "gcrun watch" || a.Project != "demo" {
		t.Fatalf("context missing: %+v", a)
	}
}

type flakyNotifier struct {
	mu    sync.Mutex
	fails int
	got   []Alert
}

func (f *flakyNotifier) Name() string { return "flaky" }
func (f *flakyNotifier) Notify(_ context.Context, a Alert) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fails > 0 {
		f.fails--
		return errors.New("temporary failure")
	}
	f.got = append(f.got, a)
	return nil
}

func TestFailedDeliveryRetriesNextTick(t *testing.T) {
	n := &flakyNotifier{fails: 1}
	w := NewWatcher("api", &fakeSampler{samples: []Sample{badSample()}}, []Notifier{n})
	w.Rules = DefaultRules()
	w.Rules.InstanceCeiling = 0
	w.Cooldown = time.Minute
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	w.Now = func() time.Time { return now }

	first, err := w.CheckOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 0 {
		t.Fatalf("failed delivery must not count as sent: %+v", first)
	}
	now = now.Add(5 * time.Second)
	second, err := w.CheckOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || len(n.got) != 1 {
		t.Fatalf("retry should deliver after a failure: sent=%d delivered=%d", len(second), len(n.got))
	}
}

func TestWebhookErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "invalid_token")
	}))
	defer srv.Close()
	n := &Slack{URL: srv.URL}
	err := n.Notify(context.Background(), Alert{Service: "api", Rule: "5xx", Message: "x"})
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("expected HTTP 403 error, got %v", err)
	}
	if strings.Contains(err.Error(), srv.URL) {
		t.Fatal("error must not leak the full webhook URL")
	}
}

func TestParseNotifiers(t *testing.T) {
	ns := ParseNotifiers("https://hooks.slack.com/x", "", "https://example.com/hook")
	if len(ns) != 2 {
		t.Fatalf("expected 2 notifiers, got %d", len(ns))
	}
	if ns[0].Name() != "slack" || ns[1].Name() != "webhook" {
		t.Fatalf("wrong order/names: %s %s", ns[0].Name(), ns[1].Name())
	}
	if got := ParseNotifiers("", "", ""); len(got) != 0 {
		t.Fatalf("empty config should produce no notifiers, got %d", len(got))
	}
}

func TestMaskURL(t *testing.T) {
	masked := MaskURL("https://hooks.slack.com/services/T000/B000/XXXXSECRET")
	if strings.Contains(masked, "XXXXSECRET") {
		t.Fatalf("masked URL leaked the secret: %s", masked)
	}
	if !strings.HasPrefix(masked, "https://hooks.slack.com/") {
		t.Fatalf("masked URL lost the host: %s", masked)
	}
}
