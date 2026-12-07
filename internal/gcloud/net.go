package gcloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Endpoint is a reachable network target in the VPC (a backend the service
// talks to, or an entry point).
type Endpoint struct {
	Name string
	Kind string // "Internal LB", "Cloud SQL", "Redis", "Kafka", "ELK", "Other"
	IP   string
	Port int // 0 = unknown (skip TCP probe)
}

// Topology is the network picture around a Cloud Run service.
type Topology struct {
	Service   string
	URL       string
	Ingress   string
	VPC       string
	LB        InternalRoute
	Bastions  []Instance
	Endpoints []Endpoint
}

// redisInfo maps a PSC IP to its Memorystore instance name + whether it's the
// (connectable) discovery endpoint.
type redisInfo struct {
	name      string
	discovery bool
}

// resolveRedis maps Memorystore PSC endpoint IPs → instance name.
func (c Client) resolveRedis(ctx context.Context, region string) map[string]redisInfo {
	out, err := c.run(ctx, "memorystore", "instances", "list", "--location", region, "--format=json")
	if err != nil {
		return nil
	}
	var insts []struct {
		Name      string `json:"name"`
		Endpoints []struct {
			Connections []struct {
				PscAutoConnection struct {
					IPAddress      string `json:"ipAddress"`
					ConnectionType string `json:"connectionType"`
				} `json:"pscAutoConnection"`
			} `json:"connections"`
		} `json:"endpoints"`
	}
	if json.Unmarshal(out, &insts) != nil {
		return nil
	}
	m := map[string]redisInfo{}
	for _, in := range insts {
		name := basename(in.Name)
		for _, ep := range in.Endpoints {
			for _, conn := range ep.Connections {
				pc := conn.PscAutoConnection
				if pc.IPAddress != "" {
					m[pc.IPAddress] = redisInfo{name: name, discovery: pc.ConnectionType == "CONNECTION_TYPE_DISCOVERY"}
				}
			}
		}
	}
	return m
}

// resolveKafkaCluster returns the first Managed Kafka cluster name in the region.
func (c Client) resolveKafkaCluster(ctx context.Context, region string) string {
	out, err := c.run(ctx, "managed-kafka", "clusters", "list", "--location", region, "--format=value(name)")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if s := basename(strings.TrimSpace(line)); s != "" {
			return s
		}
	}
	return ""
}

// classifyForwardingRule maps a forwarding-rule name to a kind + likely port.
func classifyForwardingRule(name string) (kind string, port int, ok bool) {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "private-internal"):
		return "Internal LB", 443, true
	case strings.Contains(n, "db-psc"), strings.Contains(n, "sql"):
		return "Cloud SQL", 5432, true
	case strings.Contains(n, "memorystore"), strings.Contains(n, "redis"):
		return "Redis", 6379, true
	case strings.Contains(n, "kafka"), strings.HasPrefix(n, "gmk-"):
		return "Kafka", 9092, true
	}
	return "", 0, false
}

