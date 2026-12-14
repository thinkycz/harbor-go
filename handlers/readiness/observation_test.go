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
