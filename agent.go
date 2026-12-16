package main

import (
	"app/actions"
	"app/commands"
	"app/models"
	"app/services"
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"go.laravel.com/model"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type object = map[string]any

var revisionPattern = regexp.MustCompile("^[0-9a-f]{40}([0-9a-f]{24})?$")

type toolArgs struct {
	siteName            string
	Group               string `json:"group"`
	PHP                 string `json:"php"`
	Profile             string `json:"profile"`
	IncludeSiteFiles    bool   `json:"includeSiteFiles"`
	DatabaseCheckDigest string `json:"databaseCheckDigest"`
	MonitorRevision     string `json:"monitorRevision"`
	Capability          string `json:"capability"`
	Configuration       string `json:"configuration"`
	Command             string `json:"command"`
	Purpose             string `json:"purpose"`
	Timeout             int    `json:"timeoutSeconds"`
	Elevated            bool   `json:"elevated"`
	Count               int    `json:"count"`
	State               string `json:"state"`
	Build               string `json:"build"`
	Migrate             string `json:"migrate"`
	Post                string `json:"post"`
	Timezone            string `json:"timezone"`
	Software            string `json:"software"`
	Service             string `json:"service"`
	Action              string `json:"action"`
	Class               string `json:"class"`
	Environment         string `json:"environment"`
	PrivatePreview      bool   `json:"privatePreview"`
	Mailpit             *bool  `json:"mailpit"`
	Meilisearch         *bool  `json:"meilisearch"`

	Live      string `json:"liveRevision"`
	Candidate string `json:"candidateRevision"`
	Snapshot  string `json:"snapshot"`
	Server    int64  `json:"serverId"`
	Project   int64  `json:"projectId"`
	Task      string `json:"task"`
	Operation int64  `json:"operationId"`
	Path      string `json:"path"`
	Domain    string `json:"domain"`
	Ticket    string `json:"ticket"`
	Fix       string `json:"fix"`
	Provision int64  `json:"provisionId"`
}
type proposal struct {
	Production           actions.ProductionStatus
	GitHost              actions.GitHost
	Setup                actions.ServerSetup
	Tool, Scope, Summary string
	Backup               services.LocalBackup
	Targets              []services.RestoreTarget
	BackupReviewID       int64
	Args                 toolArgs
	Release              actions.ReleasePlan
	Site                 actions.Detection
	Expires              time.Time
}

var proposals sync.Map
var unavailable = errors.New("Resource unavailable. Refresh Harbor and verify the selected server, website and administrator access.")
var toolsList = map[string]string{
	"plan_autodeploy":      "path domain? serverId? privatePreview?",
	"get_provision_status": "serverId provisionId", "plan_runtime_action": "serverId php action",
	"get_project_configuration_status": "projectId", "plan_project_configuration": "projectId group?", "get_launch_readiness": "projectId", "plan_launch": "projectId", "plan_open_preview": "projectId", "plan_restrict_access": "projectId",
	"plan_restore_backup":   "projectId snapshot",
	"plan_server_provision": "serverId timezone?", "get_server_provision_status": "serverId", "get_server_readiness": "serverId", "plan_software_install": "serverId software", "plan_service_action": "projectId service action class?",
	"check_project_compatibility": "serverId path environment? php? profile?", "match_project": "serverId path", "get_server_capabilities": "serverId", "discover_websites": "serverId", "plan_adoption": "serverId domain", "list_backups": "serverId", "plan_recovery_verification": "serverId projectId? includeSiteFiles?", "plan_verify_backup": "projectId snapshot", "get_deployment_history": "projectId", "get_recovery_status": "projectId", "compare_revisions": "projectId",
	"list_active_operations": "serverId", "get_operation_events": "operationId? task?", "list_servers": "", "get_server_health": "serverId", "list_projects": "serverId", "inspect_project": "projectId", "detect_project": "path", "plan_provision": "serverId path domain provisionId? environment? privatePreview? mailpit? meilisearch? php? profile?", "plan_backup": "projectId", "plan_rebuild": "projectId liveRevision candidateRevision", "plan_deployment": "projectId", "plan_rollback": "projectId", "list_issues": "serverId", "plan_fix": "projectId fix", "execute_approved_operation": "ticket", "get_operation": "operationId", "get_logs": "operationId", "verify_project": "projectId",
}

func toolSchemas() []object {
	var out []object
	for name, fields := range toolsList {
		properties := object{}
		required := []string{}
		for _, field := range strings.Fields(fields) {
			key := strings.TrimSuffix(field, "?")
			typ := "string"
			if key == "includeSiteFiles" || key == "elevated" || key == "privatePreview" || key == "mailpit" || key == "meilisearch" {
				typ = "boolean"
			}
			if key == "count" || key == "timeoutSeconds" || strings.HasSuffix(key, "Id") {
				typ = "integer"
			}
			properties[key] = object{"type": typ}
			if key == "group" {
				properties[key] = object{"type": "string", "enum": []string{"mail", "mirror", "identity"}}
			}
			if key == "timeoutSeconds" {
				properties[key] = object{"type": "integer", "minimum": 1, "maximum": 75}
			}
			if key == "count" {
				properties[key] = object{"type": "integer", "enum": []int{0, 3, 7, 14, 30}}
			}
			if key == "state" {
				properties[key] = object{"type": "string", "enum": []string{"active", "inactive", "review"}}
			}
			if key == "service" {
				properties[key] = object{"type": "string", "enum": []string{"mailpit", "meilisearch"}}
			}
			if key == "environment" {
				properties[key] = object{"type": "string", "enum": []string{"development", "staging", "production"}}
			}
			if key == "action" {
				properties[key] = object{"type": "string", "enum": []string{"status", "start", "stop", "restart", "open", "clear", "reindex"}}
			}
			if key == "fix" {
				properties[key] = object{"type": "string", "enum": []string{"test_renewal", "renew_if_due", "local_backups_only"}}
			}
			if key == "profile" {
				properties[key] = object{"type": "string", "enum": []string{actions.ProductionProfile}}
			}
			if key == "php" {
				properties[key] = object{"type": "string", "pattern": `^8\.[0-9]$`}
			}
			if key == "action" && name == "plan_runtime_action" {
				properties[key] = object{"type": "string", "enum": []string{"start"}}
			}
			if key == field {
				required = append(required, key)
			}
		}
		out = append(out, object{"name": name, "description": capabilityDescription(name), "inputSchema": object{"type": "object", "properties": properties, "required": required, "additionalProperties": false}})
	}
	return out
}
func agentBridge(dir string) error {
	key, err := os.ReadFile(filepath.Join(dir, "agent.key"))
	if err != nil {
		return errors.New("open Harbor.app before connecting Codex")
	}
	conn, err := net.Dial("unix", filepath.Join(dir, "agent.sock"))
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = fmt.Fprintln(conn, string(key)); err != nil {
		return err
	}
	go func() { io.Copy(conn, os.Stdin); conn.(*net.UnixConn).CloseWrite() }()
	_, err = io.Copy(os.Stdout, conn)
	return err
}
func agentListener(ctx context.Context, dir string) (func(), error) {
	key := rand.Text()
	path := filepath.Join(dir, "agent.sock")
	keypath := filepath.Join(dir, "agent.key")
	os.Remove(path)
	os.Remove(keypath)
	listener, e := net.Listen("unix", path)
	if e != nil {
		return nil, e
	}
	if e = os.WriteFile(keypath, []byte(key), 0600); e != nil {
		listener.Close()
		return nil, e
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveAgent(ctx, conn, key)
		}
	}()
	return func() { listener.Close(); os.Remove(keypath) }, nil
}
func serveAgent(ctx context.Context, c net.Conn, key string) {
	defer c.Close()
	scan := bufio.NewScanner(c)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if !scan.Scan() || scan.Text() != key {
		return
	}
	c.SetReadDeadline(time.Time{})
	enc := json.NewEncoder(c)
	for scan.Scan() {
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Name            string
				ProtocolVersion string
				Arguments       json.RawMessage
			}
		}
		if json.Unmarshal(scan.Bytes(), &req) != nil || len(req.ID) == 0 {
			continue
		}
		reply := object{"jsonrpc": "2.0", "id": req.ID}
		switch req.Method {
		case "initialize":
			version := req.Params.ProtocolVersion
			switch version {
			case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
			default:
				version = "2025-06-18"
			}
			reply["result"] = object{"protocolVersion": version, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "Harbor", "version": "1.0.0"}}
		case "ping":
			reply["result"] = object{}
		case "tools/list":
			reply["result"] = object{"tools": toolSchemas()}
		case "tools/call":
			args, e := parseToolArguments(req.Params.Name, req.Params.Arguments)
			var res object
			if e == nil {
				res, e = callAgent(ctx, req.Params.Name, args)
			}
			if e != nil {
				code := "request_blocked"
				var stage services.DatabaseStage
				switch {
				case errors.As(e, &stage) && stage.Valid():
					code = "database_check_" + string(stage)
					e = stage
				case errors.Is(e, services.ErrDatabaseLayout):
					code = "release_environment_mismatch"
				case errors.Is(e, commands.ErrDatabaseChanged):
					code = "database_review_changed"
				case errors.Is(e, actions.ErrBusy):
					code = "operation_in_progress"
				case errors.Is(e, services.ErrLocked):
					code = "requires_authentication"
				case errors.Is(e, unavailable):
					code = "resource_unavailable"
				}
				res = object{"status": "blocked", "code": code, "tool": req.Params.Name, "nextAction": e.Error()}
			}
			res = filteredResult(res)
			raw, _ := json.Marshal(res)
			reply["result"] = object{"content": []object{{"type": "text", "text": string(raw)}}, "structuredContent": res, "isError": e != nil}
		default:
			reply["error"] = object{"code": -32601, "message": "Unsupported method"}
		}
		if enc.Encode(reply) != nil {
			return
		}
	}
}
func projectInfo(p models.Project) object {
	return object{"id": p.ID, "serverId": p.ServerID, "name": p.Name, "domain": p.Domain, "kind": p.Kind, "branch": p.Branch, "updatedAt": p.UpdatedAt, "root": p.Root, "current": p.Settings.V["current"]}
}
func callAgent(ctx context.Context, name string, a toolArgs) (answer object, failure error) {
	if _, ok := toolsList[name]; !ok {
		return nil, unavailable
	}
	if _, ok := extensions[name]; ok {
		return additionalTool(ctx, name, a)
	}
	switch name {
	case "plan_autodeploy":
		return planAutodeploy(ctx, a)
	case "get_server_capabilities", "discover_websites", "plan_adoption", "list_backups", "match_project":
		return inventoryTool(ctx, name, a)
	case "list_active_operations":
		if a.Server <= 0 {
			return nil, unavailable
		}
		return object{"tasks": services.Tasks(a.Server, 0, true)}, nil
	case "get_operation_events":
		if (a.Operation <= 0) == (a.Task == "") || a.Operation < 0 {
			return nil, unavailable
		}
		events, e := services.TaskHistory(ctx, a.Operation, a.Task)
		if e != nil {
			return nil, unavailable
		}
		if len(events) > 0 {
			return object{"tasks": events}, nil
		}
		if a.Task != "" {
			return nil, unavailable
		}
		history, e := callAgent(ctx, "get_operation", a)
		if e != nil {
			return nil, e
		}
		return object{"tasks": events, "recordedOperation": history}, nil
	case "list_servers":
		rows, e := model.Query[models.Server]().Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		list := []object{}
		for _, s := range rows {
			list = append(list, object{"id": s.ID, "name": s.Name})
		}
		return object{"servers": list}, nil
	case "list_projects":
		rows, e := model.Query[models.Project]().WhereEq("server_id", a.Server).Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		list := []object{}
		for _, p := range rows {
			list = append(list, projectInfo(p))
		}
		return object{"projects": list}, nil
	case "get_provision_status":
		draft, e := model.Query[models.Provision]().WhereEq("server_id", a.Server).Find(ctx, a.Provision)
		if e != nil {
			return nil, unavailable
		}
		op, e := model.Find[models.Operation](ctx, draft.OperationID)
		if e != nil {
			return nil, unavailable
		}
		next := "Review Activity before resuming the saved provisioning step."
		out := object{"provisionId": draft.ID, "operationId": op.ID, "operationStatus": op.Status, "phase": draft.Status, "spec": draft.Spec.V, "publicKey": draft.PublicKey}
		if draft.Status == "finish" && op.Status == "waiting" {
			if len(services.Tasks(a.Server, op.ID, true)) > 0 {
				out["operationStatus"] = "running"
				next = "Provisioning is in progress. Poll get_provision_status before taking further action."
			} else {
				next = "Register the public deploy key. Resume plan_provision with the original checkout and this provisionId."
			}
		}
		if draft.Status == "complete" {
			dep, err := model.Query[models.Deployment]().WhereEq("request_id", draft.Token).First(ctx)
			if err == nil {
				out["projectId"] = dep.ProjectID
				out["deploymentOperationId"] = dep.OperationID
				next = "Check the deployment with get_operation before verification."
			}
		}
		out["nextAction"] = next
		return out, nil
	case "check_project_compatibility":
		s, e := model.Find[models.Server](ctx, a.Server)
		if e != nil {
			return nil, unavailable
		}
		d, e := actions.DetectSelected(ctx, a.Path, s, "", a.Environment, a.PHP, a.Profile)
		if e != nil {
			return nil, e
		}
		return compatibilityResponse(a, d), nil
	case "detect_project":
		d, e := actions.Detect(a.Path, 0, "")
		if e != nil {
			return nil, e
		}
		return object{"detection": d}, nil
	case "get_operation", "get_logs":
		o, e := model.Find[models.Operation](ctx, a.Operation)
		if e != nil {
			return nil, unavailable
		}
		steps := []object{}
		monitorWarning := false
		for _, step := range o.Steps.V[max(0, len(o.Steps.V)-40):] {
			if step.Name == "Set up monitoring" && step.Status == "warning" {
				monitorWarning = true
			}
			label := "Step"
			if regexp.MustCompile(`^[a-zA-Z0-9 ._-]{1,60}$`).MatchString(step.Name) {
				label = step.Name
			}
			steps = append(steps, object{"name": label, "status": step.Status, "at": step.At})
		}
		advice := o.RecoveryAdvice()
		if monitorWarning && o.Status == "success" {
			advice = "Release active. Check get_live_monitoring_config, get_monitoring_history and get_certificate_renewal_report. Preserve existing expectations."
		}
		if advice == "" {
			if o.Status == "failed" || o.Status == "unknown" {
				advice = "Review Activity in Harbor for private diagnostics."
			}
		}
		return object{"id": o.ID, "status": o.Status, "steps": steps, "nextAction": advice}, nil
	case "execute_approved_operation":
		if a != (toolArgs{Ticket: a.Ticket}) {
			return nil, unavailable
		}
		return executeAgent(ctx, a.Ticket)
	}
	var p models.Project
	if !serverTool(name) && name != "get_server_health" && name != "list_issues" {
		var err error
		p, err = model.Find[models.Project](ctx, a.Project)
		if err != nil {
			return nil, unavailable
		}
		a.Server = p.ServerID
	}
	s, err := model.Find[models.Server](ctx, a.Server)
	if err != nil {
		return nil, unavailable
	}
	switch name {
	case "get_deployment_history", "get_recovery_status", "compare_revisions":
		return projectHistory(ctx, name, p)
	case "plan_runtime_action", "plan_launch", "plan_open_preview", "plan_project_configuration", "plan_restrict_access", "plan_server_provision", "plan_software_install", "plan_service_action", "plan_backup", "plan_deployment", "plan_rebuild", "plan_rollback", "plan_fix", "verify_project", "plan_provision":
		title := strings.ReplaceAll(name, "_", " ") + " · " + s.Name
		if name == "plan_deployment" || name == "plan_rebuild" {
			title = "Prepare deployment · " + p.Domain
		}
		if name == "plan_rollback" {
			title = "Check rollback · " + p.Domain
		}
		ctx = services.Begin(ctx, s.ID, 0, "Codex", title)
		defer func() { services.Finish(ctx, failure) }()
		services.Stage(ctx, "Checking current mapping and access")
	}
	if p.Kind == "Laravel PHP" && (name == "plan_deployment" || name == "plan_rebuild" || name == "plan_rollback" || name == "plan_backup") {
		services.Stage(ctx, "Verify database access for the current and previous releases")
		err = commands.RecheckDatabase(ctx, p)
		if errors.Is(err, services.ErrLocked) {
			if err = waitForAccess(ctx, s); err == nil {
				err = commands.RecheckDatabase(ctx, p)
			}
		}
		if err != nil {
			if !errors.Is(err, services.ErrLocked) && !errors.Is(err, actions.ErrBusy) {
				err = actions.DatabaseCheckRequired()
			}
			return releaseBlocked(ctx, name, a, err)
		}
	}
	q := proposal{Tool: name, Args: a, Scope: models.PlanDigest(s, p, name), Expires: time.Now().Add(10 * time.Minute)}
	switch name {
	case "get_server_provision_status", "get_server_readiness":
		return setupStatus(ctx, s.ID, name == "get_server_provision_status")
	case "get_launch_readiness", "get_project_configuration_status", "plan_launch", "plan_open_preview", "plan_project_configuration", "plan_restrict_access":
		q.Production, err = actions.Production(ctx, s, p, "status", "")
		if errors.Is(err, services.ErrLocked) {
			locked := setupLocked(a)
			locked["resume"] = object{"tool": name, "arguments": object{"projectId": p.ID}}
			return locked, nil
		}
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(name, "get_") || name == "plan_launch" && (len(q.Production.Blockers) > 0 || q.Production.Access != "private") {
			response := productionResponse(q.Production)
			if name == "get_launch_readiness" && q.Production.PreviewVerified {
				response["monitoring"] = previewMonitoring(p, q.Production.PublicPreview)
			}
			return response, nil
		}
		if name == "plan_project_configuration" && a.Group != "" {
			q.Production.Required, err = actions.ConfigurationGroup(a.Group, p.Settings.V["invoiceBackup"] == "yes")
			if err != nil {
				return nil, err
			}
		}
		q.Summary, err = actions.ProductionReview(p, productionAction(name), q.Production)
		if err != nil {
			return nil, err
		}
	case "plan_server_provision", "plan_software_install", "plan_runtime_action":
		if name == "plan_runtime_action" {
			if a.Action != "start" || !regexp.MustCompile(`^8\.[0-9]$`).MatchString(a.PHP) {
				return nil, unavailable
			}
			a.Software = "start-php" + a.PHP + "-fpm"
		}
		if (name != "plan_server_provision") != (a.Software != "") {
			return nil, unavailable
		}
		q.Setup, err = actions.PlanSetup(ctx, s, a.Software, a.Timezone)
		if errors.Is(err, services.ErrLocked) {
			locked := setupLocked(a)
			args := object{"serverId": s.ID}
			if name == "plan_runtime_action" {
				args["action"] = "start"
				args["php"] = a.PHP
			} else if a.Software != "" {
				args["software"] = a.Software
			} else if a.Timezone != "" {
				args["timezone"] = a.Timezone
			}
			locked["resume"] = object{"tool": name, "arguments": args}
			return locked, nil
		}
		if err != nil {
			return nil, err
		}
		q.Summary = q.Setup.Summary
	case "plan_service_action":
		q.Summary, err = actions.ServiceReview(p, a.Service, a.Action, a.Class)
		if err != nil {
			return nil, err
		}
	case "plan_recovery_verification":
		if a != (toolArgs{Server: a.Server, Project: a.Project, IncludeSiteFiles: a.IncludeSiteFiles}) || a.Project < 0 {
			return nil, unavailable
		}
		q.Targets, err = services.RecoveryTargets(ctx, s, a.Project, a.IncludeSiteFiles)
		if err != nil {
			return nil, err
		}
		q.Summary = services.RecoverySummary(s, q.Targets)
	case "plan_verify_backup", "plan_restore_backup":
		files, e := services.LocalBackups(s.ID)
		if e != nil {
			return nil, unavailable
		}
		for _, f := range files {
			if services.SnapshotProject(f) == p.ID && snapshotID(f) == a.Snapshot && f.Key {
				if q.Backup.File != "" {
					return nil, unavailable
				}
				q.Backup = f
			}
		}
		if q.Backup.File == "" {
			return nil, unavailable
		}
		q.Summary = fmt.Sprintf("%s · %s · %s · %d bytes. Test this encrypted backup in isolation on this Mac and discard the temporary restore.", s.Name, p.Domain, q.Backup.Created, q.Backup.Size)
		if name == "plan_restore_backup" {
			q.Summary = fmt.Sprintf("%s · %s · %s · %d bytes. Restore an isolated copy on this Mac.", s.Name, p.Domain, q.Backup.Created, q.Backup.Size)
		}
	case "plan_backup":
		review, err := services.BackupReview(ctx, s, p)
		if err != nil {
			return nil, err
		}
		q.BackupReviewID = review.ID
		q.Summary = fmt.Sprintf("%s · %s\nSave encrypted backup of %s to ~/Harbor Backups/server-%d on this Mac. No production writes.", s.Name, p.Domain, review.DatabaseName, s.ID)
	case "plan_deployment", "plan_rebuild", "plan_rollback":
		if name == "plan_rebuild" {
			q.Release, err = actions.PrepareRebuild(ctx, p, a.Live, a.Candidate)
		} else {
			q.Release, err = actions.PrepareRelease(ctx, p, name == "plan_rollback")
			if err == nil && name == "plan_deployment" && a.Candidate != "" && q.Release.Revision != a.Candidate {
				return autoBlocked("The published revision differs from the checkout. Verify the branch before deploying."), nil
			}
		}
		if err != nil {
			return releaseBlocked(ctx, name, a, err)
		}
		services.Milestone(ctx, "done", "Release checks passed · ready for owner approval")
		q.Summary = fmt.Sprintf("%s · %s\n%s · %s\nRevision %s", s.Name, p.Domain, p.Kind, p.Branch, q.Release.Revision)
		if name == "plan_rollback" {
			q.Summary += "\nRecovery target " + q.Release.Target
		} else if q.Release.Initial {
			q.Summary += "\nFirst deployment. Create PostgreSQL database, run initial migrations and enable web, worker, scheduler and HTTPS. No existing database to back up."
		} else {
			q.Summary += "\nSave an encrypted backup on this Mac before updating the release." + q.Release.MigrationSummary()
		}
		q.Summary += q.Release.SwitchSummary()
		if name != "plan_rollback" && (p.Settings.V["provision"] != "" || p.Settings.V["interactive"] == "postgres") {
			q.Summary += "\nAdd missing local health, service and TLS renewal checks after activation and verify monitoring."
		}
	case "plan_provision":
		q.Site, err = agentSite(ctx, a, s)
		if err != nil {
			return nil, err
		}
		if !actions.ValidSite(q.Site.Spec) {
			return nil, errors.New("Check the repository, domain and runtime in Add Website.")
		}
		if status := q.Site.CompatibilityStatus(); status != "ready" {
			return compatibilityResponse(a, q.Site), nil
		}
		if a.Provision != 0 {
			draft, e := model.Find[models.Provision](ctx, a.Provision)
			if e != nil || draft.ServerID != s.ID || !actions.MatchesPreparedSite(draft.Spec.V, q.Site.Spec) || draft.Status != "finish" {
				return nil, unavailable
			}
		}
		phase := "Prepare deploy key"
		if q.Site.Spec.Kind == "Laravel Go + PostgreSQL" {
			phase = "Create PostgreSQL website, run initial migrations, enable web service, worker, scheduler and HTTPS."
		}
		if a.Provision != 0 {
			phase = "Install site and deploy. First deployment may run database migrations."
		}
		raw, _ := json.MarshalIndent(q.Site, "", "  ")
		q.Summary = s.Name + " · " + phase + "\n" + string(raw) + actions.ServiceInstallReview(q.Site.Spec)
		if phase == "Prepare deploy key" {
			q.GitHost = actions.TrustedGitHost(ctx, q.Site.Spec.Repo)
			q.Summary += q.GitHost.Review()
		}
	case "plan_fix":
		if a.Fix == "local_backups_only" && p.Settings.V["interactive"] == "postgres" {
			if _, err := services.BackupReview(ctx, s, p); err != nil {
				return nil, err
			}
			q.Summary = s.Name + " · " + p.Domain + "\nSave an encrypted PostgreSQL backup to this Mac, then disable harbor-" + p.Owner + "-backup.timer. Keep existing snapshots and the application scheduler."
			break
		}
		if a.Fix != "renew_if_due" && a.Fix != "test_renewal" {
			return nil, unavailable
		}
		q.Summary = s.Name + " · " + p.Domain + " · " + a.Fix
	case "get_server_health", "list_issues", "inspect_project", "verify_project":
		return agentStatus(ctx, s, p, name == "verify_project")
	default:
		return nil, unavailable
	}
	ticket := rand.Text()
	storeProposal(ticket, q)
	response := object{"ticket": ticket, "status": "requires_approval", "summary": q.Summary, "expires": q.Expires, "nextAction": "Call execute_approved_operation once to request native approval."}
	describeTrust(ctx, s, response)
	if name == "plan_server_provision" {
		response["stage"] = q.Setup.Software
	}
	if q.Release.Migrations != "" {
		response["migration"] = json.RawMessage(q.Release.Migrations)
	}
	return response, nil
}

