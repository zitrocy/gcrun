// Package gcloud wraps the `gcloud` CLI for Cloud Run operations.
// Shelling out keeps auth simple (reuses the user's ADC / gcloud login)
// and avoids pulling in the full Google client libraries.
package gcloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Client runs gcloud commands for a fixed project (empty = use active config).
type Client struct {
	Project string
	// Impersonate, when set, runs every command as this service account
	// (--impersonate-service-account). Empty = no impersonation.
	Impersonate string
	// httpClient, when set, is used for Cloud Monitoring HTTP calls.
	// Nil uses http.DefaultClient. Tests inject a server-backed client so
	// metrics code never reaches Google.
	httpClient *http.Client
}

// execCommand runs name with args and returns stdout, stderr, and the process
// error. Tests replace it; production uses defaultExecCommand. Arguments are
// always a discrete argv — never joined into a shell command.
var execCommand = defaultExecCommand

func defaultExecCommand(ctx context.Context, name string, args ...string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err = cmd.Run()
	return out.Bytes(), errb.Bytes(), err
}

// run executes gcloud with the given args (project flag auto-appended) and
// returns stdout. On failure it returns stderr wrapped in the error.
func (c Client) run(ctx context.Context, args ...string) ([]byte, error) {
	args = c.withGlobalFlags(args...)
	out, errb, err := execCommand(ctx, "gcloud", args...)
	if err != nil {
		msg := strings.TrimSpace(string(errb))
		if msg == "" {
			msg = err.Error()
		}
		return out, fmt.Errorf("gcloud %s: %s", strings.Join(args, " "), msg)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Data model (Knative serving JSON shape returned by `gcloud run ... --format=json`)
// ---------------------------------------------------------------------------

type Service struct {
	Metadata struct {
		Name              string            `json:"name"`
		Namespace         string            `json:"namespace"`
		Labels            map[string]string `json:"labels"`
		Annotations       map[string]string `json:"annotations"`
		CreationTimestamp string            `json:"creationTimestamp"`
	} `json:"metadata"`
	Spec struct {
		Template Template        `json:"template"`
		Traffic  []TrafficTarget `json:"traffic"`
	} `json:"spec"`
	Status struct {
		URL                       string          `json:"url"`
		LatestReadyRevisionName   string          `json:"latestReadyRevisionName"`
		LatestCreatedRevisionName string          `json:"latestCreatedRevisionName"`
		Traffic                   []TrafficTarget `json:"traffic"`
		Conditions                []Condition     `json:"conditions"`
		ObservedGeneration        int             `json:"observedGeneration"`
	} `json:"status"`
}

type Template struct {
	Metadata struct {
		Name        string            `json:"name"`
		Labels      map[string]string `json:"labels"`
		Annotations map[string]string `json:"annotations"`
	} `json:"metadata"`
	Spec struct {
		Containers           []Container `json:"containers"`
		ContainerConcurrency int         `json:"containerConcurrency"`
		TimeoutSeconds       int         `json:"timeoutSeconds"`
		ServiceAccountName   string      `json:"serviceAccountName"`
	} `json:"spec"`
}

type Container struct {
	Image     string   `json:"image"`
	Env       []EnvVar `json:"env"`
	Resources struct {
		Limits map[string]string `json:"limits"`
	} `json:"resources"`
	Ports []struct {
		Name          string `json:"name"`
		ContainerPort int    `json:"containerPort"`
	} `json:"ports"`
}

type EnvVar struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	ValueFrom *struct {
		SecretKeyRef *struct {
			Name string `json:"name"`
			Key  string `json:"key"`
		} `json:"secretKeyRef"`
	} `json:"valueFrom"`
}

type TrafficTarget struct {
	RevisionName   string `json:"revisionName"`
	Percent        int    `json:"percent"`
	LatestRevision bool   `json:"latestRevision"`
	Tag            string `json:"tag"`
}

type Condition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	Message            string `json:"message"`
	LastTransitionTime string `json:"lastTransitionTime"`
}

// ---- Service convenience accessors ----------------------------------------

func (s Service) Region() string {
	if r := s.Metadata.Labels["cloud.googleapis.com/location"]; r != "" {
		return r
	}
	return s.Template().Metadata.Labels["cloud.googleapis.com/location"]
}

func (s Service) Template() Template { return s.Spec.Template }

func (s Service) Container() Container {
	if len(s.Spec.Template.Spec.Containers) > 0 {
		return s.Spec.Template.Spec.Containers[0]
	}
	return Container{}
}

func (s Service) Image() string { return s.Container().Image }

func (s Service) CPU() string {
	if v := s.Container().Resources.Limits["cpu"]; v != "" {
		return v
	}
	return "?"
}

func (s Service) Memory() string {
	if v := s.Container().Resources.Limits["memory"]; v != "" {
		return v
	}
	return "?"
}

func (s Service) MinScale() string { return s.scaleAnnotation("autoscaling.knative.dev/minScale", "0") }
func (s Service) MaxScale() string {
	return s.scaleAnnotation("autoscaling.knative.dev/maxScale", "—")
}

