package actions

import (
	"app/models"
	"time"
)

type ReadinessCheck struct {
	Label string `json:"label"`
	State string `json:"state"`
	Tab   string `json:"tab"`
}
type Readiness struct {
	Status string           `json:"status"`
	Next   string           `json:"nextAction"`
	Checks []ReadinessCheck `json:"checks"`
}

func ServerReadiness(inventory []models.Observation, history []models.ServerProvision, now time.Time) Readiness {
	r := Readiness{Status: "ready", Next: "Check website requirements before deployment."}
	items := map[string]map[string]models.Resource{}
	for _, o := range inventory {
		if o.CheckedAt == nil || o.CheckedAt.After(now) || now.Sub(*o.CheckedAt) > 15*time.Minute || o.Issue != "" {
			continue
		}
		items[o.Kind] = map[string]models.Resource{}
		for _, v := range o.Items.V {
			items[o.Kind][v["name"]] = v
		}
	}
	add := func(label, tab, state, want string) {
		if state == want {
			state = "Verified"
		} else {
			if state == "" {
				state = "Scan required"
			}
			r.Status = "verification_required"
			r.Next = "Refresh inventory and review outstanding checks. Use administrator access for protected checks."
		}
		r.Checks = append(r.Checks, ReadinessCheck{label, state, tab})
	}
	health := ""
	if len(items["health"]) > 0 {
		health = "current"
	}
	add("SSH inventory", "overview", health, "current")
	add("Firewall", "security", items["security"]["UFW"]["state"], "Active")
	add("nginx", "software", items["runtimes"]["nginx"]["service"], "active")
	add("Certbot", "software", items["runtimes"]["certbot"]["state"], "Installed")
	add("Certificate renewal", "maintenance", items["maintenance"]["certbot.timer"]["state"], "active")
	add("Upgrade timer", "maintenance", items["maintenance"]["apt-daily-upgrade.timer"]["state"], "active")
	add("Monitoring", "monitoring", items["monitoring"]["Monitor"]["state"], "Healthy")
	add("Restart", "maintenance", items["maintenance"]["System restart"]["state"], "No restart marker")
	for i, h := range history {
		if i == 0 && h.Status != "success" {
			r.Status = "review_required"
			r.Next = "Check the last operation in Activity and verify the host before resuming in Software."
			if h.Status == "running" {
				r.Status = "running"
				r.Next = "Follow progress in Activity. Verify the last completed step if interrupted."
			}
			break
		}
		switch h.Stage {
		case "bootstrap", "refresh", "base", "recover", "reboot":
			if h.Status != "success" || h.Stage == "bootstrap" || h.Stage == "refresh" {
				r.Status = "setup_pending"
				r.Next = "Review the next fresh server step in Software."
			} else if h.Stage != "reboot" && h.Spec.V["reboot"] == "yes" {
				r.Status = "reboot_required"
				r.Next = "Review the reboot separately in Software and verify reconnection."
			}
			return r
		}
	}
	return r
}
