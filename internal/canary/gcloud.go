package canary

import (
	"context"
	"fmt"
	"time"

	"github.com/zitrocy/gcrun/internal/gcloud"
)

// GCloudController is the production Controller: it shells out to gcloud.
type GCloudController struct {
	Client gcloud.Client
}

func (g GCloudController) Snapshot(ctx context.Context, name, region string) (gcloud.Service, error) {
	svcs, err := g.Client.ListServices(ctx)
	if err != nil {
		return gcloud.Service{}, err
	}
	for _, svc := range svcs {
		if svc.Metadata.Name != name {
			continue
		}
		if region != "" && svc.Region() != region {
			continue
		}
		return svc, nil
	}
	if region != "" {
		return gcloud.Service{}, fmt.Errorf("Service not found: %s (region=%s)", name, region)
	}
	return gcloud.Service{}, fmt.Errorf("Service not found: %s", name)
}

func (g GCloudController) SetSplit(ctx context.Context, svc gcloud.Service, split map[string]int) (string, error) {
	return g.Client.UpdateTrafficSplit(ctx, svc.Metadata.Name, svc.Region(), split)
}

func (g GCloudController) PreviewSplit(svc gcloud.Service, split map[string]int) string {
	return g.Client.TrafficSplitPreview(svc.Metadata.Name, svc.Region(), split)
}

func (g GCloudController) Rollback(ctx context.Context, svc gcloud.Service, revision string) (string, error) {
	return g.Client.MigrateTraffic(ctx, svc, revision)
}

func (g GCloudController) WaitReady(ctx context.Context, svc gcloud.Service, revision string, timeout time.Duration) error {
	return g.Client.WaitRevisionReady(ctx, svc, revision, timeout)
}

// GCloudProber is the production Prober backed by Cloud Monitoring.
type GCloudProber struct {
	Client gcloud.Client
}

func (p GCloudProber) Health(ctx context.Context, svc gcloud.Service, revision string, windowMin, alignSec int) (gcloud.Health, error) {
	return p.Client.Health(ctx, svc, revision, windowMin, alignSec)
}