func (s Service) scaleAnnotation(key, def string) string {
	if v := s.Spec.Template.Metadata.Annotations[key]; v != "" {
		return v
	}
	return def
}

func (s Service) Ready() bool {
	for _, c := range s.Status.Conditions {
		if c.Type == "Ready" {
			return c.Status == "True"
		}
	}
	return false
}

// ReadyReason returns a short status string, including the failure reason when not ready.
func (s Service) ReadyReason() string {
	for _, c := range s.Status.Conditions {
		if c.Type == "Ready" {
			if c.Status == "True" {
				return "Ready"
			}
			if c.Reason != "" {
				return c.Reason
			}
			return c.Status
		}
	}
	return "Unknown"
}

func (s Service) Created() time.Time {
	t, _ := time.Parse(time.RFC3339, s.Metadata.CreationTimestamp)
	return t
}

// ---------------------------------------------------------------------------
// Operations
// ---------------------------------------------------------------------------

// ListServices returns all Cloud Run services across regions, sorted by name.
func (c Client) ListServices(ctx context.Context) ([]Service, error) {
	out, err := c.run(ctx, "run", "services", "list", "--format=json")
	if err != nil {
		return nil, err
	}
	var svcs []Service
	if err := json.Unmarshal(out, &svcs); err != nil {
		return nil, fmt.Errorf("parsing services: %w", err)
	}
	sort.Slice(svcs, func(i, j int) bool {
		return svcs[i].Metadata.Name < svcs[j].Metadata.Name
	})
	return svcs, nil
}

// DescribeYAML returns the raw YAML of a service (as the console "View YAML" shows).
func (c Client) DescribeYAML(ctx context.Context, name, region string) (string, error) {
	out, err := c.run(ctx, "run", "services", "describe", name, "--region", region, "--format=yaml")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// Revision is a lightweight view of a Cloud Run revision. The JSON tags are the
// wire shape of the bridge's /api/service/{name}/revisions endpoint.
type Revision struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Ready   bool      `json:"ready"`
	Reason  string    `json:"reason,omitempty"`
	Percent int       `json:"percent"` // traffic percent (filled from the parent service)
	Image   string    `json:"image,omitempty"`
	CPU     string    `json:"cpu,omitempty"`
	Memory  string    `json:"memory,omitempty"`
}

// ListRevisions returns revisions for a service, newest first, with traffic
// percentages overlaid from the service's status.
func (c Client) ListRevisions(ctx context.Context, svc Service) ([]Revision, error) {
	out, err := c.run(ctx, "run", "revisions", "list",
		"--service", svc.Metadata.Name, "--region", svc.Region(), "--format=json")
	if err != nil {
		return nil, err
	}
	var raw []Service // revisions share enough of the shape to reuse Container/conditions
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing revisions: %w", err)
	}

	pct := map[string]int{}
	for _, t := range svc.Status.Traffic {
		pct[t.RevisionName] += t.Percent
	}

	revs := make([]Revision, 0, len(raw))
	for _, r := range raw {
		rev := Revision{
			Name:    r.Metadata.Name,
			Created: r.Created(),
			Ready:   r.Ready(),
			Reason:  r.ReadyReason(),
			Percent: pct[r.Metadata.Name],
			Image:   r.Container().Image,
			CPU:     r.Container().Resources.Limits["cpu"],
			Memory:  r.Container().Resources.Limits["memory"],
		}
		revs = append(revs, rev)
	}
	sort.Slice(revs, func(i, j int) bool { return revs[i].Created.After(revs[j].Created) })
	return revs, nil
}

// ---------------------------------------------------------------------------
// Logs
// ---------------------------------------------------------------------------

type LogEntry struct {
	Timestamp time.Time
	Severity  string
	Message   string
}

type loggingEntry struct {
	Timestamp   time.Time      `json:"timestamp"`
	Severity    string         `json:"severity"`
	TextPayload string         `json:"textPayload"`
	JSONPayload map[string]any `json:"jsonPayload"`
	HTTPRequest *struct {
		RequestMethod string `json:"requestMethod"`
		RequestURL    string `json:"requestUrl"`
		Status        int    `json:"status"`
		Latency       string `json:"latency"`
	} `json:"httpRequest"`
}

func (e loggingEntry) message() string {
	if e.TextPayload != "" {
		return e.TextPayload
	}
	if e.HTTPRequest != nil {
		h := e.HTTPRequest
		return strings.TrimSpace(fmt.Sprintf("%s %d %s %s", h.RequestMethod, h.Status, h.RequestURL, h.Latency))
	}
	if e.JSONPayload != nil {
		if m, ok := e.JSONPayload["message"].(string); ok && m != "" {
			return m
		}
		if b, err := json.Marshal(e.JSONPayload); err == nil {
			return string(b)
		}
	}
	return ""
}

