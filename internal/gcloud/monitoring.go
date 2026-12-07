package gcloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cloud Monitoring metrics for Cloud Run. There is no `gcloud monitoring
// time-series list` command, so we call the v3 REST API directly using an OAuth
// access token from `gcloud auth print-access-token` (reuses the user's login).

func (c Client) accessToken(ctx context.Context) (string, error) {
	args := []string{"auth", "print-access-token"}
	if c.Impersonate != "" {
		args = append(args, "--impersonate-service-account", c.Impersonate)
	}
	out, _, err := execCommand(ctx, "gcloud", args...)
	if err != nil {
		return "", fmt.Errorf("access token: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (c Client) monitoringHTTP() *http.Client {
	if c.httpClient != nil {
		return c.httpClient
	}
	return http.DefaultClient
}

// Series is one labelled metric line over time (chronological).
type Series struct {
	Label  string
	Points []float64
}

type tsResponse struct {
	TimeSeries []struct {
		Metric struct {
			Labels map[string]string `json:"labels"`
		} `json:"metric"`
		Points []struct {
			Interval struct {
				EndTime time.Time `json:"endTime"`
			} `json:"interval"`
			Value struct {
				DoubleValue *float64 `json:"doubleValue"`
				Int64Value  *string  `json:"int64Value"`
			} `json:"value"`
		} `json:"points"`
	} `json:"timeSeries"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// queryTimeSeries runs one timeSeries.list call. labelKey selects which
// metric.label becomes the Series label; reducer (optional) aggregates across
// series grouped by that label.
func (c Client) queryTimeSeries(ctx context.Context, token, filter, aligner, reducer, labelKey string,
	start, end time.Time, alignSec int) ([]Series, error) {

	q := url.Values{}
	q.Set("filter", filter)
	q.Set("interval.startTime", start.UTC().Format(time.RFC3339))
	q.Set("interval.endTime", end.UTC().Format(time.RFC3339))
	q.Set("aggregation.alignmentPeriod", fmt.Sprintf("%ds", alignSec))
	q.Set("aggregation.perSeriesAligner", aligner)
	if reducer != "" {
		q.Set("aggregation.crossSeriesReducer", reducer)
		if labelKey != "" {
			q.Add("aggregation.groupByFields", "metric.label.\""+labelKey+"\"")
		}
	}
	endpoint := "https://monitoring.googleapis.com/v3/projects/" + c.Project + "/timeSeries?" + q.Encode()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.monitoringHTTP().Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	var tr tsResponse
	if err := json.NewDecoder(resp.Body).Decode(&tr); err != nil {
		return nil, err
	}
	if tr.Error != nil {
		return nil, fmt.Errorf("%s", tr.Error.Message)
	}

	var out []Series
	for _, s := range tr.TimeSeries {
		label := ""
		if labelKey != "" {
			label = s.Metric.Labels[labelKey]
		}
		pts := make([]float64, 0, len(s.Points))
		// API returns points newest-first; reverse to chronological.
		for i := len(s.Points) - 1; i >= 0; i-- {
			v := s.Points[i].Value
			switch {
			case v.DoubleValue != nil:
				pts = append(pts, *v.DoubleValue)
			case v.Int64Value != nil:
				f, _ := strconv.ParseFloat(*v.Int64Value, 64)
				pts = append(pts, f)
			default:
				pts = append(pts, 0)
			}
		}
		out = append(out, Series{Label: label, Points: pts})
	}
	return out, nil
}

// RunMetrics is the bundle the monitoring view renders.
type RunMetrics struct {
	ReqByClass map[string][]float64 // "2xx","3xx","4xx","5xx"
	P50        []float64
	P95        []float64
	P99        []float64
	InstActive []float64
	InstIdle   []float64
	CPU        []float64 // 0..1
	Mem        []float64 // 0..1
	NetRx      []float64 // bytes/s received
	NetTx      []float64 // bytes/s sent
	WindowMin  int
	AlignSec   int
	End        time.Time // window end (used to date the max point)
}

// FetchRunMetrics pulls the standard Cloud Run dashboard metrics for a service
// over the last windowMin minutes, fanning the queries out concurrently.
func (c Client) FetchRunMetrics(ctx context.Context, svc Service, windowMin, alignSec int) (RunMetrics, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return RunMetrics{}, err
	}
	end := time.Now()
	start := end.Add(-time.Duration(windowMin) * time.Minute)
	base := fmt.Sprintf(`resource.labels.service_name="%s"`, svc.Metadata.Name)
	mtype := func(t string) string { return fmt.Sprintf(`metric.type="%s" AND %s`, t, base) }

	rm := RunMetrics{ReqByClass: map[string][]float64{}, WindowMin: windowMin, AlignSec: alignSec, End: end}

	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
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
		s, err := c.queryTimeSeries(ctx, token, mtype("run.googleapis.com/request_count"),
			"ALIGN_RATE", "REDUCE_SUM", "response_code_class", start, end, alignSec)
		if err != nil {
			return err
		}
		mu.Lock()
		for _, ser := range s {
			cls := ser.Label
			if cls == "" {
				cls = "—"
			}
			rm.ReqByClass[cls] = ser.Points
		}
		mu.Unlock()
		return nil
	})

	percentile := func(aligner string, dst *[]float64) {
		run(func() error {
			s, err := c.queryTimeSeries(ctx, token, mtype("run.googleapis.com/request_latencies"),
				aligner, "REDUCE_MEAN", "", start, end, alignSec)
			if err != nil {
				return err
			}
			mu.Lock()
			if len(s) > 0 {
				*dst = s[0].Points
			}
			mu.Unlock()
			return nil
		})
	}
	percentile("ALIGN_PERCENTILE_50", &rm.P50)
	percentile("ALIGN_PERCENTILE_95", &rm.P95)
	percentile("ALIGN_PERCENTILE_99", &rm.P99)

	run(func() error {
		s, err := c.queryTimeSeries(ctx, token, mtype("run.googleapis.com/container/instance_count"),
			"ALIGN_MEAN", "REDUCE_SUM", "state", start, end, alignSec)
		if err != nil {
			return err
		}
		mu.Lock()
		for _, ser := range s {
			if ser.Label == "idle" {
				rm.InstIdle = ser.Points
			} else {
				rm.InstActive = ser.Points
			}
		}
		mu.Unlock()
		return nil
	})

	utilization := func(metric string, dst *[]float64) {
		run(func() error {
			s, err := c.queryTimeSeries(ctx, token, mtype(metric),
				"ALIGN_PERCENTILE_95", "REDUCE_MEAN", "", start, end, alignSec)
			if err != nil {
				return err
			}
			mu.Lock()
			if len(s) > 0 {
				*dst = s[0].Points
			}
			mu.Unlock()
			return nil
		})
	}
	utilization("run.googleapis.com/container/cpu/utilizations", &rm.CPU)
	utilization("run.googleapis.com/container/memory/utilizations", &rm.Mem)

	netflow := func(metric string, dst *[]float64) {
		run(func() error {
			s, err := c.queryTimeSeries(ctx, token, mtype(metric),
				"ALIGN_RATE", "REDUCE_SUM", "", start, end, alignSec)
			if err != nil {
				return err
			}
			mu.Lock()
			if len(s) > 0 {
				*dst = s[0].Points
			}
			mu.Unlock()
			return nil
		})
	}
	netflow("run.googleapis.com/container/network/received_bytes_count", &rm.NetRx)
	netflow("run.googleapis.com/container/network/sent_bytes_count", &rm.NetTx)

	wg.Wait()
	return rm, firstErr
}

// SeriesMax returns the maximum point in a series (0 for empty).
func SeriesMax(pts []float64) float64 {
	max := 0.0
	for _, p := range pts {
		if p > max {
			max = p
		}
	}
	return max
}

// SumLast returns the most recent value across the given series map.
func SumLast(m map[string][]float64) float64 {
	var total float64
	for _, pts := range m {
		if len(pts) > 0 {
			total += pts[len(pts)-1]
		}
	}
	return total
}

// Last returns the final point of a series, or 0.
func Last(pts []float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	return pts[len(pts)-1]
}

// sortedClasses returns response-code classes in display order.
func SortedClasses(m map[string][]float64) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
