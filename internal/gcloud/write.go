package gcloud

import (
	"context"
	"fmt"
	"strings"
)

// Mutating operations. Each maps to a `gcloud run services update` that creates
// a new revision. The UI shows the exact command and requires confirmation.

// UpdateScale sets min/max instances.
func (c Client) UpdateScale(ctx context.Context, name, region string, min, max int) (string, error) {
	out, err := c.run(ctx, "run", "services", "update", name, "--region", region,
		"--min-instances", fmt.Sprintf("%d", min),
		"--max-instances", fmt.Sprintf("%d", max))
	return string(out), err
}

// SetEnvVars applies one or more KEY=VALUE pairs (comma-separated allowed).
func (c Client) SetEnvVars(ctx context.Context, name, region, kvs string) (string, error) {
	out, err := c.run(ctx, "run", "services", "update", name, "--region", region,
		"--update-env-vars", kvs)
	return string(out), err
}

// SetImage deploys a new revision with the given container image.
func (c Client) SetImage(ctx context.Context, name, region, image string) (string, error) {
	out, err := c.run(ctx, "run", "services", "update", name, "--region", region,
		"--image", image)
	return string(out), err
}

// UpdateTrafficSplit applies a revision -> percent split in one call, e.g.
// {"api-00012-x": 10, "api-00011-y": 90}. It is what canary steps use.
func (c Client) UpdateTrafficSplit(ctx context.Context, name, region string, split map[string]int) (string, error) {
	out, err := c.run(ctx, "run", "services", "update-traffic", name, "--region", region,
		"--to-revisions", SplitString(split))
	return string(out), err
}

// TrafficSplitPreview returns the exact update-traffic command for a split.
func (c Client) TrafficSplitPreview(name, region string, split map[string]int) string {
	return c.argsPreview("run", "services", "update-traffic", name, "--region", region,
		"--to-revisions", SplitString(split))
}

// argsPreview renders a command roughly as it will run (for the confirm dialog),
// including the auto-appended project / impersonation flags.
func (c Client) argsPreview(core ...string) string {
	all := append([]string{"gcloud"}, core...)
	if c.Project != "" {
		all = append(all, "--project", c.Project)
	}
	if c.Impersonate != "" {
		all = append(all, "--impersonate-service-account", c.Impersonate)
	}
	return strings.Join(all, " ")
}

// ScalePreview / EnvPreview / ImagePreview return the command string shown to the user.
func (c Client) ScalePreview(name, region string, min, max int) string {
	return c.argsPreview("run", "services", "update", name, "--region", region,
		"--min-instances", fmt.Sprintf("%d", min), "--max-instances", fmt.Sprintf("%d", max))
}
func (c Client) EnvPreview(name, region, kvs string) string {
	return c.argsPreview("run", "services", "update", name, "--region", region, "--update-env-vars", kvs)
}
func (c Client) ImagePreview(name, region, image string) string {
	return c.argsPreview("run", "services", "update", name, "--region", region, "--image", image)
}
