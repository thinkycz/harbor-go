package actions

import (
	"app/models"
	"go.laravel.com/db"
	"strings"
	"testing"
	"time"
)

func TestInventoryReplacementsRequireEvidence(t *testing.T) {
	now := time.Now()
	o := models.Observation{Kind: "systemd", CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"name": "test.service"}, {"name": "old.service"}, {"name": "required.service"}})}
	r := report{Items: []models.Resource{{"name": "test.service", "enabled": "disabled", "state": "Installed · unloaded"}, {"name": "snap.old.old.service", "enabled": "enabled", "state": "active"}}}
	if reconcileInventory(&o, &r) != 1 {
		t.Fatal(o.Missing)
	}
	o.Items = db.NewJSON(r.Items)
	if issues := Attention([]models.Observation{o}, now); len(issues) != 1 || issues[0].Check != "required.service" {
		t.Fatal(issues)
	}
	r.Items[1]["state"] = "inactive"
	reconcileInventory(&o, &r)
	if len(Attention([]models.Observation{o}, now)) != 2 {
		t.Fatal("replacement no longer active")
	}
}
func TestLockedInventoryAndUnroutedCheckouts(t *testing.T) {
	now := time.Now()
	rows := []models.Observation{{Kind: "mysql", Issue: requiresSudo, CheckedAt: &now}, {Kind: "rootCron", Issue: requiresSudo, CheckedAt: &now}}
	if len(Attention(rows, now)) != 0 || len(Attention(rows, now.Add(time.Hour))) != 1 {
		t.Fatal("unlock must be grouped and only when stale")
	}
	sites := []models.Resource{{"name": "store.test", "root": "/old", "owner": "store"}, {"name": "store.test", "root": "/alt", "owner": "store", "sites": "alt"}}
	ClassifyCheckouts(sites, []models.Project{{Domain: "store.test", Owner: "store", Root: "/new", Settings: db.NewJSON(models.Resource{"current": "/new/current"})}})
	if sites[0]["history"] == "" || sites[1]["history"] != "" {
		t.Fatal(sites)
	}
}

func TestHistoricalRoutesReopenWhenReplacementFails(t *testing.T) {
	data := map[string]report{"projects": {Items: []models.Resource{{"domains": "app.example.org", "revision": "verified", "root": "/srv/app"}}}, "publicHTTP": {Items: []models.Resource{{"name": "app.example.org", "state": "Healthy", "expires": "2030-01-01"}}}}
	policy := map[string]string{"publicHTTP:old.example.org": "app.example.org"}
	if historicalResource("publicHTTP", "old.example.org", nil, data) != "" || historicalResource("publicHTTP", "old.example.org", policy, data) == "" || historicalResource("projects", "/var/www/harbor-acme/app.example.org", nil, data) == "" {
		t.Fatal("incorrect route match")
	}
	data["publicHTTP"].Items[0]["state"] = "Degraded"
	if historicalResource("publicHTTP", "old.example.org", policy, data) != "" || historicalResource("projects", "/var/www/harbor-acme/app.example.org", nil, data) != "" {
		t.Fatal("stale replacement")
	}
}

