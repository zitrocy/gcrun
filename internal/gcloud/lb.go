package gcloud

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
)

// InternalRoute is how to reach a Cloud Run service from inside the VPC: the
// internal load balancer IP and the Host header that routes to this service.
type InternalRoute struct {
	Host string
	LBIP string
}

// FindInternalRoute discovers the internal HTTP(S) LB entry for a service by
// walking forwarding-rule → target proxy → url-map host rules. Best-effort:
// returns a zero InternalRoute (no error) when nothing matches.
func (c Client) FindInternalRoute(ctx context.Context, svc Service) (InternalRoute, error) {
	out, err := c.run(ctx, "compute", "forwarding-rules", "list", "--format=json")
	if err != nil {
		return InternalRoute{}, err
	}
	var rules []struct {
		Name                string `json:"name"`
		IPAddress           string `json:"IPAddress"`
		LoadBalancingScheme string `json:"loadBalancingScheme"`
		Target              string `json:"target"`
		Region              string `json:"region"`
	}
	if err := json.Unmarshal(out, &rules); err != nil {
		return InternalRoute{}, err
	}

	// There can be several internal LBs (e.g. dev + sandbox). Walk each
	// INTERNAL_MANAGED candidate and pick the one whose url-map actually routes
	// to this service. https proxies first so we return an https host.
	type candidate struct{ ip, target, region string }
	var cands []candidate
	for _, r := range rules {
		if r.LoadBalancingScheme != "INTERNAL_MANAGED" || r.Target == "" {
			continue
		}
		cands = append(cands, candidate{r.IPAddress, basename(r.Target), basename(r.Region)})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		return strings.Contains(cands[i].target, "https") && !strings.Contains(cands[j].target, "https")
	})

	want := svc.Metadata.Name
	for _, cand := range cands {
		host := c.matchHostInURLMap(ctx, cand.target, cand.region, want)
		if host != "" {
			return InternalRoute{Host: host, LBIP: cand.ip}, nil
		}
	}
	// No confident match — return empty so the caller falls back to run.app
	// rather than showing a misleading LB IP.
	return InternalRoute{}, nil
}

// matchHostInURLMap resolves a target proxy to its url-map and returns the host
// whose backend service matches `want`, or "" if none.
func (c Client) matchHostInURLMap(ctx context.Context, target, region, want string) string {
	proxyKind := "target-http-proxies"
	if strings.Contains(strings.ToLower(target), "https") {
		proxyKind = "target-https-proxies"
	}
	umOut, err := c.run(ctx, "compute", proxyKind, "describe", target,
		"--region", region, "--format=value(urlMap)")
	if err != nil {
		return ""
	}
	urlMap := basename(strings.TrimSpace(string(umOut)))
	if urlMap == "" {
		return ""
	}

	mapOut, err := c.run(ctx, "compute", "url-maps", "describe", urlMap,
		"--region", region, "--format=json")
	if err != nil {
		return ""
	}
	var um struct {
		HostRules []struct {
			Hosts       []string `json:"hosts"`
			PathMatcher string   `json:"pathMatcher"`
		} `json:"hostRules"`
		PathMatchers []struct {
			Name           string `json:"name"`
			DefaultService string `json:"defaultService"`
		} `json:"pathMatchers"`
	}
	if err := json.Unmarshal(mapOut, &um); err != nil {
		return ""
	}

	pmBackend := map[string]string{}
	for _, pm := range um.PathMatchers {
		pmBackend[pm.Name] = basename(pm.DefaultService)
	}
	for _, hr := range um.HostRules {
		backend := pmBackend[hr.PathMatcher]
		// "dev-auditlog-internal-backend" → "dev-auditlog"
		if strings.TrimSuffix(backend, "-internal-backend") == want && len(hr.Hosts) > 0 {
			return hr.Hosts[0]
		}
	}
	return ""
}
