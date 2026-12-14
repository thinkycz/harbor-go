package readiness

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/models"
)

type observationReport struct {
	Version                                         int
	Collected, Since                                int64
	Scope                                           string
	Routes, Workers, Schedulers, Services, Renewals []string
	Observation                                     struct {
		First, Last, MaxGap, Count, Seconds int64
		Complete                            bool
		SHA256                              string
	}
}

func observationScope(server string, monitor models.Resource) string {
	return scope(server, monitor["healthySince"], monitor["routeHosts"], monitor["renewalHosts"], monitor["workerNames"], monitor["schedulerNames"], monitor["serviceNames"])
}

// The report is operator-supplied. Its digest identifies the reviewed samples,
// and the separate attestation covers the Mac being offline.
func (v observationReport) matches(server, expected string, now time.Time) bool {
	w := v.Observation
	digest := regexp.MustCompile("^[0-9a-f]{64}$")
	if v.Version != 1 || !digest.MatchString(v.Scope) || !digest.MatchString(w.SHA256) ||
		!w.Complete || v.Since <= 0 || w.First < v.Since || w.Last > w.First+30*86400 ||
		w.Last-w.First != w.Seconds || w.Seconds < 168*3600 || w.MaxGap < 1 || w.MaxGap > 900 ||
		w.Count < 2 || w.Count > 30000 || w.Seconds > (w.Count-1)*w.MaxGap ||
		v.Collected < w.Last || v.Collected-w.Last > 900 || v.Collected > now.Unix() || now.Unix()-v.Collected > 90*86400 {
		return false
	}
	attrs := models.Resource{"healthySince": strconv.FormatInt(v.Since, 10)}
	for key, items := range map[string][]string{"routeHosts": v.Routes, "renewalHosts": v.Renewals, "workerNames": v.Workers, "schedulerNames": v.Schedulers, "serviceNames": v.Services} {
		if len(items) == 0 {
			return false
		}
		for _, item := range items {
			if item == "" || strings.ContainsAny(item, " \n\t\r") {
				return false
			}
		}
		attrs[key] = strings.Join(items, " ")
	}
	return observationScope(server, attrs) == expected
}

func reviewedSamples(raw, server, expected string, now time.Time) string {
	var v observationReport
	if len(raw) > 128*1024 || json.Unmarshal([]byte(raw), &v) != nil || !v.matches(server, expected, now) {
		return ""
	}
	return v.Observation.SHA256
}