// BuildTopology assembles the VPC topology for a service from forwarding rules
// and instances. Best-effort: ports for backends are conventional guesses.
func (c Client) BuildTopology(ctx context.Context, svc Service) (Topology, error) {
	t := Topology{
		Service: svc.Metadata.Name,
		URL:     svc.Status.URL,
		Ingress: svc.Ingress(),
		VPC:     svc.VPCNetwork(),
	}

	t.LB, _ = c.FindInternalRoute(ctx, svc)

	// Instances on the same VPC → bastions (no external IP or name hints) + ELK etc.
	insts, _ := c.ListInstances(ctx, svc.VPCNetwork())
	for _, in := range insts {
		nl := strings.ToLower(in.Name)
		switch {
		case strings.Contains(nl, "bastion"), strings.Contains(nl, "proxy"):
			t.Bastions = append(t.Bastions, in)
		case strings.Contains(nl, "elk"), strings.Contains(nl, "elastic"):
			t.Endpoints = append(t.Endpoints, Endpoint{Name: in.Name, Kind: "ELK", IP: in.InternalIP, Port: 9200})
		default:
			t.Endpoints = append(t.Endpoints, Endpoint{Name: in.Name, Kind: "Other", IP: in.InternalIP, Port: 0})
		}
	}

	// Resolve friendly names for the opaque PSC endpoints.
	redis := c.resolveRedis(ctx, svc.Region())
	kafkaCluster := c.resolveKafkaCluster(ctx, svc.Region())

	// Forwarding rules → internal LB + PSC backends (DB/Redis/Kafka), deduped
	// and labelled so you can tell what's what.
	out, err := c.run(ctx, "compute", "forwarding-rules", "list", "--format=json")
	if err == nil {
		var rules []struct {
			Name      string `json:"name"`
			IPAddress string `json:"IPAddress"`
			Target    string `json:"target"`
		}
		if json.Unmarshal(out, &rules) == nil {
			seen := map[string]bool{}
			for _, r := range rules {
				if !strings.HasPrefix(r.IPAddress, "10.") || seen[r.IPAddress] { // internal only
					continue
				}
				// classify on name + target (memorystore/PSC info often lives in target)
				kind, port, ok := classifyForwardingRule(r.Name + " " + r.Target)
				if !ok {
					continue
				}
				// Drop internal LBs that aren't this service's (e.g. sandbox).
				if kind == "Internal LB" && t.LB.LBIP != "" && r.IPAddress != t.LB.LBIP {
					continue
				}

				name := r.Name
				switch kind {
				case "Cloud SQL":
					name = strings.TrimSuffix(r.Name, "-psc")
				case "Redis":
					if ri, found := redis[r.IPAddress]; found {
						if !ri.discovery {
							continue // node endpoint — connect via the discovery one
						}
						name = ri.name
					} else {
						name = "memorystore"
					}
				case "Kafka":
					if !strings.Contains(r.Name, "bootstrap") {
						continue // individual broker — connect via bootstrap
					}
					name = "bootstrap"
					if kafkaCluster != "" {
						name = kafkaCluster + " (bootstrap)"
					}
				}
				seen[r.IPAddress] = true
				t.Endpoints = append(t.Endpoints, Endpoint{Name: name, Kind: kind, IP: r.IPAddress, Port: port})
			}
		}
	}

	sort.Slice(t.Endpoints, func(i, j int) bool {
		if t.Endpoints[i].Kind != t.Endpoints[j].Kind {
			return t.Endpoints[i].Kind < t.Endpoints[j].Kind
		}
		return t.Endpoints[i].Name < t.Endpoints[j].Name
	})
	return t, nil
}

// ---------------------------------------------------------------------------
// Connectivity tests
// ---------------------------------------------------------------------------

type ConnResult struct {
	Label  string
	Source string // "laptop" | "bastion"
	OK     bool
	Detail string
}

// LaptopProbes runs reachability checks from the local machine against the
// service's public endpoint. For internal-ingress services these are expected
// to fail/!2xx — which itself confirms it is blocked from outside.
func (c Client) LaptopProbes(ctx context.Context, svc Service) []ConnResult {
	var res []ConnResult
	host := urlHost(svc.Status.URL)
	if host == "" {
		return res
	}

	// DNS
	if ips, err := net.DefaultResolver.LookupHost(ctx, host); err == nil && len(ips) > 0 {
		res = append(res, ConnResult{"DNS " + host, "laptop", true, ips[0]})
	} else {
		res = append(res, ConnResult{"DNS " + host, "laptop", false, "Parse failed"})
	}

	// TCP 443
	d := net.Dialer{Timeout: 4 * time.Second}
	start := time.Now()
	if conn, err := d.DialContext(ctx, "tcp", host+":443"); err == nil {
		_ = conn.Close()
		res = append(res, ConnResult{"TCP " + host + ":443", "laptop", true, dur(start)})
	} else {
		res = append(res, ConnResult{"TCP " + host + ":443", "laptop", false, "Unreachable"})
	}

	// HTTP status
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, svc.Status.URL, nil)
	client := &http.Client{Timeout: 6 * time.Second}
	if resp, err := client.Do(req); err == nil {
		_ = resp.Body.Close()
		detail := fmt.Sprintf("HTTP %d", resp.StatusCode)
		if svc.InternalOnly() && resp.StatusCode != 200 {
			detail += " (internal — external block is normal)"
		}
		res = append(res, ConnResult{"GET " + host, "laptop", resp.StatusCode < 500, detail})
	} else {
		res = append(res, ConnResult{"GET " + host, "laptop", false, "Request failed (normal if internal)"})
	}
	return res
}

