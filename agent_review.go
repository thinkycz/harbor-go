package main

import (
	"app/actions"
	"app/commands"
	"app/handlers/projectadoptions"
	"app/handlers/serverinput"
	"app/models"
	"app/services"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.laravel.com/model"
	"go.laravel.com/validation"
)

func additionalPreview(ctx context.Context, name string, s models.Server, p models.Project, a *toolArgs) (string, error) {
	switch name {
	case "plan_preferences_update":
		var input models.Preference
		if json.Unmarshal([]byte(a.Configuration), &input) == nil && input.Valid() && input.KeyPath == "" {
			return "Replace defaults, retaining the private key reference on the Mac.\n" + a.Configuration, nil
		}
	case "plan_remove_mapping":
		return "Remove the local mapping only. Keep the website and all remote files.", nil
	case "plan_acknowledge_command":
		op, err := model.Query[models.Operation]().WhereEq("server_id", s.ID).Find(ctx, a.Operation)
		if err == nil && op.Kind == "Custom SSH" && op.Status == "unknown" {
			return actions.CommandReview(op), nil
		}
	case "plan_ssh_command":
		return commandPreview(s, *a)
	case "cancel_operation":
		for _, t := range services.Tasks(s.ID, 0, true) {
			if t.ID == a.Task && t.Cancellable {
				return "Cancel " + t.Title, nil
			}
		}
	case "plan_monitoring_patch", "plan_monitoring_update":
		if err := services.ValidateMonitor([]byte(a.Configuration)); err != nil {
			return "", err
		}
		if name == "plan_monitoring_patch" {
			return "Add checks to the installed configuration. Existing checks stay in place.\n" + a.Configuration, nil
		}
		return "Replace local monitoring on the server. Review all routes, services and observation settings.\n" + a.Configuration, nil
	case "run_monitoring_check":
		a.Task = "monitor"
		return "Run the configured monitoring check.", nil
	case "plan_admin_action":
		if a.Task == "db-verify" && p.ID != 0 {
			check, err := commands.PrepareDatabaseCheck(ctx, s, p)
			if err != nil {
				return "", err
			}
			a.DatabaseCheckDigest = check.Digest
			return check.Summary, nil
		}
		scope := actions.AdminScope(a.Task)
		if scope == "server" && p.ID == 0 || scope == "project" && p.ID > 0 {
			return "Administrator task: " + a.Task + ". Further prompts appear on this Mac.", nil
		}
	case "plan_schedule_update":
		if p.Kind == "Laravel PHP" && slices.Contains([]string{"active", "inactive", "review"}, a.State) {
			return "Record scheduler policy: " + a.State, nil
		}
	case "plan_backup_retention":
		if slices.Contains([]int{0, 3, 7, 14, 30}, a.Count) {
			return fmt.Sprintf("Set backup retention to %d (0 keeps all).", a.Count), nil
		}
	case "plan_script_update":
		for _, step := range []string{a.Build, a.Migrate, a.Post} {
			if msg := models.InvalidStep(step); msg != "" {
				return "", errors.New(msg)
			}
		}
		return fmt.Sprintf("Save a deployment script version.\nBuild: %q\nMigrate: %q\nPost: %q", a.Build, a.Migrate, a.Post), nil
	case "get_deployment_script":
		return "Share the last 20 saved deployment script versions with the requesting agent. Review scripts for secrets first.", nil
	case "plan_resource_change":
		var c actions.Change
		if json.Unmarshal([]byte(a.Configuration), &c) == nil && slices.Contains(actions.ResourceActions()[c.Kind], c.Action) {
			return "Review resource request:\n" + a.Configuration, nil
		}
	case "plan_update_project", "plan_batch_adoption":
		if err := projectadoptions.ReviewedMappings(ctx, s.ID, p, a.Configuration, false); err != nil {
			return "", err
		}
		return "Save website mappings. New imports retain active external triggers.\n" + a.Configuration, nil
	case "plan_retire_project":
		res, err := actions.DeleteProject(ctx, p, actions.Deletion{Action: "preview"})
		if err == nil && res.OK && revisionPattern.MatchString(res.Revision) {
			a.Candidate = res.Revision
			return "Retire this website and remove its mapping.\n" + res.Text, nil
		}
	case "test_connection", "plan_add_server", "plan_update_server":
		var f serverinput.Form
		if json.Unmarshal([]byte(a.Configuration), &f) != nil || f.KeyPath != "" || f.Fresh {
			return "", unavailable
		}
		if s.ID != 0 && (s.Host != f.Host || s.Port != f.Port) {
			return "", unavailable
		}
		if failed, e := validation.Validate(ctx, &f); e == nil && len(failed) == 0 {
			return "Test SSH using Mac configuration. Updates preserve the saved key path.\n" + a.Configuration, nil
		}
	}
	return "", unavailable
}

