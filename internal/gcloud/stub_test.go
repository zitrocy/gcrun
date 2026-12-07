package gcloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStubbedReadsAndWrites(t *testing.T) {
	calls := installExec(t, func(_ context.Context, name string, args []string) ([]byte, []byte, error) {
		if name != "gcloud" {
			return nil, []byte("nope"), errors.New("unexpected")
		}
		switch {
		case prefix(args, "run", "services", "list"):
			return []byte(servicesJSON), nil, nil
		case prefix(args, "run", "services", "describe"):
			return []byte("kind: Service\nmetadata:\n  name: api\n"), nil, nil
		case prefix(args, "run", "revisions", "list"):
			return []byte(revisionsJSON), nil, nil
		case prefix(args, "logging", "read"):
			return []byte(logsJSON), nil, nil
		case prefix(args, "run", "services", "update-traffic"), prefix(args, "run", "services", "update"):
			return []byte("updated\n"), nil, nil
		case prefix(args, "compute", "instances", "list"):
			return []byte(instancesJSON), nil, nil
		case prefix(args, "compute", "forwarding-rules", "list"):
			return []byte(forwardingJSON), nil, nil
		case prefix(args, "compute", "target-https-proxies", "describe"):
			return []byte("https://www.googleapis.com/compute/v1/projects/p/regions/asia-northeast3/urlMaps/api-map\n"), nil, nil
		case prefix(args, "compute", "target-http-proxies", "describe"):
			return []byte("projects/p/regions/asia-northeast3/urlMaps/http-map\n"), nil, nil
		case prefix(args, "compute", "url-maps", "describe"):
			if contains(args, "http-map") {
				return []byte(`{"hostRules":[{"hosts":["http.internal"],"pathMatcher":"pm"}],"pathMatchers":[{"name":"pm","defaultService":"backendServices/other-internal-backend"}]}`), nil, nil
			}
			return []byte(`{"hostRules":[{"hosts":["api.internal"],"pathMatcher":"pm"}],"pathMatchers":[{"name":"pm","defaultService":"https://example/backendServices/api-internal-backend"}]}`), nil, nil
		case prefix(args, "memorystore", "instances", "list"):
			return []byte(redisJSON), nil, nil
		case prefix(args, "managed-kafka", "clusters", "list"):
			return []byte("\nprojects/p/locations/asia-northeast3/clusters/orders\n"), nil, nil
		case prefix(args, "compute", "ssh"):
			return []byte("OK|Internal LB 10.1.0.9\nFAIL|Redis 10.3.0.1:6379\nHTTP|LB→api.internal|200\nignored\n"), nil, nil
		case prefix(args, "run", "jobs", "list"):
			return []byte(jobsJSON), nil, nil
		case prefix(args, "run", "jobs", "executions", "list"):
			return []byte(executionsJSON), nil, nil
		case prefix(args, "run", "jobs", "execute"):
			return []byte("started\n"), nil, nil
		case prefix(args, "config", "set"):
			return nil, nil, nil
		case prefix(args, "config", "configurations", "activate"):
			return nil, nil, nil
		case prefix(args, "config", "configurations", "list"):
			if contains(args, "value(name)") {
				return []byte("work\n"), nil, nil
			}
			return []byte(configsJSON), nil, nil
		case prefix(args, "projects", "list"):
			return []byte(`[{"projectId":"b","name":"B","projectNumber":"2"},{"projectId":"a","name":"A","projectNumber":"1"}]`), nil, nil
		case prefix(args, "iam", "service-accounts", "list"):
			return []byte("  \nsa-b@p.iam.gserviceaccount.com\nsa-a@p.iam.gserviceaccount.com\n"), nil, nil
		case prefix(args, "config", "get-value", "account"):
			return []byte("me@example.com\n"), nil, nil
		case prefix(args, "config", "get-value", "project"):
			return []byte("demo\n"), nil, nil
		case prefix(args, "auth", "print-access-token"):
			return []byte("ya29.token\n"), nil, nil
		default:
			return nil, []byte("unhandled " + strings.Join(args, " ")), errors.New("unhandled")
		}
	})

	ctx := context.Background()
	c := Client{Project: "demo", Impersonate: "actor@p.iam.gserviceaccount.com"}

	svcs, err := c.ListServices(ctx)
	if err != nil || len(svcs) != 2 || svcs[0].Metadata.Name != "api" {
		t.Fatalf("services: %v %v", svcs, err)
	}
	svc := svcs[0]
	if svc.Region() != "asia-northeast3" || svc.Image() != "example.dev/api:v1" || svc.CPU() != "1" || svc.Memory() != "512Mi" {
		t.Fatalf("accessors: region=%s image=%s cpu=%s mem=%s", svc.Region(), svc.Image(), svc.CPU(), svc.Memory())
	}
	if svc.MinScale() != "1" || svc.MaxScale() != "8" || !svc.Ready() || svc.ReadyReason() != "Ready" {
		t.Fatalf("scale/ready: min=%s max=%s ready=%v reason=%s", svc.MinScale(), svc.MaxScale(), svc.Ready(), svc.ReadyReason())
	}
	if svc.VPCNetwork() != "vpc" || svc.Ingress() != "internal" || !svc.InternalOnly() {
		t.Fatalf("net: vpc=%s ingress=%s internal=%v", svc.VPCNetwork(), svc.Ingress(), svc.InternalOnly())
	}
	if svc.Created().IsZero() {
		t.Fatal("created timestamp not parsed")
	}
	if yaml, err := c.DescribeYAML(ctx, "api", "asia-northeast3"); err != nil || !strings.Contains(yaml, "kind: Service") {
		t.Fatalf("yaml: %q %v", yaml, err)
	}

	revs, err := c.ListRevisions(ctx, svc)
	if err != nil || len(revs) != 2 || revs[0].Name != "api-00002" || revs[0].Percent != 80 || !revs[0].Ready {
		t.Fatalf("revisions: %+v %v", revs, err)
	}
	logs, err := c.ReadLogs(ctx, svc, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), 20)
	if err != nil || len(logs) != 4 {
		t.Fatalf("logs: %+v %v", logs, err)
	}
	if logs[0].Message != "booted" || !strings.Contains(logs[1].Message, "GET 200") || logs[2].Message != "from-json" || !strings.Contains(logs[3].Message, "other") {
		t.Fatalf("log messages: %+v", logs)
	}

	if out, err := c.MigrateTraffic(ctx, svc, "api-00001"); err != nil || !strings.Contains(out, "updated") {
		t.Fatalf("migrate: %q %v", out, err)
	}
	if _, err := c.MigrateTrafficLatest(ctx, svc); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateTrafficSplit(ctx, "api", "asia-northeast3", map[string]int{"api-00002": 10, "api-00001": 90}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateScale(ctx, "api", "asia-northeast3", 1, 4); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetEnvVars(ctx, "api", "asia-northeast3", "A=B"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.SetImage(ctx, "api", "asia-northeast3", "example.dev/api:v2"); err != nil {
		t.Fatal(err)
	}

	insts, err := c.ListInstances(ctx, "vpc")
	if err != nil || len(insts) != 3 || insts[0].Name != "devops-bastion" || insts[0].ExternalIP != "203.0.113.5" || insts[0].Zone != "asia-northeast3-a" {
		t.Fatalf("instances: %+v %v", insts, err)
	}

	route, err := c.FindInternalRoute(ctx, svc)
	if err != nil || route.Host != "api.internal" || route.LBIP != "10.1.0.9" {
		t.Fatalf("route: %+v %v", route, err)
	}
	httpOnly := svc
	httpOnly.Metadata.Name = "other"
	if route, err = c.FindInternalRoute(ctx, httpOnly); err != nil || route.Host != "http.internal" || route.LBIP != "10.1.0.5" {
		t.Fatalf("http proxy route: %+v %v", route, err)
	}

	topo, err := c.BuildTopology(ctx, svc)
	if err != nil || topo.VPC != "vpc" || len(topo.Bastions) != 1 || topo.Bastions[0].Name != "devops-bastion" {
		t.Fatalf("topology bastions: %+v %v", topo, err)
	}
	kinds := map[string]bool{}
	for _, ep := range topo.Endpoints {
		kinds[ep.Kind] = true
	}
	for _, k := range []string{"Internal LB", "Cloud SQL", "Redis", "Kafka", "ELK", "Other"} {
		if !kinds[k] {
			t.Fatalf("missing endpoint kind %s in %+v", k, topo.Endpoints)
		}
	}

	probes, err := c.BastionProbes(ctx, insts[0], topo)
	if err != nil || len(probes) != 3 || !probes[0].OK || probes[1].OK || probes[2].Detail != "HTTP 200" {
		t.Fatalf("probes: %+v %v", probes, err)
	}

	jobs, err := c.ListJobs(ctx)
	if err != nil || len(jobs) != 1 || jobs[0].Image() == "" || jobs[0].TaskCount() != 2 || jobs[0].LastStatus() != "Ready" || jobs[0].Region() != "asia-northeast3" {
		t.Fatalf("jobs: %+v %v", jobs, err)
	}
	execs, err := c.ListExecutions(ctx, "nightly", "asia-northeast3")
	if err != nil || len(execs) != 3 || execs[0].State() != "Running" {
		t.Fatalf("executions: %+v %v", execs, err)
	}
	if _, err := c.ExecuteJob(ctx, "nightly", "asia-northeast3"); err != nil {
		t.Fatal(err)
	}

	if err := c.SetProject(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := c.ActivateConfiguration(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	cfgs, err := c.ListConfigurations(ctx)
	if err != nil || len(cfgs) != 2 || cfgs[0].Name != "default" || !cfgs[1].Active || cfgs[1].Project != "demo" {
		t.Fatalf("configs: %+v %v", cfgs, err)
	}
	projects, err := c.ListProjects(ctx)
	if err != nil || len(projects) != 2 || projects[0].ID != "b" {
		t.Fatalf("projects: %+v %v", projects, err)
	}
	sas, err := c.ListServiceAccounts(ctx)
	if err != nil || len(sas) != 2 || sas[0] != "sa-a@p.iam.gserviceaccount.com" {
		t.Fatalf("sas: %v %v", sas, err)
	}
	acct, proj, cfg := c.ActiveContext(ctx)
	if acct != "me@example.com" || proj != "demo" || cfg != "work" {
		t.Fatalf("context: %s %s %s", acct, proj, cfg)
	}
	if got := ActiveProject(ctx); got != "demo" {
		t.Fatalf("active project %q", got)
	}

	srv := monitoringServer(t)
	defer srv.Close()
	c.httpClient = srv.Client()
	// The test server's client speaks to srv.URL, but queryTimeSeries builds an
	// absolute monitoring.googleapis.com URL. Swap the host via a redirecting
	// transport installed on the client.
	c.httpClient.Transport = rewriteTransport{base: srv.Client().Transport, host: srv.URL}

	h, err := c.Health(ctx, svc, "api-00002", 5, 60)
	if err != nil {
		t.Fatal(err)
	}
	if h.Requests == 0 || h.Errors == 0 || h.ErrorRate <= 0 || h.P95Ms == 0 || h.Instances == 0 || h.NoData {
		t.Fatalf("health: %+v", h)
	}
	rm, err := c.FetchRunMetrics(ctx, svc, 15, 60)
	if err != nil || len(rm.P95) == 0 || len(rm.ReqByClass) == 0 || rm.WindowMin != 15 {
		t.Fatalf("metrics: %+v %v", rm, err)
	}
	if SeriesMax(rm.P95) <= 0 || SumLast(rm.ReqByClass) <= 0 || Last(nil) != 0 || len(SortedClasses(rm.ReqByClass)) == 0 {
		t.Fatalf("series helpers: %+v", rm)
	}

	if err := c.WaitRevisionReady(ctx, svc, "api-00002", time.Second); err != nil {
		t.Fatal(err)
	}
	if err := c.WaitRevisionReady(ctx, svc, "api-00001", time.Second); err == nil || !strings.Contains(err.Error(), "ImagePull") {
		t.Fatalf("expected failed revision, got %v", err)
	}
	if err := c.WaitRevisionReady(ctx, svc, "missing", time.Nanosecond); err == nil {
		t.Fatal("missing revision should time out")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := c.WaitRevisionReady(cancelCtx, svc, "missing", time.Hour); err == nil {
		t.Fatal("cancelled context should surface")
	}

	if len(*calls) == 0 {
		t.Fatal("stub recorded no calls")
	}
	for _, call := range *calls {
		if !contains(call.args, "--project") && !contains(call.args, "configurations") && !contains(call.args, "projects") && !contains(call.args, "get-value") && !contains(call.args, "print-access-token") && !contains(call.args, "config") {
			// project flag is appended for Client.run, not for runGlobal / token.
			continue
		}
	}
}

func TestCommandFailuresAndBadJSON(t *testing.T) {
	installExec(t, func(_ context.Context, _ string, args []string) ([]byte, []byte, error) {
		if prefix(args, "run", "services", "list") {
			return []byte("{"), []byte("denied by iam"), errors.New("exit status 1")
		}
		if prefix(args, "run", "jobs", "list") {
			return []byte("not-json"), nil, nil
		}
		if prefix(args, "config", "get-value") || prefix(args, "config", "configurations", "list") {
			return nil, []byte("unset"), errors.New("exit")
		}
		if prefix(args, "auth", "print-access-token") {
			return nil, []byte("no token"), errors.New("exit")
		}
		return []byte("[]"), nil, nil
	})
	ctx := context.Background()
	c := Client{Project: "demo"}
	if _, err := c.ListServices(ctx); err == nil || !strings.Contains(err.Error(), "denied by iam") {
		t.Fatalf("expected stderr in error, got %v", err)
	}
	if _, err := c.ListJobs(ctx); err == nil || !strings.Contains(err.Error(), "parsing jobs") {
		t.Fatalf("bad jobs json: %v", err)
	}
	if got := ActiveProject(ctx); got != "" {
		t.Fatalf("active project on failure: %q", got)
	}
	if _, err := c.Health(ctx, svcNamed("api", "r"), "", 0, 0); err == nil {
		t.Fatal("token failure should surface")
	}
	acct, proj, cfg := c.ActiveContext(ctx)
	if acct != "" || proj != "" || cfg != "" {
		t.Fatalf("active context should be empty on failure: %s %s %s", acct, proj, cfg)
	}
}

func TestServiceAndJobEdgeCases(t *testing.T) {
	var s Service
	if s.Region() != "" || s.CPU() != "?" || s.Memory() != "?" || s.MinScale() != "0" || s.MaxScale() != "—" {
		t.Fatalf("defaults: %+v cpu=%s mem=%s", s, s.CPU(), s.Memory())
	}
	if s.Ready() || s.ReadyReason() != "Unknown" || s.Ingress() != "all" || s.InternalOnly() || s.VPCNetwork() != "" || !s.Created().IsZero() {
		t.Fatal("empty service accessors")
	}
	s.Metadata.Annotations = map[string]string{"run.googleapis.com/ingress": "all"}
	s.Spec.Template.Metadata.Labels = map[string]string{"cloud.googleapis.com/location": "us-central1"}
	s.Spec.Template.Metadata.Annotations = map[string]string{"run.googleapis.com/network-interfaces": "not-json"}
	s.Status.Conditions = []Condition{{Type: "Ready", Status: "False", Reason: "", Message: "x"}}
	if s.Region() != "us-central1" || s.VPCNetwork() != "" || s.ReadyReason() != "False" || s.InternalOnly() {
		t.Fatalf("fallbacks: region=%s vpc=%q reason=%s", s.Region(), s.VPCNetwork(), s.ReadyReason())
	}
	s.Status.Conditions = []Condition{{Type: "Ready", Status: "False", Reason: "RevisionFailed"}}
	if s.ReadyReason() != "RevisionFailed" {
		t.Fatal(s.ReadyReason())
	}
	s.Spec.Template.Metadata.Annotations["run.googleapis.com/network-interfaces"] = `[{"network":""}]`
	if s.VPCNetwork() != "" {
		t.Fatal("empty network")
	}

	var j Job
	if j.Image() != "" || j.LastStatus() != "Not run" || j.Region() != "" {
		t.Fatalf("empty job: %s %s", j.Image(), j.LastStatus())
	}
	j.Status.ExecutionCount = 3
	j.Status.Conditions = []Condition{{Type: "Ready", Status: "False"}}
	if j.LastStatus() != "False" {
		t.Fatal(j.LastStatus())
	}
	j.Status.Conditions = nil
	if j.LastStatus() != "—" {
		t.Fatal(j.LastStatus())
	}

	var e Execution
	if e.State() != "—" || !e.Created().IsZero() {
		t.Fatal("empty execution")
	}
	e.Status.RunningCount = 1
	if e.State() != "Running" {
		t.Fatal(e.State())
	}
	e.Status.Conditions = []Condition{{Type: "Completed", Status: "True"}}
	if e.State() != "Success" {
		t.Fatal(e.State())
	}
	e.Status.Conditions = []Condition{{Type: "Completed", Status: "False", Reason: "DeadlineExceeded"}}
	if e.State() != "failed:DeadlineExceeded" {
		t.Fatal(e.State())
	}
	e.Status.Conditions = []Condition{{Type: "Completed", Status: "False"}}
	if e.State() != "Failed" {
		t.Fatal(e.State())
	}
	e.Status.Conditions = []Condition{{Type: "Completed", Status: "Unknown"}}
	if e.State() != "Running" {
		t.Fatal(e.State())
	}

	if basename("a/b/c") != "c" || basename("plain") != "plain" {
		t.Fatal("basename")
	}
	if urlHost("https://api.example.run.app/x") != "api.example.run.app" || urlHost("") != "" {
		t.Fatal("urlHost")
	}

	cases := []struct {
		name string
		kind string
		port int
		ok   bool
	}{
		{"private-internal-lb", "Internal LB", 443, true},
		{"app-db-psc", "Cloud SQL", 5432, true},
		{"app-sql", "Cloud SQL", 5432, true},
		{"memorystore-cache", "Redis", 6379, true},
		{"redis-main", "Redis", 6379, true},
		{"orders-kafka", "Kafka", 9092, true},
		{"gmk-bootstrap", "Kafka", 9092, true},
		{"unrelated", "", 0, false},
	}
	for _, tc := range cases {
		kind, port, ok := classifyForwardingRule(tc.name)
		if kind != tc.kind || port != tc.port || ok != tc.ok {
			t.Fatalf("%s: got %s %d %v", tc.name, kind, port, ok)
		}
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	var s2 Service
	s2.Status.URL = "https://api.example.run.app"
	s2.Metadata.Annotations = map[string]string{"run.googleapis.com/ingress": "internal-and-cloud-load-balancing"}
	res := (Client{}).LaptopProbes(cancelCtx, s2)
	if len(res) == 0 {
		t.Fatal("expected laptop probe rows even when the context is cancelled")
	}
	if got := (Client{}).LaptopProbes(cancelCtx, Service{}); got != nil {
		t.Fatalf("empty url should skip probes, got %+v", got)
	}

	if Last([]float64{1, 4}) != 4 || SeriesMax([]float64{1, 9, 3}) != 9 || SeriesMax(nil) != 0 {
		t.Fatal("series helpers")
	}
	if SumLast(map[string][]float64{"a": {1, 2}, "b": nil, "c": {5}}) != 7 {
		t.Fatal("SumLast")
	}
}

func TestMonitoringAPIError(t *testing.T) {
	installExec(t, func(_ context.Context, _ string, _ []string) ([]byte, []byte, error) {
		return []byte("tok\n"), nil, nil
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"message":"denied"}}`))
	}))
	defer srv.Close()
	c := Client{Project: "demo", httpClient: srv.Client()}
	c.httpClient.Transport = rewriteTransport{base: srv.Client().Transport, host: srv.URL}
	if _, err := c.Health(context.Background(), svcNamed("api", "r"), "", 1, 30); err == nil || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("health error: %v", err)
	}
}

func TestBadPayloads(t *testing.T) {
	installExec(t, func(_ context.Context, _ string, args []string) ([]byte, []byte, error) {
		switch {
		case prefix(args, "run", "services", "list"), prefix(args, "run", "revisions", "list"), prefix(args, "logging", "read"),
			prefix(args, "compute", "instances", "list"), prefix(args, "projects", "list"), prefix(args, "config", "configurations", "list"):
			return []byte(`{"not":"a list"}`), nil, nil
		case prefix(args, "compute", "forwarding-rules", "list"):
			return []byte(`not-json`), nil, nil
		case prefix(args, "memorystore", "instances", "list"), prefix(args, "managed-kafka", "clusters", "list"):
			return nil, []byte("perm"), errors.New("exit")
		default:
			return []byte("[]"), nil, nil
		}
	})
	ctx := context.Background()
	c := Client{Project: "demo"}
	if _, err := c.ListServices(ctx); err == nil {
		t.Fatal("expected services parse error")
	}
	if _, err := c.ListRevisions(ctx, svcNamed("api", "r")); err == nil {
		t.Fatal("expected revisions parse error")
	}
	if _, err := c.ReadLogs(ctx, svcNamed("api", "r"), time.Time{}, 1); err == nil {
		t.Fatal("expected logs parse error")
	}
	if _, err := c.ListInstances(ctx, ""); err == nil {
		t.Fatal("expected instances parse error")
	}
	if _, err := c.FindInternalRoute(ctx, svcNamed("api", "r")); err == nil {
		t.Fatal("expected forwarding-rule parse error")
	}
	if _, err := c.ListProjects(ctx); err == nil {
		t.Fatal("expected projects parse error")
	}
	if _, err := c.ListConfigurations(ctx); err == nil {
		t.Fatal("expected configurations parse error")
	}
	topo, err := c.BuildTopology(ctx, svcNamed("api", "r"))
	if err != nil || topo.Service != "api" {
		t.Fatalf("topology should still return on best-effort failures: %+v %v", topo, err)
	}
}

type rewriteTransport struct {
	base http.RoundTripper
	host string
}

func (r rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	u := *req.URL
	base := strings.TrimRight(r.host, "/")
	// req.URL is absolute (monitoring.googleapis.com). Point it at the test server.
	replaced := base + req.URL.RequestURI()
	nu, err := req.URL.Parse(replaced)
	if err != nil {
		return nil, err
	}
	u = *nu
	clone := req.Clone(req.Context())
	clone.URL = &u
	clone.Host = u.Host
	rt := r.base
	if rt == nil {
		rt = http.DefaultTransport
	}
	return rt.RoundTrip(clone)
}

func monitoringServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		filter := r.URL.Query().Get("filter")
		var body string
		switch {
		case strings.Contains(filter, "request_count"):
			body = `{"timeSeries":[
				{"metric":{"labels":{"response_code_class":"5xx"}},"points":[{"interval":{"endTime":"2026-01-02T00:00:02Z"},"value":{"doubleValue":1}},{"interval":{"endTime":"2026-01-02T00:00:01Z"},"value":{}}]},
				{"metric":{"labels":{"response_code_class":"2xx"}},"points":[{"interval":{"endTime":"2026-01-02T00:00:02Z"},"value":{"int64Value":"9"}}]}
			]}`
		case strings.Contains(filter, "request_latencies"):
			body = `{"timeSeries":[{"metric":{"labels":{}},"points":[{"interval":{"endTime":"2026-01-02T00:00:02Z"},"value":{"doubleValue":42}}]}]}`
		case strings.Contains(filter, "instance_count"):
			body = `{"timeSeries":[
				{"metric":{"labels":{"state":"active"}},"points":[{"interval":{"endTime":"2026-01-02T00:00:02Z"},"value":{"doubleValue":2}}]},
				{"metric":{"labels":{"state":"idle"}},"points":[{"interval":{"endTime":"2026-01-02T00:00:02Z"},"value":{"doubleValue":1}}]}
			]}`
		case strings.Contains(filter, "cpu/utilizations"), strings.Contains(filter, "memory/utilizations"),
			strings.Contains(filter, "received_bytes_count"), strings.Contains(filter, "sent_bytes_count"):
			body = `{"timeSeries":[{"metric":{"labels":{}},"points":[{"interval":{"endTime":"2026-01-02T00:00:02Z"},"value":{"doubleValue":0.2}}]}]}`
		default:
			body = `{"timeSeries":[]}`
		}
		_, _ = w.Write([]byte(body))
	}))
}

func prefix(args []string, p ...string) bool {
	if len(args) < len(p) {
		return false
	}
	for i := range p {
		if args[i] != p[i] {
			return false
		}
	}
	return true
}

func contains(args []string, s string) bool {
	for _, a := range args {
		if a == s || strings.Contains(a, s) {
			return true
		}
	}
	return false
}

const servicesJSON = `[
  {"metadata":{"name":"zeta","namespace":"demo","labels":{"cloud.googleapis.com/location":"us-central1"},"creationTimestamp":"not-a-time"},
   "spec":{"template":{"spec":{"containers":[]}}},
   "status":{"conditions":[{"type":"Ready","status":"False","reason":"Deploying"}]}},
  {"metadata":{"name":"api","namespace":"demo",
     "labels":{"cloud.googleapis.com/location":"asia-northeast3"},
     "annotations":{"run.googleapis.com/ingress":"internal"},
     "creationTimestamp":"2026-01-02T03:04:05Z"},
   "spec":{"template":{"metadata":{"annotations":{
       "autoscaling.knative.dev/minScale":"1",
       "autoscaling.knative.dev/maxScale":"8",
       "run.googleapis.com/network-interfaces":"[{\"network\":\"vpc\"}]"}},
     "spec":{"containers":[{"image":"example.dev/api:v1",
       "env":[{"name":"PLAIN","value":"x"},{"name":"SECRET","valueFrom":{"secretKeyRef":{"name":"s","key":"k"}}}],
       "resources":{"limits":{"cpu":"1","memory":"512Mi"}},
       "ports":[{"name":"http1","containerPort":8080}]}],
       "containerConcurrency":80,"timeoutSeconds":300,"serviceAccountName":"run@p.iam"}},
     "traffic":[{"revisionName":"api-00002","percent":80,"latestRevision":false,"tag":"stable"}]},
   "status":{"url":"https://api.example.run.app","latestReadyRevisionName":"api-00002","latestCreatedRevisionName":"api-00002",
     "traffic":[{"revisionName":"api-00002","percent":80},{"revisionName":"api-00001","percent":20}],
     "conditions":[{"type":"Ready","status":"True","lastTransitionTime":"2026-01-02T03:04:05Z"}],
     "observedGeneration":4}}
]`

const revisionsJSON = `[
  {"metadata":{"name":"api-00001","creationTimestamp":"2026-01-01T00:00:00Z"},
   "spec":{"template":{"spec":{"containers":[{"image":"example.dev/api:v0","resources":{"limits":{"cpu":"1","memory":"256Mi"}}}]}}},
   "status":{"conditions":[{"type":"Ready","status":"False","reason":"ImagePull"}]}},
  {"metadata":{"name":"api-00002","creationTimestamp":"2026-01-02T00:00:00Z"},
   "spec":{"template":{"spec":{"containers":[{"image":"example.dev/api:v1","resources":{"limits":{"cpu":"1","memory":"512Mi"}}}]}}},
   "status":{"conditions":[{"type":"Ready","status":"True"}]}}
]`

const logsJSON = `[
  {"timestamp":"2026-01-02T00:00:04Z","severity":"INFO","jsonPayload":{"other":1}},
  {"timestamp":"2026-01-02T00:00:03Z","severity":"INFO","jsonPayload":{"message":"from-json"}},
  {"timestamp":"2026-01-02T00:00:02Z","severity":"INFO","httpRequest":{"requestMethod":"GET","status":200,"requestUrl":"/","latency":"3ms"}},
  {"timestamp":"2026-01-02T00:00:01Z","severity":"INFO","textPayload":"booted"},
  {"timestamp":"2026-01-02T00:00:00Z","severity":"DEBUG"}
]`

const instancesJSON = `[
  {"name":"other","zone":"zones/z","status":"TERMINATED","networkInterfaces":[{"network":"networks/othernet","networkIP":"10.9.9.9"}]},
  {"name":"elk-1","zone":"zones/asia-northeast3-b","status":"RUNNING","networkInterfaces":[{"network":"networks/vpc","networkIP":"10.0.0.9"}]},
  {"name":"worker","zone":"zones/asia-northeast3-a","status":"RUNNING","networkInterfaces":[{"network":"networks/vpc","networkIP":"10.0.0.7"}]},
  {"name":"devops-bastion","zone":"https://www.googleapis.com/compute/v1/projects/p/zones/asia-northeast3-a","status":"RUNNING",
    "networkInterfaces":[{"network":"https://www.googleapis.com/compute/v1/projects/p/global/networks/vpc","networkIP":"10.0.0.8","accessConfigs":[{"natIP":"203.0.113.5"}]}]}
]`

const forwardingJSON = `[
  {"name":"ext","IPAddress":"203.0.113.9","loadBalancingScheme":"EXTERNAL","target":"https://example/targetHttpProxies/ext","region":"regions/asia-northeast3"},
  {"name":"http-fr","IPAddress":"10.1.0.5","loadBalancingScheme":"INTERNAL_MANAGED","target":"https://example/targetHttpProxies/lb-http","region":"regions/asia-northeast3"},
  {"name":"https-fr","IPAddress":"10.1.0.9","loadBalancingScheme":"INTERNAL_MANAGED","target":"https://example/targetHttpsProxies/lb-https","region":"regions/asia-northeast3"},
  {"name":"private-internal-api","IPAddress":"10.1.0.9","target":"lb"},
  {"name":"private-internal-sandbox","IPAddress":"10.9.0.1","target":"lb"},
  {"name":"db-psc-main","IPAddress":"10.2.0.1","target":"sql"},
  {"name":"memorystore-cache","IPAddress":"10.3.0.1","target":"memorystore"},
  {"name":"memorystore-node","IPAddress":"10.3.0.2","target":"memorystore"},
  {"name":"gmk-orders-bootstrap","IPAddress":"10.4.0.1","target":"kafka"},
  {"name":"gmk-orders-broker","IPAddress":"10.4.0.2","target":"kafka"},
  {"name":"public-thing","IPAddress":"1.2.3.4","target":""}
]`

const redisJSON = `[{
  "name": "projects/p/locations/asia-northeast3/instances/cache",
  "endpoints": [{"connections": [
    {"pscAutoConnection": {"ipAddress": "10.3.0.1", "connectionType": "CONNECTION_TYPE_DISCOVERY"}},
    {"pscAutoConnection": {"ipAddress": "10.3.0.2", "connectionType": "CONNECTION_TYPE_PRIMARY"}}
  ]}]
}]`

const jobsJSON = `[{
  "metadata":{"name":"nightly","labels":{"cloud.googleapis.com/location":"asia-northeast3"},"creationTimestamp":"2026-01-02T00:00:00Z"},
  "spec":{"template":{"spec":{"template":{"spec":{"containers":[{"image":"example.dev/job:v1"}],"taskCount":2,"parallelism":1,"maxRetries":1,"timeoutSeconds":"600s"}}}}},
  "status":{"executionCount":4,"latestCreatedExecution":{"name":"nightly-abc","creationTimestamp":"2026-01-02T01:00:00Z"},
    "conditions":[{"type":"Ready","status":"True"}]}
}]`

const executionsJSON = `[
  {"metadata":{"name":"nightly-old","creationTimestamp":"2026-01-01T00:00:00Z"},"spec":{"taskCount":2},
    "status":{"succeededCount":2,"conditions":[{"type":"Completed","status":"True"}]}},
  {"metadata":{"name":"nightly-fail","creationTimestamp":"2026-01-01T01:00:00Z"},"spec":{"taskCount":2},
    "status":{"failedCount":1,"conditions":[{"type":"Completed","status":"False","reason":"TaskFailed"}]}},
  {"metadata":{"name":"nightly-now","creationTimestamp":"2026-01-02T00:00:00Z"},"spec":{"taskCount":2},
    "status":{"runningCount":1,"conditions":[{"type":"Completed","status":"Unknown"}]}}
]`

const configsJSON = `[
  {"name":"work","is_active":true,"properties":{"core":{"account":"me@example.com","project":"demo"},"compute":{"region":"asia-northeast3"}}},
  {"name":"default","is_active":false,"properties":{"core":{"account":"old@example.com","project":"other"},"compute":{"region":""}}}
]`
