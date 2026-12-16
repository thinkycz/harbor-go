package actions

import (
	"app/models"
	"go.laravel.com/db"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRetireOnlyMatchedHealthyLineage(t *testing.T) {
	obs := models.Observation{Kind: "systemCron", Missing: db.NewJSON([]models.MissingResource{{NativeID: "old"}, {NativeID: "unknown"}})}
	proof := models.Resource{"domains": "app.test", "timer": "Enabled", "fingerprint": "123", "renewal": "Certbot deploy hook", "localTLS": "app.test Verified"}
	data := map[string]report{"certificates": {Items: []models.Resource{proof}}, "systemCron": {Items: []models.Resource{{"name": "active"}}}}
	policy := map[string]string{"old": "app.test"}
	reconcileRetired(&obs, policy, data)
	if obs.Missing.V[0].Resolution == "" || obs.Missing.V[1].Resolution != "" {
		t.Fatal(obs)
	}
	data["certificates"] = report{Issue: "permission denied"}
	reconcileRetired(&obs, policy, data)
	if obs.Missing.V[0].Resolution != "" {
		t.Fatal("masked failed scan")
	}
}
func TestDetectOnlyReadsSafeProjectFields(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Developer", "web")
	for name, data := range map[string]string{".git/config": "[remote \"origin\"]\n url = git@example.test:demo/web.git\n", ".git/HEAD": "ref: refs/heads/main", ".git/refs/heads/main": "0123456789012345678901234567890123456789", "index.html": "ok", "harbor.yaml": "version: 1\ndomain: app.test\n"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, e := Detect(dir, 1, "")
	if e != nil || d.Spec.Domain != "app.test" || d.Spec.Kind != "Static site" {
		t.Fatal(d, e)
	}
	if err := os.WriteFile(filepath.Join(dir, "harbor.yaml"), []byte("version: 1\ncommand: arbitrary"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e = Detect(dir, 1, ""); e == nil {
		t.Fatal("accepted arbitrary input")
	}
}

func TestIncidentSurvivesFailedScanAndReopens(t *testing.T) {
	obs := models.Observation{Kind: "publicHTTP"}
	now := time.Now()
	down := report{Items: []models.Resource{{"name": "site.test", "state": "Degraded"}}}
	trackIssues(&obs, down, now)
	trackIssues(&obs, down, now)
	trackIssues(&obs, report{Issue: "timeout"}, now)
	if len(obs.IssueHistory.V) != 2 || obs.IssueHistory.V[0]["state"] != "Critical" {
		t.Fatal(obs.IssueHistory)
	}
	trackIssues(&obs, report{Items: []models.Resource{{"name": "site.test", "state": "Healthy"}}}, now)
	trackIssues(&obs, down, now)
	if len(obs.IssueHistory.V) != 5 || obs.IssueHistory.V[4]["state"] != "Critical" {
		t.Fatal(obs.IssueHistory)
	}
}

func TestRedirectReviewHistoryRequiresFreshVerification(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	obs := models.Observation{Kind: "monitoring"}
	monitor := models.Resource{"name": "Monitor", "state": "Needs confirmation"}
	check := models.Resource{"url": "https://demo.test/account", "review": "redirect", "observedStatus": "302", "expectedStatus": "200"}
	sample := report{Items: []models.Resource{monitor, check}}
	for i := range 2 {
		if len(trackIssues(&obs, sample, now.Add(time.Duration(i)*time.Minute))) != 0 {
			t.Fatal("unexpected notification")
		}
	}
	if h := obs.IssueHistory.V; len(h) != 1 || h[0]["lastObserved"] != now.Add(time.Minute).Format(time.RFC3339) {
		t.Fatal(h)
	}
	check["review"] = ""
	check["expectedStatus"] = "302"
	monitor["state"] = "Stale"
	trackIssues(&obs, sample, now.Add(2*time.Minute))
	if len(obs.IssueHistory.V) != 1 {
		t.Fatal(obs.IssueHistory)
	}
	monitor["state"] = "Healthy"
	if len(trackIssues(&obs, sample, now.Add(3*time.Minute))) != 0 {
		t.Fatal("configuration verification sent recovery")
	}
	if h := obs.IssueHistory.V; len(h) != 2 || h[1]["state"] != "Check verified" || h[1]["expectedStatus"] != "302" {
		t.Fatal(h)
	}
}

func TestRetirementCoversOnlyDedicatedResourcesDuringSiteLifetime(t *testing.T) {
	now := time.Now()
	spec := models.Plan{Name: "demo", Owner: "demo", Domain: "demo.test", Root: "/var/www/demo/demo", Kind: "Laravel PHP", Workers: 1, Mailpit: true, Database: true, TLS: true}
	draft := models.Provision{Token: "receipt", CreatedAt: now.Add(-time.Hour), Spec: db.NewJSON(spec)}
	op := models.Operation{Target: "demo", Summary: "Site retired. Recovery files in /var/lib/harbor/projects/receipt/retired", FinishedAt: &now}
	windows := matchedRetirements([]models.Operation{op}, []models.Provision{draft})
	for _, key := range []string{"projects:" + spec.Root, "nginx:demo.test", "publicHTTP:demo.test", "systemd:harbor-demo-mailpit.service", "systemd:harbor-demo-worker-0.service"} {
		w := windows[key]
		if !w.covers(now.Add(-time.Minute)) || w.covers(now.Add(time.Second)) || w.covers(now.Add(-2*time.Hour)) {
			t.Fatal(key, w)
		}
	}
	for _, key := range []string{"mysql:demo", "certificates:demo.test", "systemd:harbor-demo-worker-1.service", "nginx:other.test"} {
		if windows[key].covers(now) {
			t.Fatal(key)
		}
	}
	draft.Token = "unrelated"
	if len(matchedRetirements([]models.Operation{op}, []models.Provision{draft})) != 0 {
		t.Fatal("unmatched receipt")
	}
}