func executeAdditional(ctx context.Context, q proposal) (object, error) {
	a := q.Args
	title := "Harbor · " + strings.ReplaceAll(q.Tool, "_", " ")
	if q.Tool == "plan_ssh_command" {
		title = "An agent requests permission to run a custom SSH command"
	}
	if _, e := services.ReviewServer(ctx, a.Server, title, q.Summary, "approve"); e != nil {
		if errors.Is(e, services.ErrLocked) {
			return nil, e
		}
		return nil, errors.New("Request cancelled. No action taken.")
	}
	if q.Tool == "plan_ssh_command" && a.Elevated {
		if _, e := services.ReviewServer(ctx, a.Server, "Allow administrator execution as root?", q.Summary, "approve"); e != nil {
			return nil, errors.New("Administrator execution declined.")
		}
	}
	var s models.Server
	var p models.Project
	var e error
	if a.Server != 0 {
		s, e = model.Find[models.Server](ctx, a.Server)
		if e != nil {
			return nil, unavailable
		}
	}
	if a.Project != 0 {
		p, e = model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, a.Project)
		if e != nil {
			return nil, unavailable
		}
	}
	if time.Now().After(q.Expires) || q.Scope == "" || models.PlanDigest(s, p, []any{q.Tool, a}) != q.Scope {
		return nil, unavailable
	}
	done := object{"status": "success", "serverId": s.ID, "task": services.ActivityID(ctx)}
	switch q.Tool {
	case "plan_remove_mapping":
		if busy, err := actions.Busy(ctx, p.ID); busy || err != nil {
			return nil, actions.ErrBusy
		}
		e = model.Delete(ctx, &p)
	case "plan_preferences_update":
		var input models.Preference
		if json.Unmarshal([]byte(a.Configuration), &input) != nil || !input.Valid() {
			return nil, unavailable
		}
		e = models.SaveDefaults(ctx, input, true)
	case "plan_acknowledge_command":
		e = actions.ReviewCommand(ctx, s.ID, a.Operation)
	case "plan_ssh_command":
		return runAgentCommand(ctx, s, q)
	case "cancel_operation":
		if !services.CancelQueued(a.Task) {
			return nil, unavailable
		}
		return done, nil
	case "plan_backup_retention":
		e = services.SetBackupRetention(ctx, s.ID, s.Name, a.Count)
	case "get_deployment_script":
		versions, err := model.Query[models.ScriptVersion]().WhereEq("project_id", p.ID).OrderByDesc("id").Limit(20).Get(ctx)
		if err != nil {
			return nil, unavailable
		}
		preview, e := json.MarshalIndent(versions, "", "  ")
		if e != nil || len(preview) > 65536 {
			return nil, unavailable
		}
		if len(versions) > 0 {
			if _, e = services.ReviewServer(ctx, a.Server, "Share saved scripts with the agent?", string(preview), "approve"); e != nil {
				return nil, unavailable
			}
		}
		return object{"versions": versions}, nil
	case "plan_script_update":
		v := models.ScriptVersion{ProjectID: p.ID, Build: a.Build, Migrate: a.Migrate, Post: a.Post}
		e = model.Create(ctx, &v)
		done["versionId"] = v.ID
	case "plan_schedule_update":
		v := models.ProjectReview{ServerID: s.ID, ProjectID: p.ID, Scope: models.ScheduleScope(s, p), Area: "schedule", State: a.State}
		e = model.Create(ctx, &v)
	case "plan_resource_change":
		var change actions.Change
		if json.Unmarshal([]byte(a.Configuration), &change) != nil {
			return nil, unavailable
		}
		res, err := actions.Manage(ctx, s, change)
		if err != nil {
			return nil, unavailable
		}
		answer, e := resourceResult(res)
		if res.OK && (change.Action == "view" || change.Action == "preview" || change.Action == "test") {
			preview, err := json.MarshalIndent(res, "", "  ")
			if err != nil || len(preview) > 65536 {
				return nil, unavailable
			}
			if _, err = services.ReviewServer(ctx, a.Server, "Share resource details with the agent?", string(preview), "approve"); err == nil {
				answer["details"] = res
			}
		}
		return answer, e
	case "plan_retire_project":
		res, err := actions.DeleteProject(ctx, p, actions.Deletion{Action: "delete", Revision: a.Candidate, Confirm: p.Name})
		if err != nil {
			return nil, unavailable
		}
		return resourceResult(res)
	case "plan_batch_adoption", "plan_update_project":
		e = projectadoptions.ReviewedMappings(ctx, s.ID, p, a.Configuration, true)
	case "plan_monitoring_patch", "plan_monitoring_update", "plan_admin_action", "run_monitoring_check":
		if services.From(ctx).Administrator.Status(s) == "locked" {
			return nil, services.ErrLocked
		}
		if q.Tool == "plan_admin_action" && a.Task == "db-verify" {
			e = commands.VerifyDatabase(ctx, s.ID, p.ID, a.DatabaseCheckDigest)
			var stage services.DatabaseStage
			if errors.As(e, &stage) && stage.Valid() {
				return nil, stage
			}
			if errors.Is(e, services.ErrDatabaseLayout) || errors.Is(e, commands.ErrDatabaseChanged) || errors.Is(e, actions.ErrBusy) || errors.Is(e, services.ErrLocked) {
				return nil, e
			}
			if e != nil {
				return nil, errors.New("Database verification incomplete. Check the release paths and account record in Databases.")
			}
			done["projectId"] = p.ID
			done["permissionsVerified"] = true
			done["releaseAccessVerified"] = true
		} else if q.Tool == "plan_monitoring_update" || q.Tool == "plan_monitoring_patch" {
			_, e = commands.ApplyReviewedMonitor(ctx, s, models.MonitorDraft{ServerID: s.ID, Configuration: a.Configuration}, a.MonitorRevision)
			if e != nil {
				return nil, errors.New("Monitoring update unconfirmed. Read get_live_monitoring_config and compare_monitoring_config before requesting a fresh review.")
			}
		} else {
			plan := actions.AdminPlan(s, p, a.Task)
			if err := model.Create(ctx, &plan); err != nil {
				return nil, unavailable
			}
			_, e = commands.DesktopTask(ctx, s, plan.Ticket, 0, "")
		}
		if e == nil {
			op, err := actions.QueueScan(ctx, s)
			if err == nil {
				done["refreshOperationId"] = op.ID
			} else {
				done["nextAction"] = "Refresh inventory to verify."
			}
		}
	case "test_connection", "plan_add_server", "plan_update_server":
		return reviewedConnection(ctx, s, q)
	default:
		return nil, unavailable
	}
	if e != nil {
		return nil, unavailable
	}
	return done, nil
}

