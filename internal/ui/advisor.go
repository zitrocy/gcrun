package ui

import (
	"fmt"
	"strconv"

	"github.com/yourname/gcrun/internal/gcloud"
)

// Trusted-Advisor-style automatic checks over a service's config + recent
// metrics. Severity: 2 critical, 1 warning, 0 info/ok.
type finding struct {
	sev int
	msg string
}

func analyze(s gcloud.Service, m gcloud.RunMetrics, haveMetrics bool) []finding {
	var fs []finding

	if !s.Ready() {
		fs = append(fs, finding{2, "Ready 아님 — " + s.ReadyReason()})
	}

	if s.MinScale() == "0" {
		fs = append(fs, finding{0, "min instances 0 → 첫 요청 콜드스타트 발생"})
	}

	if haveMetrics {
		total := gcloud.SumLast(m.ReqByClass)
		if total > 0 {
			errRate := gcloud.Last(m.ReqByClass["5xx"]) / total * 100
			switch {
			case errRate >= 20:
				fs = append(fs, finding{2, fmt.Sprintf("5xx 에러율 %.0f%% — 심각", errRate)})
			case errRate >= 5:
				fs = append(fs, finding{1, fmt.Sprintf("5xx 에러율 %.0f%%", errRate)})
			}
		}
		if cpu := gcloud.Last(m.CPU); cpu >= 0.8 {
			fs = append(fs, finding{1, fmt.Sprintf("CPU %.0f%% — 상한 근접", cpu*100)})
		}
		if mem := gcloud.Last(m.Mem); mem >= 0.85 {
			fs = append(fs, finding{1, fmt.Sprintf("메모리 %.0f%% — 상한 근접", mem*100)})
		}
		// instances near max scale?
		if maxS, err := strconv.Atoi(s.MaxScale()); err == nil && maxS > 0 {
			active := gcloud.Last(m.InstActive)
			if active >= float64(maxS)*0.9 {
				fs = append(fs, finding{1, fmt.Sprintf("인스턴스 %.0f/%d — 스케일 상한 근접", active, maxS)})
			}
		}
		// p95 latency very high
		if p95 := gcloud.Last(m.P95); p95 >= 5000 {
			fs = append(fs, finding{1, fmt.Sprintf("p95 지연 %.1fs — 느림", p95/1000)})
		}
	}

	if s.Template().Spec.ServiceAccountName == "" {
		fs = append(fs, finding{0, "기본 서비스계정 사용 — 전용 SA 권장"})
	}

	if len(fs) == 0 {
		fs = append(fs, finding{0, "특이사항 없음 ✓"})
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