// ReadLogs fetches log entries for a service's revisions in ascending time
// order. If since is non-zero, only newer entries are returned (used for
// incremental tailing).
func (c Client) ReadLogs(ctx context.Context, svc Service, since time.Time, limit int) ([]LogEntry, error) {
	filter := fmt.Sprintf(
		`resource.type="cloud_run_revision" AND resource.labels.service_name="%s" AND resource.labels.location="%s"`,
		svc.Metadata.Name, svc.Region())
	if !since.IsZero() {
		filter += fmt.Sprintf(` AND timestamp>"%s"`, since.UTC().Format(time.RFC3339Nano))
	}

	args := []string{"logging", "read", filter,
		"--format=json", "--order=desc", "--limit", strconv.Itoa(limit)}
	out, err := c.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	var raw []loggingEntry
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing logs: %w", err)
	}

	entries := make([]LogEntry, 0, len(raw))
	for _, r := range raw {
		msg := r.message()
		if msg == "" {
			continue
		}
		entries = append(entries, LogEntry{
			Timestamp: r.Timestamp,
			Severity:  r.Severity,
			Message:   msg,
		})
	}
	// gcloud returned newest-first; flip to chronological for display.
	sort.Slice(entries, func(i, j int) bool { return entries[i].Timestamp.Before(entries[j].Timestamp) })
	return entries, nil
}

// ---------------------------------------------------------------------------
// Mutating actions (deploy / traffic / rollback)
// ---------------------------------------------------------------------------

// MigrateTraffic sends 100% of traffic to a specific revision (rollback) or to
// LATEST when revision == "LATEST".
func (c Client) MigrateTraffic(ctx context.Context, svc Service, target string) (string, error) {
	out, err := c.run(ctx, "run", "services", "update-traffic", svc.Metadata.Name,
		"--region", svc.Region(), "--to-revisions", target+"=100")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// MigrateTrafficLatest routes 100% of traffic to the latest revision.
func (c Client) MigrateTrafficLatest(ctx context.Context, svc Service) (string, error) {
	out, err := c.run(ctx, "run", "services", "update-traffic", svc.Metadata.Name,
		"--region", svc.Region(), "--to-latest")
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// VPCNetwork returns the Direct VPC network the service is attached to, parsed
// from the run.googleapis.com/network-interfaces annotation. Empty if none.
func (s Service) VPCNetwork() string {
	raw := s.Spec.Template.Metadata.Annotations["run.googleapis.com/network-interfaces"]
	if raw == "" {
		return ""
	}
	var nis []struct {
		Network string `json:"network"`
	}
	if err := json.Unmarshal([]byte(raw), &nis); err != nil {
		return ""
	}
	if len(nis) > 0 {
		return nis[0].Network
	}
	return ""
}

// Ingress returns the service ingress setting (e.g. "internal-and-cloud-load-balancing").
func (s Service) Ingress() string {
	if v := s.Metadata.Annotations["run.googleapis.com/ingress"]; v != "" {
		return v
	}
	return "all"
}

// InternalOnly reports whether the service is unreachable from the public
// internet (so a bastion/VPC path is required to hit it).
func (s Service) InternalOnly() bool {
	return strings.HasPrefix(s.Ingress(), "internal")
}

// ---------------------------------------------------------------------------
// Compute instances (bastion / proxy hosts)
// ---------------------------------------------------------------------------

type Instance struct {
	Name       string
	Zone       string
	Network    string
	InternalIP string
	ExternalIP string
	Status     string
}

// ListInstances returns Compute Engine instances in the project. If network is
// non-empty, only instances on that VPC network are returned.
func (c Client) ListInstances(ctx context.Context, network string) ([]Instance, error) {
	out, err := c.run(ctx, "compute", "instances", "list", "--format=json")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name              string `json:"name"`
		Zone              string `json:"zone"`
		Status            string `json:"status"`
		NetworkInterfaces []struct {
			Network       string `json:"network"`
			NetworkIP     string `json:"networkIP"`
			AccessConfigs []struct {
				NatIP string `json:"natIP"`
			} `json:"accessConfigs"`
		} `json:"networkInterfaces"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing instances: %w", err)
	}

	var insts []Instance
	for _, r := range raw {
		net, ip, ext := "", "", ""
		if len(r.NetworkInterfaces) > 0 {
			ni := r.NetworkInterfaces[0]
			net = basename(ni.Network)
			ip = ni.NetworkIP
			if len(ni.AccessConfigs) > 0 {
				ext = ni.AccessConfigs[0].NatIP
			}
		}
		if network != "" && net != network {
			continue
		}
		insts = append(insts, Instance{
			Name:       r.Name,
			Zone:       basename(r.Zone),
			Network:    net,
			InternalIP: ip,
			ExternalIP: ext,
			Status:     r.Status,
		})
	}
	sort.Slice(insts, func(i, j int) bool { return insts[i].Name < insts[j].Name })
	return insts, nil
}

// basename returns the last path segment of a GCE self-link / URL.
func basename(s string) string {
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// ActiveProject returns the project id from gcloud config (used when no -p flag).
func ActiveProject(ctx context.Context) string {
	out, _, err := execCommand(ctx, "gcloud", "config", "get-value", "project")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
