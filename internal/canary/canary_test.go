package canary

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

type fakeController struct {
	svc       gcloud.Service
	splitErr  error
	readyErr  error
	splits    []map[string]int
	rollbacks []string
	waited    []string
}

func (f *fakeController) Snapshot(_ context.Context, name, region string) (gcloud.Service, error) {
	if f.svc.Metadata.Name != name {
		return gcloud.Service{}, errors.New("not found")
	}
	return f.svc, nil
}

func (f *fakeController) SetSplit(_ context.Context, _ gcloud.Service, split map[string]int) (string, error) {
	if f.splitErr != nil {
		return "", f.splitErr
	}
	cp := map[string]int{}
	for k, v := range split {
		cp[k] = v
	}
	f.splits = append(f.splits, cp)
	return "ok", nil
}

func (f *fakeController) PreviewSplit(_ gcloud.Service, split map[string]int) string {
	return "gcloud run services update-traffic api --to-revisions " + gcloud.SplitString(split)
}

func (f *fakeController) Rollback(_ context.Context, _ gcloud.Service, revision string) (string, error) {
	f.rollbacks = append(f.rollbacks, revision)
	return "ok", nil
}

func (f *fakeController) WaitReady(_ context.Context, _ gcloud.Service, revision string, _ time.Duration) error {
	f.waited = append(f.waited, revision)
	return f.readyErr
}

type fakeProber struct {
	health []gcloud.Health
	errs   []error
	i      int
}

func (p *fakeProber) Health(_ context.Context, _ gcloud.Service, _ string, _, _ int) (gcloud.Health, error) {
	i := p.i
	if i >= len(p.health) {
		i = len(p.health) - 1
	}
	p.i++
	var err error
	if i < len(p.errs) {
		err = p.errs[i]
	}
	return p.health[i], err
}

func testService() gcloud.Service {
	var s gcloud.Service
	s.Metadata.Name = "api"
	s.Metadata.Namespace = "demo-proj"
	s.Metadata.Labels = map[string]string{"cloud.googleapis.com/location": "asia-northeast3"}
	s.Status.LatestReadyRevisionName = "api-00012-new"
	s.Status.URL = "https://api.example.dev"
	s.Status.Traffic = []gcloud.TrafficTarget{{RevisionName: "api-00011-old", Percent: 100}}
	s.Status.Conditions = []gcloud.Condition{{Type: "Ready", Status: "True"}}
	return s
}

func healthy() gcloud.Health {
	return gcloud.Health{Service: "api", Revision: "api-00012-new", Requests: 42, Errors: 0.2, ErrorRate: 0.5, P95Ms: 120, Instances: 3}
}

func baseOptions(out *bytes.Buffer, sleeps *[]time.Duration) Options {
	return Options{
		Service:      "api",
		Steps:        []int{10, 30, 100},
		Interval:     time.Minute,
		MaxErrorRate: 5,
		MaxP95:       2 * time.Second,
		Out:          out,
		Sleep: func(_ context.Context, d time.Duration) error {
			*sleeps = append(*sleeps, d)
			return nil
		},
		Now: func() time.Time { return time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC) },
	}
}

func TestCanaryHappyPath(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	prober := &fakeProber{health: []gcloud.Health{healthy(), healthy(), healthy()}}
	var out bytes.Buffer
	var sleeps []time.Duration

	res, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.RolledBack {
		t.Fatalf("healthy rollout must not roll back: %+v", res)
	}
	if res.Target != "api-00012-new" || res.Stable != "api-00011-old" {
		t.Fatalf("wrong revisions: target=%q stable=%q", res.Target, res.Stable)
	}
	if len(ctrl.splits) != 3 {
		t.Fatalf("expected 3 traffic updates, got %d: %v", len(ctrl.splits), ctrl.splits)
	}
	if ctrl.splits[0]["api-00012-new"] != 10 || ctrl.splits[0]["api-00011-old"] != 90 {
		t.Fatalf("first step should be 10/90: %v", ctrl.splits[0])
	}
	if ctrl.splits[1]["api-00012-new"] != 30 || ctrl.splits[1]["api-00011-old"] != 70 {
		t.Fatalf("second step should be 30/70: %v", ctrl.splits[1])
	}
	if len(ctrl.splits[2]) != 1 || ctrl.splits[2]["api-00012-new"] != 100 {
		t.Fatalf("final step should be 100%% to target: %v", ctrl.splits[2])
	}
	if len(ctrl.rollbacks) != 0 {
		t.Fatalf("unexpected rollback: %v", ctrl.rollbacks)
	}
	if len(sleeps) != 3 || sleeps[0] != time.Minute {
		t.Fatalf("each step must observe for the interval: %v", sleeps)
	}
	if res.FinalSplit["api-00012-new"] != 100 {
		t.Fatalf("final split should be 100%% target: %v", res.FinalSplit)
	}
	for _, st := range res.Steps {
		if st.Verdict != "ok" {
			t.Fatalf("step %d verdict = %q", st.Percent, st.Verdict)
		}
	}
	if !strings.Contains(out.String(), "✔ 100% shift done") {
		t.Fatalf("output should announce completion:\n%s", out.String())
	}
}

