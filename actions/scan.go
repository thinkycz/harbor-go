package actions

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/ops"
	"app/services"
)

//go:embed remote/scan.py
var scanBody string

var scanScript = ops.RenewalProof + "\n" + catalogReaders + "\n" + scanBody

var collectors = []string{"health", "runtimes", "nginx", "projects", "systemd", "supervisor", "cron", "rootCron", "projectCron", "systemCron", "certificates", "mysql", "postgresql", "diagnostics", "publicHTTP", "backups", "monitoring", "maintenance", "security"}

type report struct {
	Items []models.Resource `json:"items"`
	Issue string            `json:"issue"`
}

func nativeID(kind string, item models.Resource) string {
	if (kind == "cron" || kind == "rootCron" || kind == "projectCron") && item["identity"] != "" {
		return item["identity"]
	}
	if kind == "projects" {
		return item["root"]
	}
	return item["name"]
}

func reconcileInventory(obs *models.Observation, result *report) int {
	if obs.Kind == "health" || obs.Kind == "backups" || obs.Kind == "monitoring" || obs.Kind == "security" || obs.Kind == "maintenance" || result.Issue != "" {
		return 0
	}
	seen := make(map[string]bool, len(result.Items))
	for _, item := range result.Items {
		id := nativeID(obs.Kind, item)
		if id == "" || seen[id] {
			result.Issue = "Missing or duplicate resource identity. Review the collector."
			return 0
		}
		seen[id] = true
	}
	if obs.CheckedAt == nil {
		return 0
	}
	missing := slices.DeleteFunc(obs.Missing.V, func(old models.MissingResource) bool { return seen[old.NativeID] })
	count := 0
	for _, old := range obs.Items.V {
		id := nativeID(obs.Kind, old)
		if obs.Kind == "systemd" && strings.HasPrefix(id, "harbor-web-") {
			continue
		}
		if id != "" && !seen[id] {
			missing = append(missing, models.MissingResource{NativeID: id, LastSeen: *obs.CheckedAt})
			seen[id] = true
			count++
		}
	}
	slices.SortFunc(missing, func(a, b models.MissingResource) int { return strings.Compare(a.NativeID, b.NativeID) })
	obs.Missing = db.NewJSON(missing)
	if obs.Kind == "systemd" && result.Issue == "" {
		for i, m := range obs.Missing.V {
			obs.Missing.V[i].Resolution = ""
			for _, unit := range result.Items {
				switch {
				case strings.HasPrefix(m.NativeID, "modprobe@") && m.NativeID != "modprobe@.service" && unit["name"] == "modprobe@.service" && unit["enabled"] == "static":
					// systemd unloads one-shot module loader instances after boot.
					obs.Missing.V[i].Resolution = "Module loader instance unloaded · static template installed"
				case unit["state"] == "active" && unit["enabled"] == "enabled" && unit["name"] == "snap."+strings.TrimSuffix(m.NativeID, ".service")+"."+m.NativeID:
					obs.Missing.V[i].Resolution = "Active Snap service · " + unit["name"]
				default:
					continue
				}
				if m.LastSeen.Equal(*obs.CheckedAt) && count > 0 {
					count--
				}
				break
			}
		}
	}
	return count
}

func QueueScan(ctx context.Context, s models.Server) (models.Operation, error) {
	var op models.Operation
	err := db.Transaction(ctx, func(ctx context.Context) error {
		var err error
		op, err = model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereEq("kind", "Server scan").WhereIn("status", []string{"queued", "running"}).First(ctx)
		if !db.IsNotFound(err) {
			return err
		}
		op = models.Operation{Kind: "Server scan", ServerID: s.ID, Target: s.Name, Status: "queued"}
		return model.Create(ctx, &op)
	})
	return op, err
}