func inventoryRunning(server int64) bool {
	for _, task := range services.Tasks(server, 0, true) {
		if task.Background {
			return true
		}
	}
	return false
}

func agentStatus(ctx context.Context, s models.Server, p models.Project, verify bool) (object, error) {
	if verify && inventoryRunning(s.ID) {
		return object{"serverId": s.ID, "status": "verification_required", "latestReleaseVerified": false,
			"nextAction": "Wait for the inventory refresh in list_active_operations, then call verify_project again.",
			"resume":     object{"tool": "verify_project", "arguments": object{"projectId": p.ID}}}, nil
	}
	rows, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).Get(ctx)
	if err != nil {
		return nil, unavailable
	}
	out := object{"serverId": s.ID, "administrator": services.From(ctx).Administrator.Status(s)}
	for _, o := range rows {
		if o.CheckedAt == nil || o.Issue != "" || time.Since(*o.CheckedAt) > 15*time.Minute {
			continue
		}
		for _, v := range o.Items.V {
			switch o.Kind {
			case "security", "maintenance":
				if p.ID != 0 {
					continue
				}
				switch v["name"] {
				case "Security upgrade simulation", "Automatic installation", "Last APT list job", "Last APT upgrade job", "Recent unattended upgrade result",
					"Ubuntu security upgrades", "Release security source", "Unattended upgrade origins", "nftables input policy", "AppArmor profiles",
					"UFW", "System restart", "Package upgrades", "apt-daily.timer", "apt-daily-upgrade.timer":
					checks, _ := out["ubuntuChecks"].([]object)
					out["ubuntuChecks"] = append(checks, object{"name": v["name"], "state": v["state"], "checked": o.CheckedAt})
				}
			case "health":
				out["usage"] = object{"cpu": v["cpu"], "disk": v["disk"], "memory": v["ram"], "load": v["load"], "checked": o.CheckedAt}
			case "monitoring":
				if v["name"] == "Monitor" {
					out["monitor"] = v["state"]
				}
			case "publicHTTP":
				if v["name"] == p.Domain {
					out["route"] = v["state"]
				}
			case "projects":
				if p.ID != 0 && v["root"] == p.Root {
					out["revision"] = v["revision"]
				}
			}
		}
	}
	if p.ID == 0 {
		out["issues"] = actions.Attention(rows, time.Now())
	}
	servicesHealthy := true
	if p.ID > 0 {
		out["project"] = projectInfo(p)
		out["environment"] = p.Settings.V["environment"]
		managed := object{}
		for _, name := range []string{"mailpit", "meilisearch"} {
			if p.Settings.V[name] == "yes" {
				status, e := actions.ServiceAction(ctx, s, p, name, "status", "")
				if e != nil {
					status.State = "unverified"
				}
				servicesHealthy = servicesHealthy && status.State == "active"
				managed[name] = status
			}
		}
		out["services"] = managed
		out["status"] = "inspected"
		out["nextAction"] = "Use verify_project to check the live release."
		if !servicesHealthy {
			out["status"] = "verification_required"
			switch out["administrator"] {
			case "busy":
				out["nextAction"] = "Wait for the active operation to finish and check managed service health again."
			case "unlocked":
				out["nextAction"] = "Check managed service health with plan_service_action."
			default:
				out["nextAction"] = "Unlock administrator access and check managed service health."
			}
		}
	}
	if verify {
		var monitoring []models.Resource
		for _, row := range rows {
			if row.Kind == "monitoring" && row.Issue == "" {
				monitoring = row.Items.V
			}
		}
		route := actions.VerifyRoute(ctx, p, monitoring)
		if route["expectedStatus"] != "" {
			out["expectedStatus"] = route["expectedStatus"]
		}
		out["route"] = route["state"]
		out["httpStatus"] = route["status"]
		d, e := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
		rev, _ := out["revision"].(string)
		matches := rev == d.Revision || p.Settings.V["interactive"] == "postgres" && len(rev) == 12 && strings.HasPrefix(d.Revision, rev)
		out["latestReleaseVerified"] = servicesHealthy && e == nil && d.Status == "success" && rev != "" && matches && route["state"] == "Healthy"
		if out["latestReleaseVerified"] == true {
			out["status"] = "verified"
			out["nextAction"] = "No further action required for this release."
		} else if servicesHealthy {
			out["status"] = "verification_required"
			out["nextAction"] = "Refresh inventory and compare the current revision, latest deployment and public route."
		}
		if e != nil && p.Settings.V["interactive"] == "postgres" {
			out["nextAction"] = "Compare the running release with the published commit in Deployments. No Harbor deployment record yet."
		}
	}
	if p.Settings.V["profile"] != "" && verify && out["httpStatus"] == "401" {
		out["status"] = "verification_required"
		out["nextAction"] = "Check authenticated preview health and the release with get_launch_readiness before opening public traffic."
	}
	out["issues"] = actions.Attention(rows, time.Now())
	return out, nil
}
func executeAgent(ctx context.Context, ticket string) (answer object, failure error) {
	raw, ok := proposals.LoadAndDelete(ticket)
	if !ok {
		return nil, errors.New("Unknown or used ticket. Request a new plan.")
	}
	q := raw.(proposal)
	if time.Now().After(q.Expires) {
		return nil, unavailable
	}
	a := q.Args
	ctx = services.Begin(ctx, a.Server, 0, "Codex", "Review "+strings.ReplaceAll(strings.TrimPrefix(q.Tool, "plan_"), "_", " "))
	defer func() { services.Finish(ctx, failure) }()

	if a.Server > 0 && q.Tool != "plan_ssh_command" && q.Tool != "cancel_operation" {
		release, ok := services.ReserveServer(a.Server)
		if !ok {
			return nil, actions.ErrBusy
		}
		defer release()
	}
	if _, ok := extensions[q.Tool]; ok {
		return executeAdditional(ctx, q)
	}
	if q.Tool == "plan_recovery_verification" && a.IncludeSiteFiles || q.Tool == "plan_provision" || q.Tool == "plan_service_action" || q.Tool == "plan_runtime_action" || productionAction(q.Tool) != "" || q.Tool == "plan_software_install" || (q.Tool == "plan_server_provision" && q.Setup.Software != "bootstrap") {
		server, err := model.Find[models.Server](ctx, a.Server)
		if err != nil {
			return nil, unavailable
		}
		if err = waitForAccess(ctx, server); err != nil {
			return setupLocked(a), nil
		}
		if time.Now().After(q.Expires) {
			return nil, unavailable
		}
	}
	if q.Tool == "plan_deployment" || q.Tool == "plan_rebuild" {
		server, err := model.Find[models.Server](ctx, a.Server)
		if err != nil {
			return nil, unavailable
		}
		if err = waitForAccess(ctx, server); err != nil {
			return releaseBlocked(ctx, q.Tool, a, err)
		}
		if time.Now().After(q.Expires) {
			return nil, errors.New("Plan expired. Request a fresh plan.")
		}
	}
	if _, err := services.ReviewServer(ctx, a.Server, "Codex requests approval · "+strings.TrimPrefix(q.Tool, "plan_"), q.Summary, "approve"); err != nil {
		if errors.Is(err, services.ErrLocked) {
			return nil, err
		}
		return nil, errors.New("Approval cancelled or expired. No action taken.")
	}
	if time.Now().After(q.Expires) {
		return nil, unavailable
	}
	services.Stage(ctx, "Rechecking approval scope and current configuration")
	s, e := model.Find[models.Server](ctx, a.Server)
	if e != nil {
		return nil, unavailable
	}
	var p models.Project
	if !serverTool(q.Tool) {
		p, e = model.Query[models.Project]().WhereEq("server_id", s.ID).Find(ctx, a.Project)
		if e != nil {
			return nil, unavailable
		}
	}
	if models.PlanDigest(s, p, q.Tool) != q.Scope {
		if q.Tool == "plan_deployment" || q.Tool == "plan_rebuild" || q.Tool == "plan_rollback" {
			return releaseBlocked(ctx, q.Tool, a, actions.ReviewChanged())
		}
		return nil, unavailable
	}
	switch q.Tool {
	case "plan_recovery_verification":
		rows, err := services.VerifyRecovery(ctx, s, a.Project, q.Targets)
		if err != nil {
			return nil, err
		}
		state := "verified"
		for _, row := range rows {
			if row.Status != "verified" {
				state = "review"
			}
		}
		return object{"status": state, "archives": rows, "nextAction": "Read get_recovery_coverage for components outside each archive."}, nil
	case "plan_launch", "plan_open_preview", "plan_project_configuration", "plan_restrict_access":
		state, e := actions.ProductionWithGroup(ctx, s, p, productionAction(q.Tool), q.Production.Revision, a.Group)
		if e != nil {
			return nil, e
		}
		return productionResponse(state), nil
	case "plan_server_provision", "plan_software_install", "plan_runtime_action":
		message, e := actions.ApplySetup(ctx, s, q.Setup)
		if e != nil {
			return nil, e
		}
		if a.Path != "" && a.Domain != "" {
			return object{"message": message, "status": "success", "stage": q.Setup.Software, "serverId": s.ID, "resume": autoResume(a), "nextAction": "Wait for fresh inventory, then continue plan_autodeploy."}, nil
		}
		out := object{"message": message, "status": "success", "stage": q.Setup.Software, "serverId": s.ID, "nextAction": "Wait for the inventory refresh and check get_server_readiness."}
		if q.Tool == "plan_server_provision" {
			history, err := actions.ServerHistory(ctx, s.ID)
			if err != nil || len(history) == 0 || history[0].Stage != q.Setup.Software || history[0].Status != "success" {
				out["nextAction"] = "Check get_server_provision_status before continuing."
				return out, nil
			}
			last := history[0]
			out["operationId"] = last.OperationID
			if last.Stage == "bootstrap" || last.Stage == "refresh" || last.Spec.V["reboot"] == "yes" {
				out["resume"] = object{"tool": q.Tool, "arguments": object{"serverId": s.ID, "timezone": q.Setup.Timezone}}
				out["nextAction"] = "Continue with the next setup stage using resume. Request a fresh ticket for that stage."
			}
		}
		return out, nil
	case "plan_service_action":
		result, e := actions.ServiceAction(ctx, s, p, a.Service, a.Action, a.Class)
		return object{"service": result, "status": "success", "nextAction": "Check managed service health with inspect_project."}, e
	case "plan_verify_backup", "plan_restore_backup":
		engine := "mysql"
		if strings.HasSuffix(q.Backup.File, ".tar.gz.age") {
			engine = "static"
		} else if p.Settings.V["interactive"] == "postgres" {
			engine = "postgres"
		}
		if q.Tool == "plan_restore_backup" {
			if _, err := services.RestoreCopy(ctx, s.ID, s.Name, q.Backup.File, engine); err != nil {
				return nil, unavailable
			}
			return object{"status": "restored", "snapshot": a.Snapshot}, nil
		}
		if services.Reverify(ctx, s.ID, q.Backup, p.ID, engine) != nil {
			return nil, errors.New("Restore test failed. Check the recovery key, available space and local database tools.")
		}
		return object{"status": "verified", "snapshot": a.Snapshot}, nil
	case "plan_backup":
		file, err := services.SaveBackup(ctx, s, p, q.BackupReviewID)
		if err != nil {
			return nil, err
		}
		return object{"status": "saved", "file": file}, nil
	case "plan_deployment", "plan_rebuild", "plan_rollback":
		id, e := actions.RunRelease(ctx, q.Release, true)
		if e != nil {
			var check *actions.ReleaseCheck
			if errors.As(e, &check) || errors.Is(e, services.ErrLocked) || errors.Is(e, actions.ErrBusy) || errors.Is(e, actions.ErrMigrationReview) {
				return releaseBlocked(ctx, q.Tool, a, e)
			}
			return nil, errors.New("Cannot confirm queue status. Inspect deployment history before making another request.")
		}
		return object{"status": "queued", "operationId": id}, nil
	case "plan_provision":
		d, e := agentSite(ctx, a, s)
		if e != nil || d.CompatibilityStatus() != "ready" || d.Revision != q.Site.Revision || d.Spec != q.Site.Spec || services.From(ctx).Administrator.Status(s) != "unlocked" {
			return nil, unavailable
		}
		if d.Spec.Kind == "Laravel Go + PostgreSQL" {
			id, err := actions.QueueGoSite(ctx, s, d.Spec, a.Path, d.Revision, true)
			if err != nil {
				return nil, unavailable
			}
			return object{"operationId": id, "status": "queued"}, nil
		}
		phase := "prepare"
		if a.Provision != 0 {
			phase = "finish"
		}
		result, e := actions.ProvisionPinned(ctx, s, d.Spec, a.Provision, phase, d.Revision, q.GitHost)
		if e != nil {
			return nil, unavailable
		}
		status, next := "queued", "Follow operationId with get_operation. After deployment succeeds, use verify_project to check the revision and public route."
		if d.Spec.PublicPreview {
			next = "Follow get_operation and get_provision_status. Verify password-free HTTPS and the revision with verify_project and get_launch_readiness."
		} else if d.Spec.Profile != "" {
			next = "Follow get_operation, then get_provision_status and get_launch_readiness. The website remains private."
		}
		if !result.OK {
			status, next = "review_required", "Check the operation in Activity before resuming."
		} else if phase == "prepare" {
			status, next = "requires_configuration", "Register the read-only public deploy key, then call plan_provision with the same selections and provisionId."
		}
		response := object{"status": status, "nextAction": next, "deployKeysURL": d.DeployKeysURL, "operationId": result.OperationID, "provisionId": result.ID, "publicKey": result.PublicKey, "ok": result.OK, "message": result.Message, "phase": phase}
		if result.OK && phase == "prepare" {
			args := siteArguments(a)
			args["domain"] = a.Domain
			args["provisionId"] = result.ID
			if a.PrivatePreview {
				args["privatePreview"] = true
			}
			if a.Mailpit != nil {
				args["mailpit"] = *a.Mailpit
			}
			if a.Meilisearch != nil {
				args["meilisearch"] = *a.Meilisearch
			}
			response["resume"] = object{"tool": "plan_provision", "arguments": args}
			if a.siteName != "" {
				response["resume"] = autoResume(a)
				response["nextAction"] = "Use existing authorized provider access to register this read-only public key if missing. Resume plan_autodeploy after confirming access."
			}
		} else if result.OperationID > 0 {
			response["resume"] = object{"tool": "get_operation", "arguments": object{"operationId": result.OperationID}}
		}
		return response, nil
	case "plan_fix":
		if a.Fix == "local_backups_only" && p.Settings.V["interactive"] == "postgres" {
			name, err := services.SaveBackup(ctx, s, p, 0)
			if err != nil {
				return nil, err
			}
			if err = services.StopScheduledBackup(ctx, s, p); err != nil {
				return object{"file": name, "status": "Check backup timer state in systemd before retrying."}, nil
			}
			return object{"file": name, "status": "saved", "backupTimer": "disabled and inactive"}, nil
		}
		kind := "renewal"
		if a.Fix == "renew_if_due" {
			kind = "renew-due"
		} else if a.Fix != "test_renewal" {
			return nil, unavailable
		}
		op := models.Operation{ServerID: s.ID, Target: p.Domain, Kind: "Codex · " + kind, Status: "running"}
		if model.Create(ctx, &op) != nil {
			return nil, unavailable
		}
		e = services.From(ctx).Administrator.Task(ctx, s, kind, p, func(prompt string, ask, hidden bool) ([]byte, error) {
			if !ask {
				return nil, nil
			}
			if hidden || !strings.HasPrefix(prompt, "Type APPLY ") {
				return nil, unavailable
			}
			return []byte("APPLY"), nil
		})
		op.Status = "success"
		if e != nil {
			op.Status = "failed"
		}
		now := time.Now()
		op.FinishedAt = &now
		if model.Save(ctx, &op) != nil {
			return nil, unavailable
		}
		_, _ = actions.QueueScan(ctx, s)
		next := "Verify certificate inventory after the scan."
		if e != nil {
			next = "Check certificate enrollment and Activity before requesting another renewal. Do not retry automatically."
		}
		return object{"operationId": op.ID, "status": op.Status, "nextAction": next}, nil
	}
	return nil, unavailable
}

