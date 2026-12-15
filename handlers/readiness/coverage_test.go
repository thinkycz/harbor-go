package readiness

import (
	"testing"
	"time"

	"app/models"
	"go.laravel.com/db"
)

func TestCoverageRequiresAProvenInactiveFallback(t *testing.T) {
	p := models.Project{Root: "/new", Domain: "shop.test", Owner: "site", Settings: db.NewJSON(models.Resource{"legacyRoot": "/old", "legacyRevision": "abc"})}
	old := models.Resource{"root": "/old", "current": "/old", "revision": "abc", "owner": "site"}
	live := models.Resource{"root": "/new", "sites": p.Domain, "environment": "/old/.env", "storage": "/old/storage"}
	matches := func(rows ...models.Resource) bool {
		ok, n := applicationCoverage([]models.Project{p}, rows)
		return ok && n == 1
	}
	if !matches(old, live) || matches(live) || matches(old, live, models.Resource{"root": "/other"}) {
		t.Fatal("incorrect coverage")
	}
	for _, key := range []string{"sites", "domains", "owner", "revision", "current"} {
		saved := old[key]
		old[key] = "changed"
		if matches(old, live) {
			t.Fatal(key)
		}
		old[key] = saved
	}
	live["storage"] = "/different"
	if matches(old, live) {
		t.Fatal("unverified shared storage")
	}
}

func TestRehearsalRequiresEveryNameAndLiveTimer(t *testing.T) {
	now := time.Now()
	cert := models.Resource{"simulation": now.Add(-time.Hour).Format(time.RFC3339), "fingerprint": "leaf", "timer": "Enabled", "renewal": "Certbot deploy hook", "domains": "example.test www.example.test", "localTLS": "example.test Verified · www.example.test Verified"}
	if !rehearsed(cert, now) {
		t.Fatal("valid rehearsal blocked by missing scheduled rotation")
	}
	for k, v := range map[string]string{"simulation": "", "timer": "Disabled", "renewalFailure": "failed", "localTLS": "example.test Verified", "fingerprint": "", "renewal": "Forge"} {
		old := cert[k]
		cert[k] = v
		if rehearsed(cert, now) {
			t.Fatal("accepted", k)
		}
		cert[k] = old
	}
}

func TestRetainedReleaseNeedsPinnedInactiveCheckout(t *testing.T) {
	p := models.Project{Root: "/home/site/new", Domain: "shop.test", Owner: "site", Settings: db.NewJSON(models.Resource{"legacyRoot": "/home/site/old", "legacyRevision": "abc"})}
	live := models.Resource{"root": p.Root, "sites": p.Domain, "environment": "/home/site/old/.env", "storage": "/home/site/old/storage", "retainedReleases": "prior", "owner": p.Owner, "current": p.Root + "/releases/live"}
	d := models.Deployment{Status: "success", Previous: p.Root + "/releases/prior", Candidate: live["current"]}
	rows := []models.Resource{live, {"root": "/home/site/old", "owner": "site", "current": "/home/site/old", "revision": "abc"}, {"root": "/another"}}
	if !releaseSharesData(p, d, live, rows) || releaseSharesData(p, d, live, rows[:1]) {
		t.Fatal("retained release needs verified coverage")
	}
	live["storage"] = "/home/site/other/storage"
	if releaseSharesData(p, d, live, rows) {
		t.Fatal("unrelated directory accepted")
	}
	live["storage"] = "/home/site/old/storage"
	d.Previous = p.Root + "/releases/unrelated"
	if releaseSharesData(p, d, live, rows) {
		t.Fatal("wrong rollback target")
	}
}
