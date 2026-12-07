// Package watch implements `gcrun watch`: a lightweight Cloud Run monitor for
// 5xx spikes and instance surges that pushes alerts to Slack, Discord or any
// generic JSON webhook.
//
// Alerts are de-duplicated per rule with a cooldown so an incident produces one
// message instead of one per tick.
package watch

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
)

// Sample is one observation of a service. The JSON tags are the stable wire
// shape of `gcrun watch --json`, so scripts can rely on them.
type Sample struct {
	Service     string    `json:"service"`
	Project     string    `json:"project,omitempty"`
	Region      string    `json:"region,omitempty"`
	URL         string    `json:"url,omitempty"`
	Ready       bool      `json:"ready"`
	ReadyReason string    `json:"readyReason,omitempty"`
	ErrorRate   float64   `json:"errorRate"` // percent
	Requests    float64   `json:"requests"`  // req/s
	P95Ms       float64   `json:"p95Ms"`
	Instances   float64   `json:"instances"`
	MaxScale    int       `json:"maxScale,omitempty"`
	At          time.Time `json:"at"`
}

// Sampler produces a Sample; the gcloud-backed implementation lives in
// gcloud_sampler.go, tests use a scripted fake.
type Sampler interface {
	Sample(ctx context.Context, name, region string) (Sample, error)
}

// Rules are the alert thresholds.
type Rules struct {
	// MaxErrorRate is the 5xx percent that raises a warning.
	MaxErrorRate float64
	// CriticalErrorRate is the 5xx percent that raises a critical alert.
	CriticalErrorRate float64
	// MaxP95 raises a warning above this latency (0 disables).
	MaxP95 time.Duration
	// InstanceSpikeRatio alerts when the instance count grows by this factor
	// over the previous tick (0 disables).
	InstanceSpikeRatio float64
	// InstanceCeiling alerts at this share of max instances (0 disables).
	InstanceCeiling float64
	// MinRequests ignores the 5xx rule below this traffic (req/s) to avoid
	// noise on idle services.
	MinRequests float64
}

// DefaultRules are tuned for a small production service.
func DefaultRules() Rules {
	return Rules{
		MaxErrorRate:       5,
		CriticalErrorRate:  20,
		MaxP95:             5 * time.Second,
		InstanceSpikeRatio: 2,
		InstanceCeiling:    0.9,
		MinRequests:        0.05,
	}
}

// Alert is one rule violation.
type Alert struct {
	Kind      string    `json:"kind"` // always "alert"
	Service   string    `json:"service"`
	Project   string    `json:"project,omitempty"`
	Region    string    `json:"region,omitempty"`
	Rule      string    `json:"rule"` // 5xx | instances | ready | p95
	Severity  string    `json:"severity"`
	Message   string    `json:"message"`
	Value     float64   `json:"value"`
	Threshold float64   `json:"threshold"`
	URL       string    `json:"url,omitempty"`
	At        time.Time `json:"at"`
	Source    string    `json:"source"`
}

// Title is the one-line form used by chat notifications.
func (a Alert) Title() string {
	return fmt.Sprintf("%s %s — %s", strings.ToUpper(a.Severity), a.Service, a.Message)
}

// Notifier delivers one alert.
type Notifier interface {
	Notify(ctx context.Context, a Alert) error
	Name() string
}

// Watcher polls one service and fans alerts out.
type Watcher struct {
	Service   string
	Region    string
	Rules     Rules
	Cooldown  time.Duration
	Sampler   Sampler
	Notifiers []Notifier
	Out       io.Writer
	Now       func() time.Time

	lastSent map[string]time.Time
	prev     *Sample
}

// NewWatcher builds a watcher with sane defaults.
func NewWatcher(service string, sampler Sampler, notifiers []Notifier) *Watcher {
	return &Watcher{
		Service:   service,
		Rules:     DefaultRules(),
		Cooldown:  10 * time.Minute,
		Sampler:   sampler,
		Notifiers: notifiers,
		Now:       time.Now,
		lastSent:  map[string]time.Time{},
	}
}