// An unlock is never approval. Wait only for this server's native session,
// before consuming an approval or starting a remote change.
func waitForAccess(ctx context.Context, s models.Server) error {
	admin := services.From(ctx).Administrator
	if admin.Status(s) == "unlocked" {
		return nil
	}
	if os.Getenv("HARBOR_DESKTOP") != "1" || admin.Trust(s) != "" {
		return services.ErrLocked
	}
	services.Milestone(ctx, "unlock", "Unlock administrator access to continue automatically")
	services.Notify("Unlock administrator access in Harbor · " + s.Name)
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return services.ErrLocked
		case <-tick.C:
			switch admin.Status(s) {
			case "unlocked":
				services.Stage(ctx, "Administrator access verified")
				return nil
			case "denied":
				return services.ErrLocked
			}
		}
	}
}

func releaseBlocked(ctx context.Context, tool string, a toolArgs, err error) (object, error) {
	problem := actions.ReleaseProblem(err)
	problem.Record(ctx)
	result := object{"task": services.ActivityID(ctx), "serverId": a.Server, "projectId": a.Project, "status": "blocked", "deploymentStarted": false, "blockers": problem.Blockers, "nextAction": problem.Blockers[0].Next, "resume": object{"tool": tool, "arguments": object{"projectId": a.Project}}}
	if errors.Is(err, services.ErrLocked) {
		result["status"] = "requires_authentication"
	}
	if tool == "plan_rebuild" {
		result["resume"] = object{"tool": "plan_deployment", "arguments": object{"projectId": a.Project}}
	}
	inspect := "inspect_project"
	switch problem.Blockers[0].Code {
	case "repository", "branch_changed", "workflow", "live_revision", "changed", "baseline":
		inspect = "compare_revisions"
	case "database", "rollback":
		inspect = "get_recovery_status"
	case "busy":
		inspect = "get_deployment_history"
	}
	result["diagnose"] = object{"tool": inspect, "arguments": object{"projectId": a.Project}}
	if problem.Previous != "" {
		result["liveRevision"] = problem.Previous
		result["candidateRevision"] = problem.Revision
		if problem.Blockers[0].Code == "legacy_history" {
			result["diagnose"] = object{"tool": "get_recovery_status", "arguments": object{"projectId": a.Project}}
			return result, nil
		}
		result["nextAction"] = "Review every listed file against liveRevision. Preserve migration history and application semantics. After correcting and publishing the reviewed changes, run the resume tool for a new plan. A backup test cannot resolve migration conflicts."
		result["diagnose"] = object{"tool": "compare_revisions", "arguments": object{"projectId": a.Project}}
		if problem.Rewritten() && tool == "plan_deployment" {
			result["alternatives"] = []object{
				{"strategy": "preserve_data", "nextAction": result["nextAction"], "resume": result["resume"]},
				{"strategy": "isolated_rebuild", "nextAction": problem.Alternative(), "requiresOwnerApproval": true, "tool": "plan_rebuild", "arguments": object{"projectId": a.Project, "liveRevision": problem.Previous, "candidateRevision": problem.Revision}},
			}
			result["nextAction"] = "Choose a strategy from alternatives. Preserve existing data by default. " + problem.Alternative()
		}
	}
	return result, nil
}

