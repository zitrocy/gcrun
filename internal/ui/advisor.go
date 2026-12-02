package ui

import (
	"github.com/zitrocy/gcrun/internal/advisor"
	"github.com/zitrocy/gcrun/internal/gcloud"
)

// Trusted-Advisor-style automatic checks over a service's config + recent
// metrics. The checks themselves live in internal/advisor so the dashboard and
// `gcrun advisor --export md` produce the same findings.

// finding is the compact form the dashboard pane renders.
type finding struct {
	sev int
	msg string
}

func analyze(s gcloud.Service, m gcloud.RunMetrics, haveMetrics bool) []finding {
	rep := advisor.Analyze(s, m, haveMetrics, m.WindowMin)
	fs := make([]finding, 0, len(rep.Findings))
	for _, f := range rep.Findings {
		fs = append(fs, finding{sev: int(f.Severity), msg: f.Message})
	}
	return fs
}

// worstSev returns the highest severity among findings.
func worstSev(fs []finding) int {
	w := 0
	for _, f := range fs {
		if f.sev > w {
			w = f.sev
		}
	}
	return w
}
