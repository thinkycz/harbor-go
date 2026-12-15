package readiness

import (
	"app/models"
	"app/services"
	"go.laravel.com/db"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDesktopOfflineProofRequiresContainedSamples(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HARBOR_DATA_DIR", dir)
	m := models.Resource{"healthySince": "500", "history": "[[1000,1,1,0],[1900,1,1,0],[2800,1,1,0],[3700,1,1,0],[4600,1,1,0]]", "checked": "4600", "state": "Healthy", "observing": "yes", "routes": "14", "alerts": "0"}
	now := time.Unix(5000, 0)
	read := func(interval string) bool {
		if err := os.WriteFile(filepath.Join(dir, "desktop-intervals.json"), []byte(interval), 0600); err != nil {
			t.Fatal(err)
		}
		var r Report
		r.continuity(&Group{}, m, nil, now, true)
		return r.Observation.OfflineVerified
	}
	for _, raw := range []string{"[]", "[[999]]", "[[999,5001]]", "[[1001,4700]]", "[[999,4599]]", "[[999,1800],[2000,4700]]"} {
		if read(raw) {
			t.Fatal(raw)
		}
	}
	if !read("[[999,4700]]") {
		t.Fatal("missing matched hour")
	}
	m["healthySince"] = "1200"
	if read("[[999,4700]]") {
		t.Fatal("changed scope inherited old evidence")
	}
	m["healthySince"] = "500"
	m["history"] = strings.Replace(m["history"], "1900", "1901", 1)
	if read("[[999,4700]]") {
		t.Fatal("gap over 15 minutes")
	}
	m["checked"] = "605300"
	var r Report
	r.continuity(&Group{}, m, nil, time.Unix(605300, 0), true)
	if !r.Observation.Verified {
		t.Fatal("seven-day interval was not recognized")
	}
}
func TestStaticRestoreRequiresMatchingContent(t *testing.T) {
	p := models.Project{Kind: "Static site", Root: "/site", Domain: "site.test", Owner: "owner", Settings: db.NewJSON(models.Resource{"current": "/site/releases/one"})}
	rev := strings.Repeat("a", 40)
	live := models.Resource{"revision": rev, "current": p.Settings.V["current"], "type": p.Kind, "owner": p.Owner, "storage": "Missing", "environment": "Missing", "staticTree": strings.Repeat("b", 64)}
	inv := map[string][]models.Resource{"systemd": {{"name": "test"}}, "systemCron": {{"directory": "/other"}}, "supervisor": {{"directory": "/other"}}, "nginx": {{"state": "Enabled", "root": "/site/current", "domains": p.Domain}}}
	if !staticOnly(p, live, inv) {
		t.Fatal("standalone site")
	}
	live["staticOnly"] = "yes"
	b := Recovery{Scope: "Release files", Readable: true, Key: true, Verified: "test", staticTree: live["staticTree"]}
	b.components(p, "id", rev, live, nil, time.Now())
	if !b.Components[7].Passed || b.Components[1].Status != "not_applicable" {
		t.Fatal(b)
	}
	live["staticTree"] = strings.Repeat("c", 64)
	b.components(p, "id", rev, live, nil, time.Now())
	if b.Components[7].Passed {
		t.Fatal("changed content accepted")
	}
	inv["supervisor"][0]["directory"] = "/site/current"
	if staticOnly(p, live, inv) {
		t.Fatal("active worker missed")
	}
}
func TestMonitoringMaintenanceSeparatesRoutineEvidence(t *testing.T) {
	var r Report
	inv := map[string][]models.Resource{"maintenance": {{"name": "System restart", "state": "No restart marker"}, {"name": "Package upgrades", "state": "0 in local apt index"}}}
	r.analyze(models.Server{}, nil, inv, models.Resource{}, time.Now())
	if len(r.Insights.Maintenance)+len(r.Insights.Incidents) != 0 {
		t.Fatal(r.Insights)
	}
	inv["maintenance"][0]["state"] = "Requested"
	r.analyze(models.Server{}, nil, inv, models.Resource{"history": "[[1000,20,10,0],[5000,30,10,0]]"}, time.Now())
	if len(r.Insights.Maintenance) != 2 {
		t.Fatal(r.Insights)
	}
}

func TestPrivateEvidenceDoesNotReplaceDatabaseOrProveBoot(t *testing.T) {
	now := time.Now().UTC()
	s := models.Server{ID: 1}
	p := models.Project{ID: 5, Kind: "Laravel PHP", Domain: "fixture.test"}
	live := models.Resource{"current": "/site/releases/one", "revision": "abcdef", "fileGeneration": "one"}
	f := services.LocalBackup{SiteFiles: true, Key: true, Created: now.Add(-time.Hour), File: "20261214T130000Z-project-5-sitefiles-fixture.tar.gz.age"}
	f.Project = p.ID
	f.Verified = now.Format(time.RFC3339)
	f.Site = &services.SiteProof{Binding: services.SiteBinding(s, p, live), Entry: true, Uploads: true, Environment: true, ApplicationKey: true, Worker: true, Schedule: true}
	read := func() Recovery {
		b := recovery(p, []services.LocalBackup{f}, true, now)
		b.components(p, "id", "", live, nil, now)
		b.siteFiles(s, p, live, []services.LocalBackup{f}, now)
		return b
	}
	b := read()
	if b.Latest != nil || b.Components[1].Passed || !b.Components[2].Passed || !b.Components[3].Passed || b.Components[4].Passed || !b.Components[5].Passed || !b.Components[6].Passed || b.Components[7].Passed {
		t.Fatal(b)
	}
	live["fileGeneration"] = "two"
	if read().Components[2].Status != "outdated" {
		t.Fatal("old configuration marked verified")
	}
	f.Key = false
	if read().Components[2].Status != "unavailable" {
		t.Fatal("missing key marked verified")
	}
}

func TestPendingReviewsDoNotClaimSuccess(t *testing.T) {
	now := time.Now()
	g := Group{ID: 5, Name: "Shop", Scope: "site"}
	g.review("recovery", "Rollback and shared files verified", "release", nil, now)
	g.review("resources", "Application data, workers and schedules verified", "current", []models.HandoverCheck{{ProjectID: 5, Criterion: "resources", Scope: "old", Reference: "Runtime verified", CreatedAt: now}}, now)
	for _, c := range g.Checks {
		if c.Passed || strings.Contains(c.Label, "verified") {
			t.Fatal(c)
		}
	}
	r := Report{Groups: []Group{g}}
	r.analyze(models.Server{}, nil, nil, nil, now)
	if len(r.Insights.Maintenance) != 2 || r.Insights.Maintenance[0].URL != "/projects/5?tab=deployments" || strings.Contains(r.Insights.Maintenance[1].Detail, "Runtime verified") {
		t.Fatal(r.Insights)
	}
	g.add("database", "Database permissions", false, "Review")
	r = Report{Groups: []Group{g}}
	r.analyze(models.Server{}, nil, nil, nil, now)
	if len(r.Insights.Attention) != 1 || len(r.Insights.Maintenance) != 1 || r.Insights.Attention[0].URL != "/projects/5?tab=databases" {
		t.Fatal(r.Insights)
	}
}

func TestWorkerExclusionRequiresInventory(t *testing.T) {
	p := models.Project{Kind: "Laravel PHP", Owner: "demo", Root: "/home/demo/site"}
	inv := map[string][]models.Resource{"systemd": {{"name": "cron.service"}}}
	if noManagedWorker(p, inv) {
		t.Fatal("missing supervisor inventory")
	}
	inv["supervisor"] = []models.Resource{{"directory": p.Root + "-other/current"}}
	if !noManagedWorker(p, inv) {
		t.Fatal("different site matched")
	}
	inv["systemd"][0]["name"] = "harbor-demo-worker-0.service"
	if noManagedWorker(p, inv) {
		t.Fatal("missed worker unit")
	}
	inv["systemd"][0]["name"] = "cron.service"
	inv["supervisor"][0]["directory"] = p.Root + "/current/"
	if noManagedWorker(p, inv) {
		t.Fatal("missed supervisor worker")
	}
}
