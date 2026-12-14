package actions

import (
	"app/models"
	"strconv"
	"strings"
	"time"
)

type Issue struct {
	Check     string   `json:"check"`
	Detail    string   `json:"detail"`
	Tab       string   `json:"tab"`
	Next      string   `json:"nextAction"`
	Resources []string `json:"resources,omitempty"`
}

func Attention(rows []models.Observation, now time.Time) []Issue {
	issues := []Issue{}
	restricted := []string{}
	outdated := []string{}
	add := func(name, detail, tab, action string) { issues = append(issues, Issue{name, detail, tab, action, nil}) }
	for _, o := range rows {
		stale := o.CheckedAt == nil || now.Sub(*o.CheckedAt) > 15*time.Minute
		if o.Issue == requiresSudo || o.Issue == "Noninteractive sudo denied" {
			if stale {
				restricted = append(restricted, o.Kind)
			}
			continue
		}
		if stale && o.Issue == "" {
			outdated = append(outdated, o.Kind)
			continue
		}
		if o.Issue != "" {
			add(o.Kind, "Current data unavailable. Verify SSH access and refresh this check.", "overview", "Scan server")
			continue
		}
		for _, m := range o.Missing.V {
			if m.Resolution != "" {
				continue
			}
			tab := map[string]string{"systemd": "services", "supervisor": "services", "certificates": "certificates", "nginx": "websites", "projects": "websites", "mysql": "databases", "postgresql": "databases"}[o.Kind]
			if strings.Contains(strings.ToLower(o.Kind), "cron") {
				tab = "scheduler"
			}
			if tab == "" {
				tab = "overview"
			}
			add(m.NativeID, "Previously observed in "+o.Kind+". Verify whether this resource is still required.", tab, "Review inventory")
		}
		for _, v := range o.Items.V {
			switch o.Kind {
			case "diagnostics":
				if v["name"] == "Management helper" && v["state"] == "Inaccessible" {
					add(v["name"], "Management checks could not run. Verify access before making server changes.", "overview", "Scan server")
				}
			case "health":
				if disk, e := strconv.ParseFloat(v["disk"], 64); e == nil && disk >= 85 {
					add("Disk space is running low", v["disk"]+"% used. A full disk can interrupt deployments.", "maintenance", "Review disk usage")
				}
			case "systemd":
				if v["state"] == "failed" {
					add(v["name"], "Service failed. Inspect its logs before restarting.", "services", "Review service")
				}
			case "supervisor":
				if v["state"] != "RUNNING" {
					add(v["name"], "Worker is not running. Verify queued jobs and worker logs.", "services", "Review worker")
				}
			case "monitoring":
				if v["name"] == "Monitor" && v["state"] != "Healthy" || strings.HasPrefix(v["name"], "Incident") && v["detail"] != "" {
					add(v["name"], "Check recent monitoring samples and affected services. "+v["detail"], "monitoring", "Investigate")
				}
			case "publicHTTP":
				if v["state"] != "Healthy" {
					add(v["name"], "Website health check failed. Verify HTTPS and application logs.", "monitoring", "Review incident")
				}
			case "certificates":
				if v["renewal"] == "Certbot deploy hook" && (v["simulation"] == "" || v["renewalFailure"] != "" || v["timer"] != "Enabled" || v["review"] != "") {
					add(v["domains"], "Verify renewal evidence, scheduling and served names.", "certificates", "Review renewal")
				}
			}
		}
	}
	if len(outdated) > 0 {
		issues = append(issues, Issue{"Inventory out of date", "Refresh to verify website health and service status.", "overview", "Scan server", outdated})
	}
	if len(restricted) > 0 {
		issues = append(issues, Issue{"administrator", "Unlock for fresh database and schedule checks. Previous results are retained.", "overview", "Unlock and scan", restricted})
	}
	return issues
}

// A checkout without a route can belong to a managed domain's former layout.
func ClassifyCheckouts(rows []models.Resource, projects []models.Project) {
	for _, r := range rows {
		if r["domains"] != "" || r["sites"] != "" || r["name"] == "" {
			continue
		}
		for _, p := range projects {
			if p.Domain == r["name"] && p.Root != r["root"] && p.Owner == r["owner"] && p.Settings.V["current"] != "" {
				r["history"] = "Unrouted checkout of " + p.Domain
				break
			}
		}
	}
}