func TestRedirectReviewUsesExactRouteAndPreservesFailures(t *testing.T) {
	now := time.Now()
	rows := []models.Resource{{"name": "site.test", "scheme": "https", "status": "302", "state": "Healthy"}, {"name": "tls.test", "scheme": "https", "status": "302", "state": "Degraded"}}
	checks := []models.Resource{{"name": "Monitor", "state": "Needs confirmation"}, {"url": "https://site.test/account", "expectedStatus": "200"}}
	applyExpectations(rows, checks)
	if rows[0]["state"] != "Healthy" {
		t.Fatal(rows)
	}
	checks = append(checks, models.Resource{"url": "https://site.test/", "expectedStatus": "200", "observedStatus": "302", "review": "redirect"})
	applyExpectations(rows, checks)
	if rows[0]["state"] != "Needs confirmation" || rows[1]["state"] != "Degraded" {
		t.Fatal(rows)
	}
	obs := models.Observation{Kind: "publicHTTP", CheckedAt: &now, Items: db.NewJSON(rows[:1])}
	issues := Attention([]models.Observation{obs, {Kind: "monitoring", CheckedAt: &now, Items: db.NewJSON(checks)}}, now)
	if len(issues) != 1 || issues[0].Severity != "needs_confirmation" {
		t.Fatal(issues)
	}
	if notices := trackIssues(&obs, report{Items: rows[:1]}, now); len(notices) > 0 {
		t.Fatal(notices)
	}
	rows[0]["state"] = "Degraded"
	if len(trackIssues(&obs, report{Items: rows[:1]}, now)) != 1 || len(trackIssues(&obs, report{Items: rows[:1]}, now)) != 0 {
		t.Fatal("incorrect notification count")
	}
	rows[0]["state"] = "Healthy"
	if len(trackIssues(&obs, report{Items: rows[:1]}, now)) != 1 {
		t.Fatal("missing recovery")
	}
}

func TestLegacyRedirectIsNeutralAndNeverGuessesURL(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
summary = dict(history=[[time.time(),40,20,1]],incidents=[],failures=["demo.test HTTP 302, expected 200"],
               heartbeat=False,workers=0,schedulers=0,routes=1,routeStats={"https://demo.test/":[2,1,3]})
def evidence(name, default):
    return summary
report, route = list(monitoring())
assert report["state"] == "Needs confirmation" and report["alerts"] == "0"
assert route["review"] == "redirect" and route["observedStatus"] == "302" and route["expectedStatus"] == "200"
summary["routeStats"]["https://demo.test/other"] = [2,1,3]
rows = list(monitoring())
assert rows[0]["state"]=="Needs confirmation"
assert rows[-1]["review"] == "redirect_paths" and not rows[-1].get("url")
assert all(r.get("review")!="redirect" for r in rows)
summary["history"][0][3]=2
summary["failures"].append("demo.test HTTP 500, expected 200")
rows=list(monitoring())
assert rows[0]["state"]=="Degraded" and rows[0]["alerts"]=="1"
assert rows[-1]["severity"]=="critical"
`)
}

func TestExpiredCertificateIsCriticalWithoutRenewalHook(t *testing.T) {
	now := time.Now()
	items := []models.Resource{{"domains": "demo.test", "days": "-1"}}
	obs := models.Observation{Kind: "certificates", CheckedAt: &now, Items: db.NewJSON(items)}
	if issues := Attention([]models.Observation{obs}, now); len(issues) != 1 || issues[0].Severity != "critical" {
		t.Fatal(issues)
	}
	if len(trackIssues(&obs, report{Items: items}, now)) != 1 || len(trackIssues(&obs, report{Items: items}, now)) != 0 {
		t.Fatal("expected one notice")
	}
}

func TestUnloadedModprobeInstanceRequiresInstalledTemplate(t *testing.T) {
	now := time.Now()
	obs := models.Observation{Kind: "systemd", CheckedAt: &now, Items: db.NewJSON([]models.Resource{
		{"name": "modprobe@sd_mod.service"},
		{"name": "queue@billing.service"},
	})}
	current := report{Items: []models.Resource{
		{"name": "modprobe@.service", "enabled": "static"},
		{"name": "queue@.service", "enabled": "static"},
	}}
	if n := reconcileInventory(&obs, &current); n != 1 {
		t.Fatalf("unexpected disappearance count %d", n)
	}
	obs.Items = db.NewJSON(current.Items)
	if issues := Attention([]models.Observation{obs}, now); len(issues) != 1 || issues[0].Check != "queue@billing.service" {
		t.Fatal(issues)
	}
	current.Items[0]["enabled"] = "masked"
	reconcileInventory(&obs, &current)
	if len(Attention([]models.Observation{obs}, now)) != 2 {
		t.Fatal("masked template should require review")
	}
}
