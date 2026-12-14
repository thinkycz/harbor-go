package actions

import (
	"app/models"
	"go.laravel.com/db"
	"testing"
	"time"
)

func TestServerReadinessRequiresCurrentEvidence(t *testing.T) {
	now := time.Now()
	var inventory []models.Observation
	for kind, resources := range map[string][]models.Resource{
		"health":      {{"name": "host"}},
		"security":    {{"name": "UFW", "state": "Active"}},
		"runtimes":    {{"name": "nginx", "service": "active"}, {"name": "certbot", "state": "Installed"}},
		"maintenance": {{"name": "certbot.timer", "state": "active"}, {"name": "apt-daily-upgrade.timer", "state": "active"}, {"name": "System restart", "state": "No restart marker"}},
		"monitoring":  {{"name": "Monitor", "state": "Healthy"}},
	} {
		inventory = append(inventory, models.Observation{Kind: kind, Items: db.NewJSON(resources), CheckedAt: &now})
	}
	if r := ServerReadiness(inventory, nil, now); r.Status != "ready" {
		t.Fatal(r)
	}
	if r := ServerReadiness(inventory, nil, now.Add(16*time.Minute)); r.Status == "ready" {
		t.Fatal(r)
	}
	inventory[0].Issue = "incomplete"
	if r := ServerReadiness(inventory, nil, now); r.Status == "ready" {
		t.Fatal(r)
	}
	for state, want := range map[string]string{"success": "reboot_required", "running": "running", "unknown": "review_required"} {
		h := models.ServerProvision{Stage: "base", Status: state, Spec: db.NewJSON(models.Resource{"reboot": "yes"})}
		if r := ServerReadiness(inventory, []models.ServerProvision{h}, now); r.Status != want {
			t.Fatal(r)
		}
	}
}
