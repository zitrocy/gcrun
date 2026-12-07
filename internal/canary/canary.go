// Package canary implements `gcrun canary`: progressive traffic shifting for a
// Cloud Run service with health gating and automatic rollback.
//
// The runner is deliberately split from gcloud by two small interfaces so the
// step logic, thresholds and rollback behaviour are unit-testable without a
// GCP project.
package canary

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// Controller is the traffic/rollout surface the runner needs.
type Controller interface {
	// Snapshot returns the current service (traffic split, latest ready revision).
	Snapshot(ctx context.Context, name, region string) (gcloud.Service, error)
	// SetSplit applies revision -> percent.
	SetSplit(ctx context.Context, svc gcloud.Service, split map[string]int) (string, error)
	// PreviewSplit renders the command for a split (dry-run / logs).
	PreviewSplit(svc gcloud.Service, split map[string]int) string
	// Rollback sends 100% to a revision.
	Rollback(ctx context.Context, svc gcloud.Service, revision string) (string, error)
	// WaitReady blocks until the revision is Ready (or fails).
	WaitReady(ctx context.Context, svc gcloud.Service, revision string, timeout time.Duration) error
}

// Prober reads health for one revision.
type Prober interface {
	Health(ctx context.Context, svc gcloud.Service, revision string, windowMin, alignSec int) (gcloud.Health, error)
}

// Options configures one canary run.
type Options struct {
	Service string
	Region  string
	// Target is the revision to promote; empty means the latest ready revision.
	Target string
	// Stable is the rollback target; empty means the revision currently
	// serving the largest share (or the newest ready revision that is not Target).
	Stable string
	// Steps are traffic percentages in ascending order; the last one must be 100.
	Steps []int
	// Interval is how long each step is observed before the health check.
	Interval time.Duration
	// MaxErrorRate is the 5xx percentage that triggers rollback (<=0 disables).
	MaxErrorRate float64
	// MaxP95 is the p95 latency that triggers rollback (<=0 disables).
	MaxP95 time.Duration
	// MinRequests is the req/s below which a step is treated as "no data".
	MinRequests float64
	// RequireData makes "no data" a rollback condition instead of a warning.
	RequireData      bool
	DryRun           bool
	ReadinessTimeout time.Duration

	Out   io.Writer
	Sleep func(ctx context.Context, d time.Duration) error
	Now   func() time.Time
}

// StepResult records what happened at one traffic step.
type StepResult struct {
	Percent int            `json:"percent"`
	Split   map[string]int `json:"split"`
	Health  gcloud.Health  `json:"health"`
	Verdict string         `json:"verdict"` // ok | no-data | breached | dry-run | error
	Note    string         `json:"note,omitempty"`
	At      time.Time      `json:"at"`
}

// Result is the outcome of a run.
type Result struct {
	Service        string         `json:"service"`
	Target         string         `json:"target"`
	Stable         string         `json:"stable"`
	Steps          []StepResult   `json:"steps"`
	RolledBack     bool           `json:"rolledBack"`
	RollbackReason string         `json:"rollbackReason,omitempty"`
	FinalSplit     map[string]int `json:"finalSplit"`
}

// Defaults used by the CLI when flags are omitted.
const (
	DefaultInterval     = 60 * time.Second
	DefaultMaxErrorRate = 5.0
	DefaultMaxP95       = 2 * time.Second
)

// DefaultSteps is 10% -> 30% -> 100%.
func DefaultSteps() []int { return []int{10, 30, 100} }

// Validate checks option sanity before any gcloud call.
func (o Options) Validate() error {
	if strings.TrimSpace(o.Service) == "" {
		return errors.New("Service name required (-s)")
	}
	if len(o.Steps) == 0 {
		return errors.New("Traffic steps are empty")
	}
	prev := 0
	for _, s := range o.Steps {
		if s <= 0 || s > 100 {
			return fmt.Errorf("Step values must be between 1 and 100: %d", s)
		}
		if s <= prev {
			return fmt.Errorf("Steps must be ascending: %v", o.Steps)
		}
		prev = s
	}
	if prev != 100 {
		return fmt.Errorf("The last step must be 100%% (got: %d)", prev)
	}
	if o.Interval <= 0 {
		return errors.New("Watch interval must be > 0")
	}
	if o.MaxErrorRate <= 0 && o.MaxP95 <= 0 && !o.RequireData {
		return errors.New("No rollback condition — set at least one 5xx or p95 threshold")
	}
	return nil
}

