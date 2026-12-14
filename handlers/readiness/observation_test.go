package readiness

import (
	"app/models"
	"strings"
	"testing"
	"time"
)

func TestOfflineEvidenceScope(t *testing.T) {
	v := observationReport{Version: 1, Since: 1000, Collected: 605800, Scope: strings.Repeat("a", 64), Routes: []string{"app.test"}, Renewals: []string{"app.test"}, Workers: []string{"queue"}, Services: []string{"cron"}, Schedulers: []string{"schedule"}}
	w := &v.Observation
	w.First, w.Last, w.Seconds, w.Complete, w.Count, w.MaxGap, w.SHA256 = 1000, 605800, 604800, true, 2017, 300, strings.Repeat("b", 64)
	expected := observationScope("fixture", models.Resource{"healthySince": "1000", "routeHosts": "app.test", "renewalHosts": "app.test", "workerNames": "queue", "serviceNames": "cron", "schedulerNames": "schedule"})
	now := time.Unix(v.Collected, 0)
	if !v.matches("fixture", expected, now) || v.matches("changed", expected, now) {
		t.Fatal("scope")
	}
	w.MaxGap = 901
	if v.matches("fixture", expected, now) {
		t.Fatal("gap")
	}
	w.MaxGap = 300
	v.Since = 999
	if v.matches("fixture", expected, now) {
		t.Fatal("different observation")
	}
}

func TestAliasActivationEvidence(t *testing.T) {
	now := time.Now()
	cert := models.Resource{"domains": "app.test www.app.test", "timer": "Enabled", "renewal": "Certbot deploy hook", "localTLS": "app.test Verified", "lastRenewal": now.Add(-time.Hour).Format(time.RFC3339Nano), "fingerprint": strings.Repeat("a", 64), "previousFingerprint": strings.Repeat("b", 64)}
	rows := []models.Resource{cert}
	if !servedRotation("app.test", rows, now) || servedRotation("www.app.test", rows, now) {
		t.Fatal("unverified alias")
	}
	cert["localTLS"] += " · www.app.test Verified"
	if !servedRotation("www.app.test", rows, now) {
		t.Fatal("verified alias")
	}
	cert["lastRenewal"] = now.Add(time.Hour).Format(time.RFC3339Nano)
	if servedRotation("www.app.test", rows, now) {
		t.Fatal("future event")
	}
}

func TestIndependentWindows(t *testing.T) {
	now := time.Unix(4600, 0)
	m := models.Resource{"checked": "4600", "state": "Healthy", "observing": "yes", "healthySince": "1000", "routes": "14", "alerts": "0", "history": "[[1000,1,1,0],[1900,1,1,0],[2800,1,1,0],[3700,1,1,0],[4600,1,1,0]]"}
	review := models.HandoverCheck{Criterion: "offline_hour", Scope: observationScope("test", m), Reference: "confirmed interval", CreatedAt: now}
	read := func() Observation {
		var r Report
		r.continuity(&Group{Scope: "test"}, m, []models.HandoverCheck{review}, now, true)
		return r.Observation
	}
	o := read()
	if !o.OfflineVerified || o.OfflineStart != 1000 || o.OfflineEnd != 4600 || o.HealthyHours != 1 || o.Verified {
		t.Fatal(o)
	}
	m["routeHosts"] = "changed.test"
	if read().OfflineVerified {
		t.Fatal("review survived changed scope")
	}
	for _, bad := range []string{"[1901,1,1,0]", "[1900,1,1,1]", "[1900]"} {
		copy := m["history"]
		m["history"] = strings.Replace(copy, "[1900,1,1,0]", bad, 1)
		if read().OfflineStart != 0 {
			t.Fatal(bad)
		}
		m["history"] = copy
	}
	m["state"] = "Degraded"
	if read().HealthyHours != 0 || read().OfflineStart != 0 {
		t.Fatal("unhealthy interval credited")
	}
}

func TestMonitoringAlertsAndStaleChecks(t *testing.T) {
	r := Report{Groups: []Group{{Checks: []Check{{Key: "monitoring"}, {Key: "release"}}}}}
	r.summarize(false, models.Resource{})
	if r.Status != "unknown" || r.Groups[0].Checks[1].Status != "unknown" {
		t.Fatal(r)
	}
	r.Observation.Alerts = 1
	r.summarize(true, models.Resource{"state": "Degraded"})
	if r.Status != "warning" {
		t.Fatal(r)
	}
	r.renewals([]models.Resource{{"domains": "app.test", "days": "-1"}}, time.Now())
	r.summarize(true, models.Resource{})
	if r.Status != "critical" {
		t.Fatal(r)
	}
}
