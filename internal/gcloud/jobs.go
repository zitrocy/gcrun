package gcloud

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Cloud Run Jobs (separate from services). Uses the run.googleapis.com
// Execution API shape returned by `gcloud run jobs ...`.

type Job struct {
	Metadata struct {
		Name              string            `json:"name"`
		Labels            map[string]string `json:"labels"`
		CreationTimestamp string            `json:"creationTimestamp"`
	} `json:"metadata"`
	Spec struct {
		Template struct {
			Spec struct {
				Template struct {
					Spec struct {
						Containers     []Container `json:"containers"`
						TaskCount      int         `json:"taskCount"`
						Parallelism    int         `json:"parallelism"`
						MaxRetries     int         `json:"maxRetries"`
						TimeoutSeconds string      `json:"timeoutSeconds"`
					} `json:"spec"`
				} `json:"template"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status struct {
		ExecutionCount         int `json:"executionCount"`
		LatestCreatedExecution struct {
			Name              string `json:"name"`
			CreationTimestamp string `json:"creationTimestamp"`
		} `json:"latestCreatedExecution"`
		Conditions []Condition `json:"conditions"`
	} `json:"status"`
}

func (j Job) Region() string { return j.Metadata.Labels["cloud.googleapis.com/location"] }

func (j Job) Image() string {
	cs := j.Spec.Template.Spec.Template.Spec.Containers
	if len(cs) > 0 {
		return cs[0].Image
	}
	return ""
}

func (j Job) TaskCount() int { return j.Spec.Template.Spec.Template.Spec.TaskCount }

func (j Job) LastStatus() string {
	for _, c := range j.Status.Conditions {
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
	if j.Status.ExecutionCount == 0 {
		return "Not run"
	}
	return "—"
}

// ListJobs returns Cloud Run jobs across regions, sorted by name.
func (c Client) ListJobs(ctx context.Context) ([]Job, error) {
	out, err := c.run(ctx, "run", "jobs", "list", "--format=json")
	if err != nil {
		return nil, err
	}
	var jobs []Job
	if err := json.Unmarshal(out, &jobs); err != nil {
		return nil, fmt.Errorf("parsing jobs: %w", err)
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Metadata.Name < jobs[j].Metadata.Name })
	return jobs, nil
}

type Execution struct {
	Metadata struct {
		Name              string `json:"name"`
		CreationTimestamp string `json:"creationTimestamp"`
	} `json:"metadata"`
	Spec struct {
		TaskCount int `json:"taskCount"`
	} `json:"spec"`
	Status struct {
		SucceededCount int         `json:"succeededCount"`
		FailedCount    int         `json:"failedCount"`
		RunningCount   int         `json:"runningCount"`
		CompletionTime string      `json:"completionTime"`
		Conditions     []Condition `json:"conditions"`
	} `json:"status"`
}

func (e Execution) State() string {
	for _, c := range e.Status.Conditions {
		if c.Type == "Completed" {
			switch c.Status {
			case "True":
				return "Success"
			case "False":
				if c.Reason != "" {
					return "failed:" + c.Reason
				}
				return "Failed"
			default:
				return "Running"
			}
		}
	}
	if e.Status.RunningCount > 0 {
		return "Running"
	}
	return "—"
}

func (e Execution) Created() time.Time {
	t, _ := time.Parse(time.RFC3339, e.Metadata.CreationTimestamp)
	return t
}

// ListExecutions returns executions for a job, newest first.
func (c Client) ListExecutions(ctx context.Context, jobName, region string) ([]Execution, error) {
	out, err := c.run(ctx, "run", "jobs", "executions", "list",
		"--job", jobName, "--region", region, "--format=json")
	if err != nil {
		return nil, err
	}
	var execs []Execution
	if err := json.Unmarshal(out, &execs); err != nil {
		return nil, fmt.Errorf("parsing executions: %w", err)
	}
	sort.Slice(execs, func(i, j int) bool { return execs[i].Created().After(execs[j].Created()) })
	return execs, nil
}

// ExecuteJob triggers a new execution (returns immediately, does not wait).
func (c Client) ExecuteJob(ctx context.Context, jobName, region string) (string, error) {
	out, err := c.run(ctx, "run", "jobs", "execute", jobName, "--region", region)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