func (w *Watcher) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// Evaluate turns a sample into the alerts its rules produce.
func (w *Watcher) Evaluate(s Sample) []Alert {
	var out []Alert
	base := Alert{
		Kind:    "alert",
		Service: s.Service,
		Project: s.Project,
		Region:  s.Region,
		URL:     s.URL,
		At:      s.At,
		Source:  "gcrun watch",
	}
	if base.At.IsZero() {
		base.At = w.now()
	}

	if !s.Ready {
		a := base
		a.Rule = "ready"
		a.Severity = "critical"
		a.Message = "Service is not Ready (" + orUnknown(s.ReadyReason) + ")"
		out = append(out, a)
	}

	if w.Rules.MaxErrorRate > 0 && s.Requests >= w.Rules.MinRequests && s.ErrorRate >= w.Rules.MaxErrorRate {
		a := base
		a.Rule = "5xx"
		a.Severity = "warning"
		if w.Rules.CriticalErrorRate > 0 && s.ErrorRate >= w.Rules.CriticalErrorRate {
			a.Severity = "critical"
		}
		a.Value = round2(s.ErrorRate)
		a.Threshold = w.Rules.MaxErrorRate
		a.Message = fmt.Sprintf("5xx error rate %.1f%% (threshold %.1f%%, %.2f req/s)", s.ErrorRate, w.Rules.MaxErrorRate, s.Requests)
		out = append(out, a)
	}

	if w.Rules.MaxP95 > 0 && s.P95Ms >= float64(w.Rules.MaxP95.Milliseconds()) {
		a := base
		a.Rule = "p95"
		a.Severity = "warning"
		a.Value = round2(s.P95Ms)
		a.Threshold = float64(w.Rules.MaxP95.Milliseconds())
		a.Message = fmt.Sprintf("p95 latency %s (threshold %s)", msDuration(s.P95Ms), w.Rules.MaxP95)
		out = append(out, a)
	}

	inst := w.instanceAlert(base, s)
	if inst != nil {
		out = append(out, *inst)
	}
	return out
}

func (w *Watcher) instanceAlert(base Alert, s Sample) *Alert {
	if s.Instances <= 0 {
		return nil
	}
	// Ceiling: approaching max instances.
	if w.Rules.InstanceCeiling > 0 && s.MaxScale > 0 &&
		s.Instances >= float64(s.MaxScale)*w.Rules.InstanceCeiling {
		a := base
		a.Rule = "instances"
		a.Severity = "warning"
		a.Value = s.Instances
		a.Threshold = float64(s.MaxScale) * w.Rules.InstanceCeiling
		a.Message = fmt.Sprintf("%.0f instances of max %d — %.0f%% (near scale cap)",
			s.Instances, s.MaxScale, s.Instances/float64(s.MaxScale)*100)
		return &a
	}
	// Surge: a sudden jump over the previous tick.
	if w.Rules.InstanceSpikeRatio > 0 && w.prev != nil && w.prev.Instances > 0 {
		ratio := s.Instances / w.prev.Instances
		if ratio >= w.Rules.InstanceSpikeRatio && s.Instances-w.prev.Instances >= 2 {
			a := base
			a.Rule = "instances"
			a.Severity = "warning"
			a.Value = round2(ratio)
			a.Threshold = w.Rules.InstanceSpikeRatio
			a.Message = fmt.Sprintf("instance spike %.0f → %.0f (%.1fx)", w.prev.Instances, s.Instances, ratio)
			return &a
		}
	}
	return nil
}

// CheckOnce samples, filters by cooldown and delivers. It returns the alerts
// that were actually delivered (or would have been, with no notifiers).
func (w *Watcher) CheckOnce(ctx context.Context) ([]Alert, error) {
	s, err := w.Sampler.Sample(ctx, w.Service, w.Region)
	if err != nil {
		return nil, err
	}
	alerts := w.Evaluate(s)
	w.prev = &s

	var sent []Alert
	for _, a := range alerts {
		key := a.Service + "/" + a.Rule
		if last, ok := w.lastSent[key]; ok && w.now().Sub(last) < w.cooldownValue() {
			continue // still cooling down
		}
		if err := w.deliver(ctx, a); err != nil {
			_, _ = fmt.Fprintf(w.out(), "  ! alert send failed (%s): %v\n", a.Rule, err)
			continue // do not start the cooldown; retry next tick
		}
		w.lastSent[key] = w.now()
		sent = append(sent, a)
	}
	return sent, nil
}

func (w *Watcher) deliver(ctx context.Context, a Alert) error {
	_, _ = fmt.Fprintf(w.out(), "  ! %s\n", a.Title())
	var firstErr error
	for _, n := range w.Notifiers {
		if err := n.Notify(ctx, a); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (w *Watcher) cooldownValue() time.Duration {
	if w.Cooldown > 0 {
		return w.Cooldown
	}
	return 10 * time.Minute
}

func (w *Watcher) out() io.Writer {
	if w.Out != nil {
		return w.Out
	}
	return io.Discard
}

// Run polls until the context is cancelled. When once is true it checks a
// single time and returns.
func (w *Watcher) Run(ctx context.Context, interval time.Duration, once bool) error {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if w.lastSent == nil {
		w.lastSent = map[string]time.Time{}
	}
	if once {
		_, err := w.CheckOnce(ctx)
		return err
	}
	_, _ = fmt.Fprintf(w.out(), "▶ watch: %s  (interval %s, cooldown %s)\n", w.Service, interval, w.cooldownValue())
	t := time.NewTicker(interval)
	defer t.Stop()
	if _, err := w.CheckOnce(ctx); err != nil {
		fmt.Fprintf(w.out(), "  ! sample query failed: %v\n", err)
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			if _, err := w.CheckOnce(ctx); err != nil {
				fmt.Fprintf(w.out(), "  ! sample query failed: %v\n", err)
			}
		}
	}
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unknown"
	}
	return s
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

func msDuration(ms float64) string {
	return (time.Duration(ms * float64(time.Millisecond))).Round(time.Millisecond).String()
}
