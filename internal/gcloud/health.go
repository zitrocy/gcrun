package gcloud

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Health is a compact health reading for one service or one revision, built for
// automated decisions (canary gating, watch alerts) rather than the dashboard.
type Health struct {
	Service      string    `json:"service"`
	Revision     string    `json:"revision,omitempty"`
	WindowMin    int       `json:"windowMin"`
	Requests     float64   `json:"requests"`  // req/s (window average)
	Errors       float64   `json:"errors"`    // 5xx req/s
	ErrorRate    float64   `json:"errorRate"` // percent of requests
	P95Ms        float64   `json:"p95Ms"`
	Instances    float64   `json:"instances"`
	MaxInstances int       `json:"maxInstances,omitempty"`
	NoData       bool      `json:"noData"`
	At           time.Time `json:"at"`
}

// Health queries Cloud Monitoring for request rate, 5xx rate, p95 latency and
// instance count. An empty revision means the whole service (all revisions);
// a revision name narrows to that revision, which is what canary gating needs.
func (c Client) Health(ctx context.Context, svc Service, revision string, windowMin, alignSec int) (Health, error) {
	if windowMin <= 0 {
		windowMin = 5
	}
	if alignSec <= 0 {
		alignSec = 60
	}
	token, err := c.accessToken(ctx)
	if err != nil {
		return Health{}, err
	}
	end := time.Now()
	start := end.Add(-time.Duration(windowMin) * time.Minute)
	base := fmt.Sprintf(`resource.type="cloud_run_revision" AND resource.labels.service_name="%s"`, svc.Metadata.Name)
	if rev := strings.TrimSpace(revision); rev != "" {
		base += fmt.Sprintf(` AND resource.labels.revision_name="%s"`, rev)
	}
	mtype := func(t string) string { return fmt.Sprintf(`metric.type="%s" AND %s`, t, base) }

	h := Health{
		Service:      svc.Metadata.Name,
		Revision:     revision,
		WindowMin:    windowMin,
		MaxInstances: maxScaleInt(svc),
		At:           end,
	}

	var mu sync.Mutex
	var firstErr error
	var wg sync.WaitGroup
	run := func(fn func() error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := fn(); err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		}()
	}

	run(func() error {
		series, err := c.queryTimeSeries(ctx, token, mtype("run.googleapis.com/request_count"),
			"ALIGN_RATE", "REDUCE_SUM", "response_code_class", start, end, alignSec)
		if err != nil {
			return err
		}
		var total, errs float64
		for _, s := range series {
			v := Last(s.Points)
			total += v
			if strings.HasPrefix(s.Label, "5") {
				errs += v
			}
		}
		mu.Lock()
		h.Requests, h.Errors = total, errs
		if total > 0 {
			h.ErrorRate = errs / total * 100
		}
		mu.Unlock()
		return nil
	})

	run(func() error {
		series, err := c.queryTimeSeries(ctx, token, mtype("run.googleapis.com/request_latencies"),
			"ALIGN_PERCENTILE_95", "REDUCE_MEAN", "", start, end, alignSec)
		if err != nil {
			return err
		}
		mu.Lock()
		if len(series) > 0 {
			h.P95Ms = Last(series[0].Points)
		}
		mu.Unlock()
		return nil
	})

	run(func() error {
		series, err := c.queryTimeSeries(ctx, token, mtype("run.googleapis.com/container/instance_count"),
			"ALIGN_MEAN", "REDUCE_SUM", "state", start, end, alignSec)
		if err != nil {
			return err
		}
		var n float64
		for _, s := range series {
			n += Last(s.Points)
		}
		mu.Lock()
		h.Instances = n
		mu.Unlock()
		return nil
	})

	wg.Wait()
	if firstErr != nil {
		return h, firstErr
	}
	h.NoData = h.Requests == 0 && h.Instances == 0 && h.P95Ms == 0
	return h, nil
}

// WaitRevisionReady polls until the revision reports Ready, the context is
// done, or the timeout expires.
func (c Client) WaitRevisionReady(ctx context.Context, svc Service, revision string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	deadline := time.Now().Add(timeout)
	for {
		revs, err := c.ListRevisions(ctx, svc)
		if err == nil {
			for _, r := range revs {
				if r.Name != revision {
					continue
				}
				if r.Ready {
					return nil
				}
				if r.Reason != "" && r.Reason != "Deploying" && r.Reason != "Unknown" {
					return fmt.Errorf("Revision %s failed to become ready: %s", revision, r.Reason)
				}
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("Revision %s was not ready within %s", revision, timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// maxScaleInt parses autoscaling.knative.dev/maxScale, 0 when unset.
func maxScaleInt(svc Service) int {
	n, err := strconv.Atoi(svc.MaxScale())
	if err != nil {
		return 0
	}
	return n
}

// SplitString renders a traffic split map deterministically as rev=pct,...
func SplitString(split map[string]int) string {
	keys := make([]string, 0, len(split))
	for k := range split {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, split[k]))
	}
	return strings.Join(parts, ",")
}