func resourceResult(res actions.Result) (object, error) {
	status := "success"
	if !res.OK || res.Warning {
		status = "verification_required"
	}
	return object{"status": status, "revision": res.Revision, "operationId": res.OperationID, "summary": res.Message}, nil
}

func reviewedConnection(ctx context.Context, s models.Server, q proposal) (object, error) {
	var f serverinput.Form
	if json.Unmarshal([]byte(q.Args.Configuration), &f) != nil {
		return nil, unavailable
	}
	f.KeyPath = s.KeyPath
	id, e := services.From(ctx).Probe(ctx, f.Connection())
	if q.Tool == "test_connection" && services.NeedsReview(e) {
		id, e = services.ReviewHost(ctx, f.Connection())
	}
	if e != nil {
		return nil, unavailable
	}
	if q.Tool == "test_connection" {
		return object{"status": "verified", "os": id.OS, "user": id.User}, nil
	}
	if err := actions.SaveConnection(ctx, &s, f.Connection(), id, f.Name, f.Environment); err != nil {
		return nil, unavailable
	}
	op, err := actions.QueueScan(ctx, s)
	if err != nil {
		return object{"status": "saved", "serverId": s.ID, "nextAction": "Request refresh_inventory."}, nil
	}
	return object{"status": "saved", "serverId": s.ID, "operationId": op.ID}, nil
}
