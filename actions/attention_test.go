package actions

import (
	"app/models"
	"go.laravel.com/db"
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
