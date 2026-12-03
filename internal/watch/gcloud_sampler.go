package watch

import (
	"context"
	"fmt"
	"time"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// GCloudSampler reads a service's readiness and metrics through gcloud.
type GCloudSampler struct {
	Client gcloud.Client
	// WindowMin is the metric lookback (default 5 minutes).
	WindowMin int
	// AlignSec is the alignment period (default 60s).
	AlignSec int
}

func (s GCloudSampler) Sample(ctx context.Context, name, region string) (Sample, error) {
	if name == "" {
		return Sample{}, fmt.Errorf("Service name required")
	}
	svcs, err := s.Client.ListServices(ctx)
	if err != nil {
		return Sample{}, err
	}
	var svc gcloud.Service
	found := false
	for _, v := range svcs {
		if v.Metadata.Name == name && (region == "" || v.Region() == region) {
			svc, found = v, true
			break
		}
	}
	if !found {
		if region != "" {
			return Sample{}, fmt.Errorf("Service not found: %s (region=%s)", name, region)
		}
		return Sample{}, fmt.Errorf("Service not found: %s", name)
	}

	window := s.WindowMin
	if window <= 0 {
		window = 5
	}
	align := s.AlignSec
	if align <= 0 {
		align = 60
	}
	h, err := s.Client.Health(ctx, svc, "", window, align)
	if err != nil {
		return Sample{}, err
	}
	return Sample{
		Service:     svc.Metadata.Name,
		Project:     s.Client.Project,
		Region:      svc.Region(),
		URL:         svc.Status.URL,
		Ready:       svc.Ready(),
		ReadyReason: svc.ReadyReason(),
		ErrorRate:   h.ErrorRate,
		Requests:    h.Requests,
		P95Ms:       h.P95Ms,
		Instances:   h.Instances,
		MaxScale:    h.MaxInstances,
		At:          time.Now(),
	}, nil
}
