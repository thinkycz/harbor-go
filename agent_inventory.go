package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"context"
	"fmt"
	"go.laravel.com/model"
	"strings"
	"time"
)

func inventoryTool(ctx context.Context, name string, a toolArgs) (object, error) {
	s, err := model.Find[models.Server](ctx, a.Server)
	if err != nil {
		return nil, unavailable
	}
	if name == "list_backups" {
		files, e := services.LocalBackups(s.ID)
		if e != nil {
			return nil, unavailable
		}
		list := []object{}
		for _, f := range files {
			if id := services.SnapshotProject(f); id > 0 {
				list = append(list, object{"siteFiles": f.SiteFiles, "projectId": id, "snapshot": snapshotID(f), "bytes": f.Size, "created": f.Created, "verified": f.Verified, "keyAvailable": f.Key, "operationId": f.Operation})
			}
		}
		return object{"backups": list, "retention": services.BackupRetention(s.ID), "nextTrigger": "before_deployment"}, nil
	}
	if name == "match_project" {
		d, e := actions.Detect(a.Path, 0, "")
		if (e != nil && e != actions.ErrPackageManagerConflict) || d.Spec.Repo == "" {
			return nil, unavailable
		}
		projects, e := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		list := []object{}
		for _, p := range projects {
			if actions.SameRepository(p.Repo, d.Spec.Repo) {
				list = append(list, projectInfo(p))
			}
		}
		return object{"matches": list, "branch": d.Spec.Branch}, nil
	}
	kind := "projects"
	if name == "get_server_capabilities" {
		kind = "runtimes"
	}
	o, e := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereEq("kind", kind).First(ctx)
	if e != nil {
		return nil, unavailable
	}
	fresh := o.CheckedAt != nil && time.Since(*o.CheckedAt) < 15*time.Minute && o.Issue == ""
	response := object{"serverId": s.ID, "os": s.OS, "checkedAt": o.CheckedAt, "fresh": fresh}
	response["status"] = "ready"
	if !fresh {
		response["status"] = "verification_required"
		response["nextAction"] = "Refresh the server inventory in Harbor."
	}
	if kind == "projects" {
		projects, e := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		actions.ClassifyCheckouts(o.Items.V, projects)
	}
	dependencies := map[string][]string{}
	if kind == "runtimes" {
		projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(ctx)
		if err != nil {
			return nil, unavailable
		}
		for _, p := range projects {
			for _, name := range actions.ProjectSoftware(p) {
				dependencies[name] = append(dependencies[name], p.Domain)
			}
		}
	}
	list := []object{}
	for _, v := range o.Items.V {
		if v["history"] != "" {
			continue
		}
		if kind == "runtimes" {
			list = append(list, object{"name": v["name"], "state": v["state"], "version": v["version"], "available": v["available"], "service": v["service"], "fpm": v["fpm"], "cliExtensions": v["extensions"], "fpmExtensions": v["fpmExtensions"], "websites": dependencies[v["name"]]})
			continue
		}
		if name == "plan_adoption" && (a.Domain == "" || !strings.Contains(" "+v["domains"]+" ", " "+a.Domain+" ")) {
			continue
		}
		list = append(list, object{"root": v["root"], "current": v["current"], "name": v["name"], "domains": v["domains"], "type": v["type"], "branch": v["branch"], "revision": v["revision"], "releaseLayout": v["releases"]})
	}
	response[kind] = list
	if name == "plan_adoption" {
		if !fresh || len(list) != 1 {
			return nil, unavailable
		}
		response["status"] = "review_required"
		response["nextAction"] = "Review the detected mapping, ownership, repository and triggers. Use plan_batch_adoption with an array of reviewed mappings."
	}
	return response, nil
}
func snapshotID(f services.LocalBackup) string {
	return fmt.Sprintf("%d-%d", f.Created.UnixNano(), f.Size)
}
func projectHistory(ctx context.Context, name string, p models.Project) (object, error) {
	rows, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").Limit(50).Get(ctx)
	if err != nil {
		return nil, unavailable
	}
	out := []object{}
	revision := ""
	for _, r := range rows {
		out = append(out, object{"operationId": r.OperationID, "revision": r.Revision, "status": r.Status, "created": r.CreatedAt, "previousRecorded": r.Previous != ""})
		if revision == "" && r.Status == "success" {
			revision = r.Revision
		}
	}
	if name == "get_deployment_history" {
		return object{"deployments": out}, nil
	}
	if name == "get_recovery_status" {
		files, e := services.LocalBackups(p.ServerID)
		if e != nil {
			return nil, unavailable
		}
		verified := 0
		for _, f := range files {
			if services.SnapshotProject(f) == p.ID && f.Verified != "" && f.Key {
				verified++
			}
		}
		return object{"verifiedLocalSnapshots": verified, "lastRecordedRevision": revision, "nextAction": "Use plan_rollback to validate the current rollback target."}, nil
	}
	var target string
	if p.Settings.V["interactive"] == "postgres" {
		target, err = services.CheckoutRevision(ctx, p)
	} else {
		target, err = actions.Inspect(ctx, p, "revision")
	}
	target = strings.TrimSpace(target)
	if err != nil || !revisionPattern.MatchString(target) {
		return nil, unavailable
	}
	return object{"lastRecorded": revision, "target": target, "matches": revision != "" && revision == target}, nil
}