func Startup(ctx context.Context) error {
	_, err := model.Query[models.Operation]().WhereEq("kind", "Server scan").WhereEq("status", "running").Update(ctx, db.Values{"status": "failed", "summary": "Scan interrupted. Run another scan.", "finished_at": date.Now(ctx)})
	if err != nil {
		return err
	}
	_, err = model.Query[models.Operation]().WhereEq("status", "running").WhereNotIn("kind", []string{"Deploy", "Rollback"}).Update(ctx, db.Values{"status": "unknown", "summary": "Interrupted. Verify the remote state before retrying."})
	if err != nil {
		return err
	}
	servers, err := model.Query[models.Server]().Get(ctx)
	if err != nil {
		return err
	}
	for _, s := range servers {
		if _, err := QueueScan(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

func NextScan(ctx context.Context) error {
	op, err := model.Query[models.Operation]().WhereEq("kind", "Server scan").WhereEq("status", "queued").OrderBy("id").First(ctx)
	if db.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	s, err := model.Find[models.Server](ctx, op.ServerID)
	if err != nil {
		return err
	}
	now := date.Now(ctx)
	op.StartedAt = &now
	op.Status = "running"
	if err := model.Save(ctx, &op); err != nil {
		return err
	}
	ctx = services.BeginScan(ctx, s.ID, op.ID, "Refresh "+s.Name)
	services.Stage(ctx, "Reading server resources and websites over SSH")
	err = scan(ctx, s, &op)
	if err != nil {
		op.Status = "failed"
		op.Summary = "Failed to store scan results."
		if ctx.Err() != nil {
			op.Summary = "Scan interrupted. Refresh to verify the server."
		}
	}
	finished := date.Now(ctx)
	op.FinishedAt = &finished
	if saveErr := model.Save(ctx, &op); saveErr != nil {
		services.Finish(ctx, saveErr)
		return saveErr
	}
	services.Milestone(ctx, op.Status, map[string]string{"failed": "Refresh failed · check SSH access", "warning": op.Summary, "success": "Server inventory updated"}[op.Status])
	return err
}

func RefreshHealth(ctx context.Context, s models.Server) error {
	return scan(ctx, s, nil)
}

func scan(ctx context.Context, s models.Server, op *models.Operation) error {
	kinds := collectors
	if op == nil {
		kinds = kinds[:1]
	}
	svc := services.From(ctx)
	unlocked := op != nil && svc.Administrator.Status(s) == "unlocked"
	out, err := svc.Remote(ctx, s, scanScript, map[string]bool{"healthOnly": op == nil, "unlocked": unlocked})
	var data map[string]report
	failure := ""
	if err != nil {
		failure = err.Error()
	} else if len(out) > 4<<20 || json.Unmarshal(out, &data) != nil {
		failure = "Invalid scan response"
	}
	if _, basic := data["basic"]; basic {
		for _, kind := range kinds {
			if _, present := data[kind]; !present {
				data[kind] = report{Issue: "Install Python 3 for full discovery"}
			}
		}
	} else if op != nil && failure == "" {
		if unlocked {
			services.Stage(ctx, "Checking protected databases and scheduled jobs")
			readCatalogs(ctx, s, data)
		}
		if sites, ok := data["nginx"]; ok {
			services.Stage(ctx, "Checking HTTPS and certificate expiry")
			data["publicHTTP"] = publicChecks(ctx, sites)
			applyExpectations(data["publicHTTP"].Items, data["monitoring"].Items)
		}
	}
	// Closing the desktop must not turn a cancelled refresh into a failed SSH inventory.
	if err := ctx.Err(); err != nil {
		return err
	}
	policy := retiredResources(s)
	var notices []string
	err = db.Transaction(ctx, func(ctx context.Context) error {
		var retired map[string]retirementWindow
		if op != nil {
			windows, e := retirementWindows(ctx, s.ID)
			if e != nil {
				return e
			}
			retired = windows
		}
		now := date.Now(ctx)
		warnings := 0
		locked := 0
		degraded := 0
		disappeared := 0
		for _, kind := range kinds {
			result, ok := data[kind]
			if !ok || kind == "health" && len(result.Items) != 1 && result.Issue == "" {
				result.Issue = "Missing scan result"
			}
			if failure != "" {
				result.Issue = failure
			}
			obs, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereEq("kind", kind).First(ctx)
			if err != nil && !db.IsNotFound(err) {
				return err
			}
			obs.ServerID = s.ID
			obs.Kind = kind
			if kind == "publicHTTP" {
				previous := map[string]string{}
				for _, v := range obs.Items.V {
					previous[v["name"]] = v["lastSuccess"]
				}
				for _, v := range result.Items {
					if v["lastSuccess"] == "" {
						v["lastSuccess"] = previous[v["name"]]
					}
				}
			}
			if kind == "monitoring" && result.Issue == "" {
				retainSamples(obs.Items.V, result.Items)
			}
			removed := reconcileInventory(&obs, &result)
			if result.Issue == "" {
				reconcileRetired(&obs, policy, data)
				for i := range obs.Missing.V {
					m := &obs.Missing.V[i]
					resolved := kind != "systemd" && m.Resolution != ""
					if w := retired[kind+":"+m.NativeID]; m.Resolution == "" && w.covers(m.LastSeen) {
						m.Resolution = "Retired website · " + w.domain
						resolved = true
					}
					if resolved && obs.CheckedAt != nil && m.LastSeen.Equal(*obs.CheckedAt) && removed > 0 {
						removed--
					}
				}
			}
			obs.Issue = result.Issue
			step := models.Step{Name: kind, Status: "success", At: now, Detail: fmt.Sprintf("%d found", len(result.Items))}
			if result.Issue == "" {
				if kind == "publicHTTP" || kind == "diagnostics" || kind == "monitoring" {
					for _, v := range result.Items {
						if v["state"] == "Degraded" || v["state"] == "Inaccessible" && (kind == "publicHTTP" || v["name"] == "Management helper") {
							degraded++
							step.Status = "warning"
							step.Detail += " · " + v["name"] + " needs attention"
						}
					}
				}
				disappeared += removed
				if removed > 0 {
					step.Detail += fmt.Sprintf(" · %d no longer observed", removed)
					step.Status = "warning"
				}
				obs.CheckedAt = &now
				obs.Items = db.NewJSON(result.Items)
			} else if result.Issue == requiresSudo {
				locked++
				step.Status = "requires sudo"
				step.Detail = "Unlock sudo and scan again."
				if obs.CheckedAt != nil {
					step.Detail += " Last verified results retained."
				}
			} else {
				warnings++
				step.Status = "failed"
				step.Detail = result.Issue
			}
			notices = append(notices, trackIssues(&obs, result, now)...)
			if op != nil {
				op.Steps.V = append(op.Steps.V, step)
			}
			save := model.Save[models.Observation]
			if obs.ID == 0 {
				save = model.Create[models.Observation]
			}
			if err := save(ctx, &obs); err != nil {
				return err
			}
		}
		if op != nil {
			op.Status = "success"
			op.Summary = "Inventory refreshed"
			if warnings != 0 {
				op.Status = "warning"
				op.Summary = fmt.Sprintf("%d checks unavailable", warnings)
			}
			if locked > 0 {
				op.Summary += fmt.Sprintf(" · %d private checks available after unlock", locked)
			}
			if degraded > 0 {
				op.Status = "warning"
				op.Summary += fmt.Sprintf(" · %d capabilities or routes need attention", degraded)
			}
			if disappeared > 0 {
				op.Status = "warning"
				op.Summary += fmt.Sprintf(" · %d changes to review in inventory", disappeared)
			}
			if failure != "" || warnings == len(kinds) {
				op.Status = "failed"
				op.Summary = op.Steps.V[0].Detail
			}
		}
		return nil
	})
	if err == nil && len(notices) > 0 {
		if prefs, e := models.Defaults(ctx); e == nil && prefs.IncidentNotifications {
			for _, message := range notices {
				services.Notify(s.Name + " · " + message)
			}
		}
	}
	return err
}

// Only compare the exact URL probed by the Mac. A route on another path may have a different expectation.
func applyExpectations(public, monitor []models.Resource) {
	for _, check := range monitor {
		if check["expectedStatus"] == "" {
			continue
		}
		for _, route := range public {
			if check["url"] != route["scheme"]+"://"+route["name"]+"/" || route["state"] != "Healthy" {
				continue
			}
			route["expectedStatus"] = check["expectedStatus"]
			if route["status"] == check["expectedStatus"] {
				continue
			}
			switch route["status"] {
			case "301", "302", "303", "307", "308":
				route["state"] = "Needs confirmation"
			default:
				route["state"] = "Degraded"
			}
			delete(route, "lastSuccess")
		}
	}
}

// Audit reads the same collectors as a scan without replacing the saved inventory.
func Audit(ctx context.Context, id int64) error {
	s, err := model.Find[models.Server](ctx, id)
	if err != nil {
		return err
	}
	raw, err := services.From(ctx).Remote(ctx, s, scanScript, map[string]bool{"healthOnly": false, "unlocked": false})
	if err != nil {
		return err
	}
	var data map[string]report
	if err = json.Unmarshal(raw, &data); err != nil {
		return err
	}
	data["publicHTTP"] = publicChecks(ctx, data["nginx"])
	projects, err := model.Query[models.Project]().WhereEq("server_id", id).Get(ctx)
	if err != nil {
		return err
	}
	for _, p := range projects {
		plan, e := PrepareRelease(ctx, p, false)
		msg := "ready"
		if e != nil {
			msg = "review"
			if !strings.ContainsAny(e.Error(), "@\n") && len(e.Error()) < 150 {
				msg = e.Error()
			}
		}
		fmt.Printf("Preflight %s · %s · %d revision characters\n", p.Domain, msg, len(plan.Revision))
	}
	for _, kind := range collectors {
		r, ok := data[kind]
		fmt.Printf("%s %d accessible=%t\n", kind, len(r.Items), ok && r.Issue == "")
		for _, v := range r.Items {
			switch kind {
			case "projects":
				for _, p := range projects {
					if p.Root == v["root"] {
						fmt.Printf("  %s revision=%t current=%t\n", p.Name, v["revision"] != "", v["current"] != "" && v["current"] == p.Settings.V["current"])
					}
				}
			case "certificates":
				fmt.Printf("  %s %s timer=%s rehearsal=%t issue=%t\n", v["domains"], v["renewal"], v["timer"], v["simulation"] != "", v["renewalFailure"] != "" || v["review"] != "")
			case "monitoring", "publicHTTP", "supervisor":
				fmt.Println(" ", v["name"], v["state"], v["status"], v["detail"])
			}
		}
	}
	return nil
}