func TestCanaryRollsBackOnErrorRate(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	bad := healthy()
	bad.ErrorRate, bad.Errors = 12.5, 9
	prober := &fakeProber{health: []gcloud.Health{healthy(), bad, healthy()}}
	var out bytes.Buffer
	var sleeps []time.Duration

	res, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err != nil {
		t.Fatalf("rollback is a handled outcome, got error: %v", err)
	}
	if !res.RolledBack {
		t.Fatal("expected rollback")
	}
	if len(ctrl.rollbacks) != 1 || ctrl.rollbacks[0] != "api-00011-old" {
		t.Fatalf("must roll back to the stable revision: %v", ctrl.rollbacks)
	}
	if len(ctrl.splits) != 2 {
		t.Fatalf("should stop after the breaching step, got %d updates", len(ctrl.splits))
	}
	if !strings.Contains(res.RollbackReason, "5xx") || !strings.Contains(res.RollbackReason, "12.5") {
		t.Fatalf("reason should carry the measurement: %q", res.RollbackReason)
	}
	if res.FinalSplit["api-00011-old"] != 100 {
		t.Fatalf("final split should be stable=100: %v", res.FinalSplit)
	}
	if !strings.Contains(out.String(), "rollback done") {
		t.Fatalf("output should report the rollback:\n%s", out.String())
	}
}

func TestCanaryRollsBackOnLatency(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	slow := healthy()
	slow.P95Ms = 4200
	prober := &fakeProber{health: []gcloud.Health{slow}}
	var out bytes.Buffer
	var sleeps []time.Duration

	res, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !res.RolledBack || !strings.Contains(res.RollbackReason, "p95") {
		t.Fatalf("latency breach should roll back: %+v", res)
	}
}

func TestCanaryDryRunTouchesNothing(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	prober := &fakeProber{health: []gcloud.Health{healthy()}}
	var out bytes.Buffer
	var sleeps []time.Duration
	opt := baseOptions(&out, &sleeps)
	opt.DryRun = true

	res, err := Run(context.Background(), ctrl, prober, opt)
	if err != nil {
		t.Fatalf("dry-run: %v", err)
	}
	if len(ctrl.splits) != 0 || len(ctrl.rollbacks) != 0 {
		t.Fatalf("dry-run must not change traffic: splits=%v rollbacks=%v", ctrl.splits, ctrl.rollbacks)
	}
	if len(ctrl.waited) != 0 {
		t.Fatal("dry-run should not wait on readiness")
	}
	if prober.i != 0 {
		t.Fatal("dry-run should not query metrics")
	}
	if len(res.Steps) != 3 {
		t.Fatalf("dry-run should describe every step, got %d", len(res.Steps))
	}
	for _, s := range res.Steps {
		if s.Verdict != "dry-run" {
			t.Fatalf("step verdict = %q", s.Verdict)
		}
	}
	text := out.String()
	if !strings.Contains(text, "--to-revisions api-00011-old=90,api-00012-new=10") {
		t.Fatalf("dry-run should print the exact command:\n%s", text)
	}
	if !strings.Contains(text, "[dry-run]") {
		t.Fatalf("dry-run should be labelled:\n%s", text)
	}
}

func TestCanarySetSplitErrorStillRollsBack(t *testing.T) {
	ctrl := &fakeController{svc: testService(), splitErr: errors.New("permission denied")}
	prober := &fakeProber{health: []gcloud.Health{healthy()}}
	var out bytes.Buffer
	var sleeps []time.Duration

	_, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("expected the gcloud error, got %v", err)
	}
	if len(ctrl.rollbacks) != 1 {
		t.Fatalf("a half-applied rollout should be rolled back: %v", ctrl.rollbacks)
	}
}

func TestCanaryHealthErrorRollsBack(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	prober := &fakeProber{health: []gcloud.Health{healthy()}, errs: []error{errors.New("metrics unavailable")}}
	var out bytes.Buffer
	var sleeps []time.Duration

	_, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err == nil {
		t.Fatal("a failed health check must be reported")
	}
	if len(ctrl.rollbacks) != 1 {
		t.Fatal("a failed health check must roll back")
	}
}

