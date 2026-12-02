package gcloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

// runGlobal runs a gcloud command WITHOUT a --project flag. Used for config /
// account / project-listing commands that are global to the gcloud install.
func runGlobal(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gcloud", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return out.Bytes(), fmt.Errorf("gcloud %s: %s", strings.Join(args, " "), msg)
	}
	return out.Bytes(), nil
}

func trim(b []byte) string { return strings.TrimSpace(string(b)) }

// SetProject sets the active configuration's project.
func (c Client) SetProject(ctx context.Context, project string) error {
	_, err := runGlobal(ctx, "config", "set", "project", project)
	return err
}

// Configuration is a named gcloud config (a "profile": account + project + region).
type Configuration struct {
	Name    string
	Active  bool
	Account string
	Project string
	Region  string
}

// ListConfigurations returns gcloud's named configurations.
func (c Client) ListConfigurations(ctx context.Context) ([]Configuration, error) {
	// Note: configurations are global to gcloud, so no --project flag.
	cmd := []string{"config", "configurations", "list", "--format=json"}
	out, err := runGlobal(ctx, cmd...)
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Name       string `json:"name"`
		IsActive   bool   `json:"is_active"`
		Properties struct {
			Core struct {
				Account string `json:"account"`
				Project string `json:"project"`
			} `json:"core"`
			Compute struct {
				Region string `json:"region"`
			} `json:"compute"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing configurations: %w", err)
	}
	cfgs := make([]Configuration, 0, len(raw))
	for _, r := range raw {
		cfgs = append(cfgs, Configuration{
			Name:    r.Name,
			Active:  r.IsActive,
			Account: r.Properties.Core.Account,
			Project: r.Properties.Core.Project,
			Region:  r.Properties.Compute.Region,
		})
	}
	sort.Slice(cfgs, func(i, j int) bool { return cfgs[i].Name < cfgs[j].Name })
	return cfgs, nil
}

// ActivateConfiguration switches the active gcloud configuration.
func (c Client) ActivateConfiguration(ctx context.Context, name string) error {
	_, err := runGlobal(ctx, "config", "configurations", "activate", name)
	return err
}

// Project is a GCP project.
type Project struct {
	ID     string
	Name   string
	Number string
}

// ListProjects returns the projects visible to the caller, sorted by id.
func (c Client) ListProjects(ctx context.Context) ([]Project, error) {
	out, err := runGlobal(ctx, "projects", "list", "--format=json", "--sort-by=projectId")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		ProjectID     string `json:"projectId"`
		Name          string `json:"name"`
		ProjectNumber string `json:"projectNumber"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parsing projects: %w", err)
	}
	ps := make([]Project, 0, len(raw))
	for _, r := range raw {
		ps = append(ps, Project{ID: r.ProjectID, Name: r.Name, Number: r.ProjectNumber})
	}
	return ps, nil
}

// ListServiceAccounts returns service-account emails in the project (for
// impersonation). Best-effort: returns empty on permission errors.
func (c Client) ListServiceAccounts(ctx context.Context) ([]string, error) {
	out, err := c.run(ctx, "iam", "service-accounts", "list", "--format=value(email)")
	if err != nil {
		return nil, err
	}
	var sas []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			sas = append(sas, s)
		}
	}
	sort.Strings(sas)
	return sas, nil
}

// ActiveContext returns the current account + project + active configuration name.
func (c Client) ActiveContext(ctx context.Context) (account, project, config string) {
	if b, err := runGlobal(ctx, "config", "get-value", "account"); err == nil {
		account = trim(b)
	}
	if b, err := runGlobal(ctx, "config", "get-value", "project"); err == nil {
		project = trim(b)
	}
	if b, err := runGlobal(ctx, "config", "configurations", "list",
		"--filter=is_active=true", "--format=value(name)"); err == nil {
		config = trim(b)
	}
	return
}
