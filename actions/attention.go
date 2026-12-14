package actions

import (
	"app/models"
	"strconv"
	"strings"
	"time"
)

type Issue struct {
	Severity  string   `json:"severity"`
	Check     string   `json:"check"`
	Detail    string   `json:"detail"`
	Tab       string   `json:"tab"`
	Next      string   `json:"nextAction"`
	Resources []string `json:"resources,omitempty"`
}

func Attention(rows []models.Observation, now time.Time) []Issue {
	issues := []Issue{}
	redirects := map[string]bool{}
	for _, o := range rows {
		if o.Kind == "monitoring" && o.Issue == "" && o.CheckedAt != nil && now.Sub(*o.CheckedAt) <= 15*time.Minute {
			for _, check := range o.Items.V {
				if check["review"] == "redirect" {
					redirects[check["url"]] = true
				}
			}
		}
	}
	restricted := []string{}
	outdated := []string{}
	add := func(name, detail, tab, action string) {
		issues = append(issues, Issue{"warning", name, detail, tab, action, nil})
	}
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
					issues[len(issues)-1].Severity = "critical"
				}
			case "supervisor":
				if v["state"] != "RUNNING" && v["state"] != "DISABLED" && !(v["state"] == "STOPPED" && v["autostart"] == "false") {
					add(v["name"], "Worker is not running. Verify queued jobs and worker logs.", "services", "Review worker")
				}
			case "monitoring":
				if v["review"] == "redirect_paths" {
					add("Review redirect", v["detail"], "monitoring", "Edit check")
					issues[len(issues)-1].Severity = "needs_confirmation"
				}
				if v["review"] == "redirect" {
					add(v["url"], "HTTP "+v["observedStatus"]+" redirects visitors. This check expects HTTP "+v["expectedStatus"]+".", "monitoring", "Confirm redirect")
					issues[len(issues)-1].Severity = "needs_confirmation"
				}
				if v["name"] == "Monitor" && v["state"] == "Stale" {
					outdated = append(outdated, "monitoring")
				}
				if (v["name"] == "Monitor" && v["state"] == "Degraded" && len(o.Items.V) == 1) || (strings.HasPrefix(v["name"], "Incident") && v["detail"] != "") {
					add(v["name"], "Check recent monitoring samples and affected services. "+v["detail"], "monitoring", "Investigate")
					if v["severity"] == "critical" {
						issues[len(issues)-1].Severity = "critical"
					}
				}
			case "publicHTTP":
				if v["state"] == "Needs confirmation" {
					url := v["scheme"] + "://" + v["name"] + "/"
					if !redirects[url] {
						add(url, "The public check saw HTTP "+v["status"]+". Verify the redirect against the server monitor.", "monitoring", "Review redirect")
						issues[len(issues)-1].Severity = "needs_confirmation"
					}
					continue
				}
				if v["state"] != "Healthy" {
					add(v["name"], "Website health check failed. Verify HTTPS and application logs.", "monitoring", "Review incident")
					if strings.HasPrefix(v["status"], "5") || v["state"] == "Inaccessible" {
						issues[len(issues)-1].Severity = "critical"
					}
				}
			case "certificates":
				if days, err := strconv.Atoi(v["days"]); err == nil && days < 0 {
					add(v["domains"], "Certificate expired. Check renewal and verify the certificate served by this website.", "certificates", "Review certificate")
					issues[len(issues)-1].Severity = "critical"
					continue
				}
				if v["renewal"] == "Certbot deploy hook" && (v["simulation"] == "" || v["renewalFailure"] != "" || v["timer"] != "Enabled" || v["review"] != "") {
					add(v["domains"], "Verify renewal evidence, scheduling and served names.", "certificates", "Review renewal")
				}
			}
		}
	}
	if len(outdated) > 0 {
		issues = append(issues, Issue{"unknown", "Inventory out of date", "Refresh to verify website health and service status.", "overview", "Scan server", outdated})
	}
	if len(restricted) > 0 {
		issues = append(issues, Issue{"waiting", "administrator", "Unlock for fresh database and schedule checks. Previous results are retained.", "overview", "Unlock and scan", restricted})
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
