// Package server exposes gcrun's Cloud Run data as a small JSON HTTP API so
// other tools (e.g. devops-cockpit) can render their own widgets. It reuses the
// exact same internal/gcloud core as the TUI.
//
// The API is read-only and binds to localhost by default. Write operations
// (scale/env/deploy) are intentionally NOT exposed here.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/yourname/gcrun/internal/gcloud"
)

type Server struct {
	defaultProject string
	allowOrigin    string
}

func New(defaultProject, allowOrigin string) *Server {
	return &Server{defaultProject: defaultProject, allowOrigin: allowOrigin}
}

// Handler builds the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/healthz", s.handleHealth)
	mux.HandleFunc("/api", s.handleIndex)
	mux.HandleFunc("/topo", s.handleTopo) // live animated topology page (?name=&project=)
	mux.HandleFunc("/api/configs", s.wrap(s.handleConfigs))
	mux.HandleFunc("/api/projects", s.wrap(s.handleProjects))
	mux.HandleFunc("/api/services", s.wrap(s.handleServices))
	mux.HandleFunc("/api/service", s.wrap(s.handleService))            // ?name=&region=
	mux.HandleFunc("/api/revisions", s.wrap(s.handleRevisions))        // ?name=
	mux.HandleFunc("/api/logs", s.wrap(s.handleLogs))                  // ?name=&limit=&sinceMin=
	mux.HandleFunc("/api/metrics", s.wrap(s.handleMetrics))            // ?name=&window=
	mux.HandleFunc("/api/topology", s.wrap(s.handleTopology))          // ?name=
	mux.HandleFunc("/api/connectivity", s.wrap(s.handleConnectivity)) // ?name=  (laptop probes)
	return s.cors(mux)
}

// ListenAndServe starts the server.
func (s *Server) ListenAndServe(addr string) error {
	log.Printf("gcrun API listening on http://%s  (project=%s)", addr, s.defaultProject)
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}

// ---- middleware --------------------------------------------------------------

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.allowOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.allowOrigin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type handlerFunc func(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error)

// wrap injects a per-request Client (honoring ?project=) and writes JSON.
func (s *Server) wrap(h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		project := r.URL.Query().Get("project")
		if project == "" {
			project = s.defaultProject
		}
		cli := gcloud.Client{Project: project}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()

		data, err := h(ctx, cli, r)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, data)
	}
}

// ---- handlers ----------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "project": s.defaultProject})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "gcrun",
		"endpoints": []string{
			"/api/healthz", "/api/configs", "/api/projects",
			"/api/services", "/api/service?name=&region=",
			"/api/revisions?name=", "/api/logs?name=&limit=&sinceMin=",
			"/api/metrics?name=&window=", "/api/topology?name=", "/api/connectivity?name=",
		},
		"note": "모든 엔드포인트는 ?project= 로 프로젝트 오버라이드 가능",
	})
}

func (s *Server) handleConfigs(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	return cli.ListConfigurations(ctx)
}

func (s *Server) handleProjects(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	return cli.ListProjects(ctx)
}

func (s *Server) handleServices(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svcs, err := cli.ListServices(ctx)
	if err != nil {
		return nil, err
	}
	// summary projection so cockpit widgets don't need to know the Knative shape
	out := make([]map[string]any, 0, len(svcs))
	for _, sv := range svcs {
		out = append(out, serviceSummary(sv))
	}
	return out, nil
}

func (s *Server) handleService(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svc, err := findService(ctx, cli, r.URL.Query().Get("name"))
	if err != nil {
		return nil, err
	}
	return svc, nil // full Knative object
}

func (s *Server) handleRevisions(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svc, err := findService(ctx, cli, r.URL.Query().Get("name"))
	if err != nil {
		return nil, err
	}
	return cli.ListRevisions(ctx, svc)
}

func (s *Server) handleLogs(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svc, err := findService(ctx, cli, r.URL.Query().Get("name"))
	if err != nil {
		return nil, err
	}
	limit := queryInt(r, "limit", 200)
	sinceMin := queryInt(r, "sinceMin", 60)
	since := time.Now().Add(-time.Duration(sinceMin) * time.Minute)
	return cli.ReadLogs(ctx, svc, since, limit)
}

func (s *Server) handleMetrics(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svc, err := findService(ctx, cli, r.URL.Query().Get("name"))
	if err != nil {
		return nil, err
	}
	window := queryInt(r, "window", 60)
	align := 60
	if window > 120 {
		align = 300
	}
	return cli.FetchRunMetrics(ctx, svc, window, align)
}

func (s *Server) handleTopology(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svc, err := findService(ctx, cli, r.URL.Query().Get("name"))
	if err != nil {
		return nil, err
	}
	return cli.BuildTopology(ctx, svc)
}

func (s *Server) handleConnectivity(ctx context.Context, cli gcloud.Client, r *http.Request) (any, error) {
	svc, err := findService(ctx, cli, r.URL.Query().Get("name"))
	if err != nil {
		return nil, err
	}
	return cli.LaptopProbes(ctx, svc), nil
}

// ---- helpers -----------------------------------------------------------------

func serviceSummary(sv gcloud.Service) map[string]any {
	latest := 0
	for _, t := range sv.Status.Traffic {
		if t.LatestRevision || t.RevisionName == sv.Status.LatestReadyRevisionName {
			latest = t.Percent
		}
	}
	return map[string]any{
		"name":          sv.Metadata.Name,
		"region":        sv.Region(),
		"ready":         sv.Ready(),
		"readyReason":   sv.ReadyReason(),
		"url":           sv.Status.URL,
		"ingress":       sv.Ingress(),
		"internalOnly":  sv.InternalOnly(),
		"vpc":           sv.VPCNetwork(),
		"image":         sv.Image(),
		"cpu":           sv.CPU(),
		"memory":        sv.Memory(),
		"minScale":      sv.MinScale(),
		"maxScale":      sv.MaxScale(),
		"latestTraffic": latest,
		"latestReady":   sv.Status.LatestReadyRevisionName,
	}
}

func findService(ctx context.Context, cli gcloud.Client, name string) (gcloud.Service, error) {
	if name == "" {
		return gcloud.Service{}, fmt.Errorf("name 쿼리 파라미터가 필요합니다")
	}
	svcs, err := cli.ListServices(ctx)
	if err != nil {
		return gcloud.Service{}, err
	}
	for _, sv := range svcs {
		if sv.Metadata.Name == name {
			return sv, nil
		}
	}
	return gcloud.Service{}, fmt.Errorf("서비스를 찾을 수 없습니다: %s", name)
}

func queryInt(r *http.Request, key string, def int) int {
	if v := r.URL.Query().Get(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func writeJSON(w http.ResponseWriter, code int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(data)
}