func serverTool(name string) bool {
	return name == "plan_runtime_action" || name == "plan_recovery_verification" || name == "plan_provision" || name == "plan_server_provision" || name == "plan_software_install" || name == "get_server_provision_status" || name == "get_server_readiness"
}
func agentSite(ctx context.Context, a toolArgs, s models.Server) (actions.Detection, error) {
	d, e := actions.DetectSelected(ctx, a.Path, s, a.Domain, a.Environment, a.PHP, a.Profile)
	if e != nil {
		return d, e
	}
	if a.Provision != 0 {
		draft, err := model.Find[models.Provision](ctx, a.Provision)
		if err != nil || draft.ServerID != s.ID {
			return d, unavailable
		}
		d.Spec.PublicPreview = draft.Spec.V.PublicPreview
	}
	if a.PrivatePreview {
		if d.Spec.Profile != actions.ProductionProfile {
			return d, errors.New("Private previews require the Laravel production profile")
		}
		d.Spec.PublicPreview = false
	}
	if a.siteName != "" {
		d.Spec.Name = a.siteName
	}
	if d.Spec.Kind != "Laravel PHP" && a.Environment != "" {
		return d, unavailable
	}
	if a.Mailpit != nil {
		d.Spec.Mailpit = *a.Mailpit
	}
	if a.Meilisearch != nil {
		d.Spec.Meilisearch = *a.Meilisearch
	}
	return d, nil
}