// Run executes the canary rollout.
func Run(ctx context.Context, ctrl Controller, prober Prober, opt Options) (Result, error) {
	if opt.Interval <= 0 {
		opt.Interval = DefaultInterval
	}
	if opt.MaxP95 == 0 {
		opt.MaxP95 = DefaultMaxP95
	}
	if opt.ReadinessTimeout <= 0 {
		opt.ReadinessTimeout = 5 * time.Minute
	}
	if opt.Out == nil {
		opt.Out = io.Discard
	}
	if opt.Sleep == nil {
		opt.Sleep = sleepCtx
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if err := opt.Validate(); err != nil {
		return Result{}, err
	}

	svc, err := ctrl.Snapshot(ctx, opt.Service, opt.Region)
	if err != nil {
		return Result{}, err
	}
	res := Result{Service: svc.Metadata.Name}

	target := opt.Target
	if target == "" {
		target = svc.Status.LatestReadyRevisionName
	}
	if target == "" {
		return res, errors.New("No revision to promote found (no latest-ready revision)")
	}
	res.Target = target

	stable := opt.Stable
	if stable == "" {
		stable = pickStable(svc, target)
	}
	if stable == "" {
		return res, fmt.Errorf("No rollback target (previous stable revision) found — specify one with --stable (target: %s)", target)
	}
	if stable == target {
		return res, errors.New("Target and stable revisions are the same — check that a new revision was deployed")
	}
	res.Stable = stable

	fmt.Fprintf(opt.Out, "▶ canary: %s\n", svc.Metadata.Name)
	fmt.Fprintf(opt.Out, "  target revision  %s\n", target)
	fmt.Fprintf(opt.Out, "  stable revision  %s\n", stable)
	fmt.Fprintf(opt.Out, "  step         %s  (interval %s)\n", joinSteps(opt.Steps), opt.Interval)
	fmt.Fprintf(opt.Out, "  threshold    %s\n", thresholdText(opt))
	if opt.DryRun {
		_, _ = fmt.Fprintln(opt.Out, "  [dry-run] no traffic is actually changed.")
		_, _ = fmt.Fprintln(opt.Out)
		for i, pct := range opt.Steps {
			split := splitFor(target, stable, pct)
			fmt.Fprintf(opt.Out, "[%d/%d] %3d%%  %s\n", i+1, len(opt.Steps), pct, gcloud.SplitString(split))
			fmt.Fprintf(opt.Out, "        $ %s\n", ctrl.PreviewSplit(svc, split))
			res.Steps = append(res.Steps, StepResult{
				Percent: pct, Split: split, Verdict: "dry-run", At: opt.Now(),
			})
		}
		res.FinalSplit = splitFor(target, stable, 100)
		return res, nil
	}

	if err := ctrl.WaitReady(ctx, svc, target, opt.ReadinessTimeout); err != nil {
		return res, err
	}

	windowMin := int(math.Ceil(opt.Interval.Minutes()))
	if windowMin < 1 {
		windowMin = 1
	}

	for i, pct := range opt.Steps {
		split := splitFor(target, stable, pct)
		if _, err := ctrl.SetSplit(ctx, svc, split); err != nil {
			res.Steps = append(res.Steps, StepResult{Percent: pct, Split: split, Verdict: "error", Note: err.Error(), At: opt.Now()})
			// A half-applied rollout is worse than a rollback: send everything
			// back to the stable revision and report the original error.
			if rbErr := rollback(ctx, ctrl, svc, stable, opt, &res); rbErr != nil {
				return res, fmt.Errorf("%w (rollback also failed: %v)", err, rbErr)
			}
			return res, err
		}
		fmt.Fprintf(opt.Out, "[%d/%d] %3d%%  %s\n", i+1, len(opt.Steps), pct, gcloud.SplitString(split))

		if err := opt.Sleep(ctx, opt.Interval); err != nil {
			if rbErr := rollback(ctx, ctrl, svc, stable, opt, &res); rbErr != nil {
				return res, fmt.Errorf("%w (rollback also failed: %v)", err, rbErr)
			}
			return res, err
		}

		h, err := prober.Health(ctx, svc, target, windowMin, 60)
		step := StepResult{Percent: pct, Split: split, Health: h, At: opt.Now()}
		if err != nil {
			step.Verdict = "breached"
			step.Note = "Failed to query metrics: " + err.Error()
			res.Steps = append(res.Steps, step)
			fmt.Fprintf(opt.Out, "      ⚠ %s\n", step.Note)
			if rbErr := rollback(ctx, ctrl, svc, stable, opt, &res); rbErr != nil {
				return res, fmt.Errorf("%w (rollback also failed: %v)", err, rbErr)
			}
			return res, err
		}

		fmt.Fprintf(opt.Out, "      observe: %s\n", healthText(h))
		if breach := evaluate(h, opt); breach != "" {
			step.Verdict = "breached"
			step.Note = breach
			res.Steps = append(res.Steps, step)
			res.RolledBack = true
			res.RollbackReason = breach
			fmt.Fprintf(opt.Out, "      ✗ %s — immediate rollback to the previous stable revision\n", breach)
			if rbErr := rollback(ctx, ctrl, svc, stable, opt, &res); rbErr != nil {
				return res, fmt.Errorf("%s (rollback failed: %v)", breach, rbErr)
			}
			return res, nil
		}
		if h.NoData || (opt.MinRequests > 0 && h.Requests < opt.MinRequests) {
			step.Verdict = "no-data"
			step.Note = "Almost no traffic — verdict deferred"
			fmt.Fprintf(opt.Out, "      … %s\n", step.Note)
		} else {
			step.Verdict = "ok"
			_, _ = fmt.Fprintln(opt.Out, "      ✓ OK")
		}
		res.Steps = append(res.Steps, step)
	}

	res.FinalSplit = splitFor(target, stable, 100)
	fmt.Fprintf(opt.Out, "\n✔ %d%% shift done — %s\n", 100, target)
	return res, nil
}

func rollback(ctx context.Context, ctrl Controller, svc gcloud.Service, stable string, opt Options, res *Result) error {
	if _, err := ctrl.Rollback(ctx, svc, stable); err != nil {
		res.FinalSplit = nil
		return err
	}
	res.FinalSplit = map[string]int{stable: 100}
	fmt.Fprintf(opt.Out, "      ↺ rollback done — %s=100\n", stable)
	return nil
}

// evaluate returns a non-empty reason when the sample breaches a threshold.
func evaluate(h gcloud.Health, opt Options) string {
	if h.NoData {
		if opt.RequireData {
			return "No metric data (--require-data)"
		}
		return ""
	}
	if opt.MaxErrorRate > 0 && h.ErrorRate > opt.MaxErrorRate {
		return fmt.Sprintf("5xx %.1f%% > %.1f%%", h.ErrorRate, opt.MaxErrorRate)
	}
	if opt.MaxP95 > 0 && h.P95Ms > float64(opt.MaxP95.Milliseconds()) {
		return fmt.Sprintf("p95 %s > %s", msDuration(h.P95Ms), opt.MaxP95)
	}
	if opt.MinRequests > 0 && h.Requests < opt.MinRequests {
		if opt.RequireData {
			return fmt.Sprintf("requests %.1f req/s < min %.1f", h.Requests, opt.MinRequests)
		}
	}
	return ""
}

func splitFor(target, stable string, pct int) map[string]int {
	if pct >= 100 {
		return map[string]int{target: 100}
	}
	return map[string]int{target: pct, stable: 100 - pct}
}

// pickStable chooses the rollback target: the revision currently serving the
// most traffic that is not the target; otherwise the newest ready revision that
// is not the target.
func pickStable(svc gcloud.Service, target string) string {
	best, bestPct := "", -1
	for _, t := range svc.Status.Traffic {
		name := t.RevisionName
		if t.LatestRevision && name == "" {
			name = svc.Status.LatestReadyRevisionName
		}
		if name == "" || name == target {
			continue
		}
		if t.Percent > bestPct {
			best, bestPct = name, t.Percent
		}
	}
	if best != "" {
		return best
	}
	return ""
}

func joinSteps(steps []int) string {
	parts := make([]string, len(steps))
	for i, s := range steps {
		parts[i] = fmt.Sprintf("%d%%", s)
	}
	return strings.Join(parts, " → ")
}

func thresholdText(opt Options) string {
	var parts []string
	if opt.MaxErrorRate > 0 {
		parts = append(parts, fmt.Sprintf("5xx > %.1f%%", opt.MaxErrorRate))
	}
	if opt.MaxP95 > 0 {
		parts = append(parts, fmt.Sprintf("p95 > %s", opt.MaxP95))
	}
	if opt.RequireData {
		parts = append(parts, "Roll back when data is missing")
	}
	if len(parts) == 0 {
		return "None"
	}
	return strings.Join(parts, " or ")
}

func healthText(h gcloud.Health) string {
	if h.NoData {
		return "No data"
	}
	return fmt.Sprintf("5xx %.2f%% (%.1f req/s) · p95 %s · instances %.0f",
		h.ErrorRate, h.Requests, msDuration(h.P95Ms), h.Instances)
}

func msDuration(ms float64) string {
	d := time.Duration(ms * float64(time.Millisecond))
	return d.Round(time.Millisecond).String()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// SortedSteps returns a sorted copy (CLI convenience).
func SortedSteps(steps []int) []int {
	out := append([]int(nil), steps...)
	sort.Ints(out)
	return out
}
