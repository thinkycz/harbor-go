package actions

import (
	"app/models"
	"context"
	"encoding/json"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type disposition struct {
	Host      string
	Resources map[string]string
}

func retiredResources(s models.Server) map[string]string {
	if os.Getenv("HARBOR_MODE") == "lab" {
		return nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil
	}
	path := filepath.Join(dir, "Harbor", "retired-resources.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil
	}
	raw, err := os.ReadFile(path)
	var d disposition
	if err != nil || json.Unmarshal(raw, &d) != nil || s.Host != d.Host {
		return nil
	}
	return d.Resources
}

func reconcileRetired(obs *models.Observation, policy map[string]string, data map[string]report) {
	if obs.Kind == "projects" || obs.Kind == "diagnostics" || obs.Kind == "publicHTTP" {
		for i, m := range obs.Missing.V {
			obs.Missing.V[i].Resolution = historicalResource(obs.Kind, m.NativeID, policy, data)
		}
		return
	}
	if obs.Kind != "systemCron" && obs.Kind != "certificates" {
		return
	}
	for i, item := range obs.Missing.V {
		item.Resolution = ""
		host := policy[item.NativeID]
		if host != "" && data["certificates"].Issue == "" && data["systemCron"].Issue == "" && len(data["certificates"].Items) > 0 && len(data["systemCron"].Items) > 0 {
			if strings.HasPrefix(host, "retired:") {
				item.Resolution = "Retired website · " + strings.TrimPrefix(host, "retired:")
			} else {
				for _, cert := range data["certificates"].Items {
					names := strings.Fields(cert["domains"])
					valid := slices.Contains(names, host) && cert["timer"] == "Enabled" && cert["renewal"] == "Certbot deploy hook" && cert["fingerprint"] != "" && cert["renewalFailure"] == "" && cert["review"] == ""
					for _, name := range names {
						valid = valid && slices.Contains(strings.Split(cert["localTLS"], " · "), name+" Verified")
					}
					if valid {
						item.Resolution = "Replaced by Certbot · " + host
					}
				}
			}
		}
		obs.Missing.V[i] = item
	}
}

// Retain transitions rather than duplicating the same alert on every poll.
func trackIssues(obs *models.Observation, result report, now time.Time) []string {
	var notices []string
	if obs.Kind == "monitoring" && result.Issue == "" {
		row := monitorRow(result.Items)
		if row == nil || row["state"] == "Stale" {
			return nil
		}
	}
	stamp := now.UTC().Format(time.RFC3339)
	verified := map[string]string{}
	current := map[string]string{}
	if result.Issue != "" {
		state := "Unknown"
		if result.Issue == requiresSudo {
			state = "Access required"
		}
		current["Collection"] = state
	} else {
		for _, row := range obs.Missing.V {
			status := "Needs attention"
			if row.Resolution != "" {
				status = "Retired"
			}
			current[row.NativeID] = status
		}
		for _, row := range result.Items {
			switch obs.Kind {
			case "health":
				if disk, e := strconv.ParseFloat(row["disk"], 64); e == nil && disk >= 85 {
					current["Disk space"] = "Needs attention"
				}
			case "diagnostics":
				if row["state"] == "Inaccessible" {
					current[row["name"]] = "Needs attention"
				}
			case "publicHTTP":
				if row["state"] == "Needs confirmation" {
					current[row["name"]] = "Needs confirmation"
				} else if row["state"] != "Healthy" {
					current[row["name"]] = "Critical"
				}
			case "certificates":
				if days, err := strconv.Atoi(row["days"]); err == nil && days < 0 {
					current[row["domains"]] = "Critical"
				}
				if row["renewal"] == "Certbot deploy hook" && (row["renewalFailure"] != "" || row["timer"] != "Enabled" || row["review"] != "") {
					current[row["domains"]] = "Critical"
				}
			case "monitoring":
				if url := row["url"]; url != "" {
					if row["review"] == "redirect" {
						current[url] = "Needs confirmation"
					} else if row["observedStatus"] != "" && row["observedStatus"] == row["expectedStatus"] {
						verified[url] = row["expectedStatus"]
					}
				}
				if row["severity"] == "critical" && row["detail"] != "" {
					current[row["detail"]] = "Critical"
				}
				if row["name"] == "Monitor" && row["state"] == "Degraded" {
					current["Monitor"] = "Needs attention"
				}
			case "systemd":
				if row["state"] == "failed" {
					current[row["name"]] = "Critical"
				}
			case "supervisor":
				if row["state"] != "RUNNING" && row["state"] != "DISABLED" && !(row["state"] == "STOPPED" && row["autostart"] == "false") {
					current[row["name"]] = "Needs attention"
				}
			}
		}
	}
	history := obs.IssueHistory.V
	latest := map[string]string{}
	last := map[string]models.Resource{}
	for _, event := range history {
		latest[event["name"]] = event["state"]
		last[event["name"]] = event
	}
	if result.Issue == "" {
		for name, state := range latest {
			if _, ok := current[name]; !ok && state != "Resolved" && state != "Check verified" {
				if obs.Kind == "monitoring" && state == "Needs confirmation" {
					if verified[name] != "" {
						current[name] = "Check verified"
					}
					continue
				}
				current[name] = "Resolved"
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(current)) {
		if latest[name] == current[name] {
			last[name]["lastObserved"] = stamp
			continue
		}
		if current[name] == "Critical" || latest[name] == "Critical" && current[name] == "Resolved" {
			notices = append(notices, name+" · "+current[name])
		}
		event := models.Resource{"name": name, "state": current[name], "at": stamp, "lastObserved": stamp}
		if current[name] == "Check verified" {
			event["expectedStatus"] = verified[name]
		}
		history = append(history, event)
	}
	if len(history) > 256 {
		// Keep the most recent event for each open resource across the boundary.
		keep := map[string]bool{}
		for i := len(history) - 1; i >= 0; i-- {
			name := history[i]["name"]
			if keep[name] && i < len(history)-256 {
				history[i] = nil
			}
			keep[name] = true
		}
		history = slices.DeleteFunc(history, func(v models.Resource) bool { return v == nil })
	}
	obs.IssueHistory = db.NewJSON(history)
	return notices
}

// Match a retired hostname only with explicit server policy and fresh HTTPS and checkout evidence.
func historicalResource(kind, id string, policy map[string]string, data map[string]report) string {
	if kind == "diagnostics" {
		if id == "Harbor backup" && data[kind].Issue == "" && len(data[kind].Items) > 0 {
			return "Scheduled backup check retired · review local recovery per website in Backups"
		}
		return ""
	}
	host := ""
	if kind == "projects" {
		const prefix = "/var/www/harbor-acme/"
		if !strings.HasPrefix(id, prefix) {
			return ""
		}
		host = strings.TrimPrefix(id, prefix)
	} else if kind == "publicHTTP" {
		host = policy["publicHTTP:"+id]
	}
	if host == "" || host == id || !hostname.MatchString(host) || data["publicHTTP"].Issue != "" || data["projects"].Issue != "" {
		return ""
	}
	for _, p := range data["projects"].Items {
		if p["revision"] == "" || p["root"] == id || !slices.Contains(strings.Fields(p["domains"]), host) {
			continue
		}
		for _, r := range data["publicHTTP"].Items {
			if r["name"] == host && r["state"] == "Healthy" && r["expires"] != "" {
				if kind == "projects" {
					return "ACME validation directory · website served from its application checkout"
				}
				return "Replaced by verified HTTPS route · " + host
			}
		}
	}
	return ""
}

type retirementWindow struct {
	domain           string
	created, retired time.Time
}

// A retirement receipt covers only resources removed by delete.py. Databases
// and certificate files are retained and must still alert if they disappear.
func retirementWindows(ctx context.Context, server int64) (map[string]retirementWindow, error) {
	ops, err := model.Query[models.Operation]().WhereEq("server_id", server).WhereEq("kind", "Delete from server").WhereEq("status", "success").Get(ctx)
	if err != nil || len(ops) == 0 {
		return nil, err
	}
	drafts, err := model.Query[models.Provision]().WhereEq("server_id", server).WhereEq("status", "complete").Get(ctx)
	if err != nil {
		return nil, err
	}
	return matchedRetirements(ops, drafts), nil
}

func matchedRetirements(ops []models.Operation, drafts []models.Provision) map[string]retirementWindow {
	receipts := map[string]models.Operation{}
	for _, op := range ops {
		receipts[op.Summary] = op
	}
	windows := map[string]retirementWindow{}
	for _, draft := range drafts {
		op, ok := receipts["Site retired. Recovery files in /var/lib/harbor/projects/"+draft.Token+"/retired"]
		if !ok || op.FinishedAt == nil || op.Target != draft.Spec.V.Name || draft.CreatedAt.IsZero() {
			continue
		}
		project, _ := newProject(draft.Spec.V)
		window := retirementWindow{project.Domain, draft.CreatedAt, *op.FinishedAt}
		add := func(key string) {
			if windows[key].retired.Before(window.retired) {
				windows[key] = window
			}
		}
		add("projects:" + project.Root)
		add("publicHTTP:" + project.Domain)
		for link, scope := range project.Links.V {
			if scope != "exclusive" {
				continue
			}
			kind, id, _ := strings.Cut(link, ":")
			switch kind {
			case "nginx", "systemd", "projectCron":
				add(link)
			case "managed":
				add("systemd:" + id)
			}
		}
	}
	return windows
}

func (w retirementWindow) covers(seen time.Time) bool {
	return w.domain != "" && !seen.Before(w.created) && !seen.After(w.retired)
}