func TestCanaryNoDataWarnsAndContinues(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	empty := gcloud.Health{Service: "api", Revision: "api-00012-new", NoData: true}
	prober := &fakeProber{health: []gcloud.Health{empty, empty, empty}}
	var out bytes.Buffer
	var sleeps []time.Duration

	res, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.RolledBack {
		t.Fatal("no data without --require-data should not roll back")
	}
	if res.Steps[0].Verdict != "no-data" {
		t.Fatalf("verdict = %q", res.Steps[0].Verdict)
	}
	if !strings.Contains(out.String(), "verdict deferred") {
		t.Fatalf("output should explain the missing data:\n%s", out.String())
	}
}

func TestCanaryRequireDataRollsBack(t *testing.T) {
	ctrl := &fakeController{svc: testService()}
	empty := gcloud.Health{NoData: true}
	prober := &fakeProber{health: []gcloud.Health{empty}}
	var out bytes.Buffer
	var sleeps []time.Duration
	opt := baseOptions(&out, &sleeps)
	opt.RequireData = true

	res, err := Run(context.Background(), ctrl, prober, opt)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !res.RolledBack || !strings.Contains(res.RollbackReason, "No metric data") {
		t.Fatalf("expected a data-guard rollback: %+v", res)
	}
}

func TestCanaryRequiresStableRevision(t *testing.T) {
	svc := testService()
	svc.Status.Traffic = []gcloud.TrafficTarget{{RevisionName: "api-00012-new", Percent: 100}}
	ctrl := &fakeController{svc: svc}
	prober := &fakeProber{health: []gcloud.Health{healthy()}}
	var out bytes.Buffer
	var sleeps []time.Duration

	_, err := Run(context.Background(), ctrl, prober, baseOptions(&out, &sleeps))
	if err == nil || !strings.Contains(err.Error(), "--stable") {
		t.Fatalf("expected a stable revision error, got %v", err)
	}
	if len(ctrl.splits) != 0 {
		t.Fatal("nothing should be changed without a rollback target")
	}
}

func TestCanaryValidation(t *testing.T) {
	cases := []struct {
		name string
		opt  Options
		want string
	}{
		{"no service", Options{Steps: []int{100}, Interval: time.Minute, MaxErrorRate: 5}, "Service name"},
		{"no steps", Options{Service: "api", Interval: time.Minute, MaxErrorRate: 5}, "steps are empty"},
		{"not ascending", Options{Service: "api", Steps: []int{30, 10, 100}, Interval: time.Minute, MaxErrorRate: 5}, "ascending"},
		{"out of range", Options{Service: "api", Steps: []int{0, 100}, Interval: time.Minute, MaxErrorRate: 5}, "between 1 and 100"},
		{"must end at 100", Options{Service: "api", Steps: []int{10, 30}, Interval: time.Minute, MaxErrorRate: 5}, "100"},
		{"no thresholds", Options{Service: "api", Steps: []int{100}, Interval: time.Minute}, "rollback condition"},
		{"no interval", Options{Service: "api", Steps: []int{100}, MaxErrorRate: 5}, "interval must be"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.opt.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() = %v, want mention of %q", err, tc.want)
			}
		})
	}
	if err := (Options{Service: "api", Steps: []int{10, 100}, Interval: time.Minute, MaxErrorRate: 5}).Validate(); err != nil {
		t.Fatalf("valid options rejected: %v", err)
	}
}

func TestPickStableFallsBackToTrafficShare(t *testing.T) {
	svc := testService()
	svc.Status.Traffic = []gcloud.TrafficTarget{
		{RevisionName: "api-00009-a", Percent: 10},
		{RevisionName: "api-00011-old", Percent: 70},
		{RevisionName: "api-00012-new", Percent: 20},
	}
	got := pickStable(svc, "api-00012-new")
	if got != "api-00011-old" {
		t.Fatalf("stable should be the biggest non-target share, got %q", got)
	}
	fresh := testService()
	fresh.Status.Traffic = []gcloud.TrafficTarget{{RevisionName: "api-00011-old", Percent: 100}}
	if got := pickStable(fresh, "api-00011-old"); got != "" {
		t.Fatalf("no stable candidate expected, got %q", got)
	}
}

func TestSplitFor(t *testing.T) {
	s := splitFor("new", "old", 30)
	if s["new"] != 30 || s["old"] != 70 {
		t.Fatalf("30%% split wrong: %v", s)
	}
	if s := splitFor("new", "old", 100); len(s) != 1 || s["new"] != 100 {
		t.Fatalf("100%% split should only list the target: %v", s)
	}
}