// BastionProbes runs reachability checks from inside the VPC by executing a
// single script over IAP SSH on the bastion.
type probeTarget struct {
	label, ip string
	port      int
}

// bastionProbeScript is the remote bash run over IAP SSH. Every IP, port and
// label is a single-quoted shell word so a hostile name cannot close the
// quote and run another command on the bastion.
func bastionProbeScript(targets []probeTarget, lb InternalRoute) string {
	var sb strings.Builder
	for _, tg := range targets {
		// /dev/tcp avoids depending on nc being installed.
		_, _ = fmt.Fprintf(&sb, "timeout 3 bash -c %s >/dev/null 2>&1 && echo %s || echo %s\n",
			shellQuote(fmt.Sprintf(">/dev/tcp/%s/%d", tg.ip, tg.port)),
			shellQuote("OK|"+tg.label),
			shellQuote("FAIL|"+tg.label))
	}
	if lb.LBIP != "" && lb.Host != "" {
		// $code must still expand; the host stays inside the single-quoted prefix.
		_, _ = fmt.Fprintf(&sb,
			"code=$(curl -sk -o /dev/null -m 6 -w '%%{http_code}' --url %s -H %s); echo %s\"$code\"\n",
			shellQuote("https://"+lb.LBIP+"/"),
			shellQuote("Host: "+lb.Host),
			shellQuote("HTTP|LB→"+lb.Host+"|"))
	}
	return sb.String()
}

func (c Client) BastionProbes(ctx context.Context, bastion Instance, t Topology) ([]ConnResult, error) {
	var targets []probeTarget
	if t.LB.LBIP != "" {
		targets = append(targets, probeTarget{"Internal LB " + t.LB.LBIP, t.LB.LBIP, 443})
	}
	for _, e := range t.Endpoints {
		if e.Port == 0 || e.IP == "" {
			continue
		}
		targets = append(targets, probeTarget{fmt.Sprintf("%s %s:%d", e.Kind, e.IP, e.Port), e.IP, e.Port})
	}

	script := bastionProbeScript(targets, t.LB)

	// --command is one argv element. The script itself single-quotes every
	// interpolated IP, port and label so the remote shell cannot treat them
	// as extra commands.
	out, err := c.run(ctx, "compute", "ssh", bastion.Name, "--zone", bastion.Zone,
		"--tunnel-through-iap", "--command", script)
	if err != nil {
		return nil, err
	}

	var res []ConnResult
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		switch {
		case len(parts) == 2 && parts[0] == "OK":
			res = append(res, ConnResult{parts[1], "bastion", true, "Reach"})
		case len(parts) == 2 && parts[0] == "FAIL":
			res = append(res, ConnResult{parts[1], "bastion", false, "Unreachable"})
		case len(parts) == 3 && parts[0] == "HTTP":
			res = append(res, ConnResult{parts[1], "bastion", parts[2] != "000", "HTTP " + parts[2]})
		}
	}
	return res, nil
}

func urlHost(u string) string {
	u = strings.TrimPrefix(u, "https://")
	u = strings.TrimPrefix(u, "http://")
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	return u
}

func dur(start time.Time) string {
	return fmt.Sprintf("%dms", time.Since(start).Milliseconds())
}
