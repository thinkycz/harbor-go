package main

import (
	"app/actions"
	"app/handlers/readiness"
	"app/models"
	"app/services"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
)

var extensions = map[string]string{
	"get_attention_items":             "serverId",
	"get_recovery_coverage":           "serverId",
	"get_maintenance_recommendations": "serverId",
	"diagnose_incident":               "serverId",
	"get_verification_progress":       "serverId",

	"get_live_monitoring_config": "serverId", "compare_monitoring_config": "serverId configuration", "plan_monitoring_patch": "serverId configuration",
	"get_operational_health":         "serverId",
	"get_independence_report":        "serverId",
	"get_certificate_renewal_report": "serverId",
	"get_recovery_report":            "serverId",
	"get_observation_status":         "serverId",

	"get_preferences": "", "plan_preferences_update": "configuration", "plan_remove_mapping": "projectId",
	"list_capabilities": "", "describe_capability": "capability",
	"test_connection": "configuration", "plan_add_server": "configuration", "plan_update_server": "serverId configuration", "refresh_inventory": "serverId",
	"get_monitoring_history": "serverId", "get_monitoring_config": "serverId", "plan_monitoring_update": "serverId configuration", "run_monitoring_check": "serverId",
	"list_operations": "serverId", "get_diagnostics": "serverId", "cancel_operation": "serverId task",
	"get_handover_report": "serverId", "get_handover_blockers": "serverId",
	"get_schedule_policy": "projectId", "plan_schedule_update": "projectId state",
	"plan_backup_retention": "serverId count", "get_deployment_script": "projectId", "plan_script_update": "projectId build migrate post",
	"preview_deployment": "projectId", "list_admin_actions": "", "plan_admin_action": "serverId task projectId?",
	"plan_resource_change": "serverId configuration", "plan_retire_project": "projectId", "plan_update_project": "projectId configuration", "plan_batch_adoption": "serverId configuration",
	"plan_acknowledge_command": "serverId operationId", "plan_ssh_command": "serverId command path purpose timeoutSeconds elevated", "get_command_result": "operationId",
}

func init() {
	for name, fields := range extensions {
		toolsList[name] = fields
	}
}

func storeProposal(ticket string, q proposal) {
	proposals.Store(ticket, q)
	time.AfterFunc(time.Until(q.Expires), func() { proposals.Delete(ticket) })
}

func capabilityDescription(name string) string {
	help := map[string]string{
		"plan_runtime_action":              "Start an installed inactive PHP-FPM unit with php (for example 8.3) and action start.",
		"get_provision_status":             "Inspect a saved website plan and the initial deployment without replaying it.",
		"get_launch_readiness":             "Verify HTTPS access, active revision, dedicated Redis, workers, scheduler and configuration. Owner checks require personal review.",
		"get_project_configuration_status": "List required and configured names only. Never request private values.",
		"plan_project_configuration":       "Update private settings through native Mac dialogs. Specify group mail, identity or mirror to change only that group and keep the backup password. Rebuild configuration and restart workers.",
		"plan_open_preview":                "Explicitly allow public access without the Harbor password to a verified Mailpit preview. Keeps launch checks outstanding.",
		"plan_launch":                      "Open traffic after successful automated checks and personal owner confirmation of all manual checks.",
		"plan_restrict_access":             "Restore the production website's HTTPS preview password.",
		"check_project_compatibility":      "Select php such as 8.3 and profile laravel-production-v1 to check a production Laravel application.",
		"get_attention_items":              "Prioritized operator decisions and observed problems.",
		"get_recovery_coverage":            "Component evidence and outstanding restore tests for each website.",
		"get_maintenance_recommendations":  "Inspect maintenance from saved inventory without opening SSH.",
		"diagnose_incident":                "Group current findings with possible causes and verification steps.",
		"get_verification_progress":        "Read unattended monitoring, renewal and restore progress.",
		"plan_recovery_verification":       "Test latest encrypted archives on this Mac. Optional projectId selects one site. Only set includeSiteFiles with a specific owner request to read and encrypt site code, uploads and private environment on this Mac with administrator access and server authorization.",

		"get_operational_health":         "Read operational checks across sites, recovery, renewal and unattended monitoring. Refresh stale inventory first.",
		"get_independence_report":        "Inspect independent releases, triggers, ownership and recovery evidence. Owner reviews are recorded on the Mac.",
		"get_certificate_renewal_report": "Inspect scheduled renewal evidence for each certificate. Pending rotation is normal. Check certificate coverage before changing monitoring.",
		"get_recovery_report":            "Check the latest snapshot scope, key availability and restore verification. Verify environment and uploads separately.",
		"get_observation_status":         "Read seven-day monitoring progress and the separate one-hour Harbor-offline review.",

		"plan_autodeploy":            "Default deployment entry point. New Laravel previews open without a Harbor password after checks unless privatePreview is true. Match the checkout to an existing site or draft, or infer new settings. Execute the returned ticket once under server trust, follow operations and replan after prerequisites. Preserve later changes.",
		"plan_provision":             "Select optional php and profile laravel-production-v1 with persistent Redis, worker and scheduler. New sites open without a Harbor password after checks unless privatePreview is true. Prepare a deploy key, then resume with the same arguments and provisionId after repository access is available. Follow a queued deployment with get_operation and verify_project.",
		"plan_verify_backup":         "Use a snapshot from list_backups for this project with keyAvailable true. A successful test discards the temporary restore.",
		"plan_fix":                   "Review certificate renewal testing or a due renewal. Check the operation and refreshed certificate inventory. local_backups_only requires a PostgreSQL website and changes its backup timer.",
		"plan_rebuild":               "Use exact liveRevision and candidateRevision from a rewritten-history blocker. Requires a rehearsal and server authorization. The replacement starts with empty data.",
		"plan_retire_project":        "Review removal of a Harbor-provisioned site with exclusive ownership. Inspect recovery files and refreshed inventory after execution.",
		"execute_approved_operation": "Submit a single-use ticket for execution under the server trust policy. If the connection drops, inspect list_operations and get_operation before making any new request. Never replay a write.",
		"get_recovery_status":        "Read verified local snapshot count and last recorded release. Check list_backups for snapshot times and key availability.",
		"plan_ssh_command":           "Review one custom SSH command. Use an absolute remote directory in path and a printable single-line command. Trusted servers automatically authorize elevated commands and share filtered output. Other servers require separate reviews.",
		"get_operation_events":       "Supply exactly one operationId or task from list_active_operations to inspect progress.",
		"plan_acknowledge_command":   "Request owner acknowledgement of an uncertain SSH operation after independent inspection. This does not retry the command.",
		"get_command_result":         "Read the recorded SSH outcome by operationId. Output is never stored.",
		"plan_admin_action":          "Review an administrator task. For db-verify supply serverId and projectId. Harbor resolves the saved schema and checks both releases after server authorization. Never request credentials.",
		"list_admin_actions":         "List administrator tasks by target. Use plan_admin_action and supply projectId for project tasks.",
		"get_live_monitoring_config": "Read the installed configuration and revision after administrator unlock on this Mac.",
		"compare_monitoring_config":  "Compare a full local configuration JSON string against installed checks without saving.",
		"plan_monitoring_patch":      "Add checks to live monitoring. Pass configuration as a JSON string containing routes, services, renewals, workers or schedulers. Conflicts require a full review.",
		"plan_monitoring_update":     "Review a complete local monitor replacement. configuration is a JSON string containing mode local, routes (HTTPS URL to exact status), workers, services, renewals, schedulers, diskWarning, diskCritical, memoryWarning and observationEnabled.",
		"plan_batch_adoption":        "configuration is a JSON array string of 1–100 reviewed mappings from discover_websites. Include serverId, root, current, checkedAt, name, kind, domain, repo, branch, links and workflow.",
		"plan_update_project":        "Use the plan_batch_adoption format with one mapping, updatedAt, previousRoot and trigger.",
		"plan_resource_change":       "configuration is a JSON string with kind, action, name and optional account, value, revision, confirm, projectId. Read list_admin_actions for supported resource types and actions. Confirm the exact target for changes.",
		"plan_preferences_update":    "configuration is a JSON string with username, port (string), folder, php and incidentNotifications. Preserve private key selection on the Mac.",
		"plan_script_update":         "Save a version of the build, migrate and post steps. Saving does not execute them.",
		"get_deployment_script":      "Retrieve filtered deployment script versions under the server trust policy.",
		"get_monitoring_config":      "Read local drafts separately from observed expectations. A saved draft is not proof of installation.",
		"plan_restore_backup":        "Restore an isolated local copy of a snapshot from list_backups. Never overwrite the live database.",
		"plan_backup_retention":      "Set verified deployment backup retention per website. Zero keeps all.",
		"cancel_operation":           "Request cancellation using an active task ID. An interrupted remote command can have an unknown outcome.",
	}
	text := help[name]
	switch name {
	case "test_connection", "plan_add_server", "plan_update_server":
		text = "configuration is a JSON string with name, host, port (integer), username and environment. Use Mac SSH configuration. Use test_connection for native host fingerprint review. Register a different host as a new server."
	}
	if text == "" {
		text = "Harbor " + strings.ReplaceAll(name, "_", " ") + "."
	}
	if reviewedTool(name) {
		text += " Use execute_approved_operation once with the returned ticket within ten minutes. Harbor automatically authorizes trusted servers while the Mac is unlocked. Other servers require Mac approval."
	}
	return text
}
func reviewedTool(n string) bool {
	return n != "plan_adoption" && strings.HasPrefix(n, "plan_") || slices.Contains([]string{"cancel_operation", "test_connection", "run_monitoring_check", "get_deployment_script"}, n)
}

func capabilities(name string) (object, error) {
	tools := toolSchemas()
	slices.SortFunc(tools, func(a, b object) int { return strings.Compare(a["name"].(string), b["name"].(string)) })
	for _, tool := range tools {
		n := tool["name"].(string)
		plan := reviewedTool(n)
		tool["context"] = strings.Fields(toolsList[n])
		switch n {
		case "plan_ssh_command":
			tool["execution"] = "Registered SSH account or administrator session under the server trust policy"
		case "plan_recovery_verification":
			tool["execution"] = "Local verification. Optional file capture reads remote files with administrator access."
		case "plan_verify_backup", "plan_add_server", "plan_update_server", "plan_backup_retention", "plan_preferences_update", "plan_batch_adoption", "plan_update_project", "plan_remove_mapping", "plan_schedule_update", "plan_script_update", "plan_restore_backup", "plan_acknowledge_command":
			tool["execution"] = "Local state"
		case "plan_monitoring_patch", "plan_monitoring_update", "plan_admin_action", "plan_retire_project", "plan_resource_change", "run_monitoring_check":
			tool["execution"] = "Remote administrator access"
		}
		tool["availability"] = "Requires the local Harbor app and the selected resource. Inspect get_server_readiness for host prerequisites."
		tool["outputSchema"] = object{"type": "object", "properties": object{"status": object{"type": "string"}, "operationId": object{"type": "integer"}, "nextAction": object{"type": "string"}}, "additionalProperties": true}
		tool["effect"] = "inspect"
		if plan {
			tool["effect"] = "propose"
			tool["outputSchema"] = object{"type": "object", "properties": object{"status": object{"type": "string"}, "ticket": object{"type": "string"}, "summary": object{"type": "string"}, "expires": object{"type": "string"}}}
		}
		if n == "refresh_inventory" {
			tool["effect"] = "refresh local inventory over SSH"
		}
		if n == "execute_approved_operation" {
			tool["effect"] = "apply reviewed local or remote operation"
		}
		tool["requiresMacApproval"] = plan || n == "execute_approved_operation"
		if plan || n == "execute_approved_operation" {
			tool["approvalPolicy"] = "Automatic on explicitly trusted servers while the Mac is unlocked. Otherwise review on Mac."
		}
		tool["progress"] = "list_active_operations / get_operation_events"
		tool["verification"] = "Read the returned status and refresh the affected resource. Never repeat an unknown outcome."
		tool["cancellation"] = "Only while the active task reports cancellable"
		if name == n {
			return tool, nil
		}
	}
	if name != "" {
		return nil, unavailable
	}
	return object{"capabilities": tools, "status": "ready", "authentication": "Credentials and native approvals stay on the Mac."}, nil
}

func additionalTool(ctx context.Context, name string, a toolArgs) (object, error) {
	var monitorSummary string
	switch name {
	case "get_preferences":
		prefs, e := models.Defaults(ctx)
		if e != nil {
			return nil, unavailable
		}
		prefs.KeyPath = ""
		return object{"preferences": prefs, "keyPathManagedOnMac": true}, nil
	case "list_capabilities":
		return capabilities("")
	case "describe_capability":
		if a.Capability == "" {
			return nil, unavailable
		}
		return capabilities(a.Capability)
	case "list_admin_actions":
		return object{"actions": actions.AdminTasks(), "resources": actions.ResourceActions()}, nil
	case "get_command_result":
		return commandResult(ctx, a.Operation)
	}
	var s models.Server
	var p models.Project
	var err error
	if strings.HasPrefix(extensions[name], "projectId") || name == "plan_admin_action" && a.Project != 0 {
		p, err = model.Find[models.Project](ctx, a.Project)
		if err != nil || a.Server != 0 && a.Server != p.ServerID {
			return nil, unavailable
		}
		a.Server = p.ServerID
	} else if a.Project != 0 {
		return nil, unavailable
	}
	if name != "plan_add_server" && name != "test_connection" && name != "plan_preferences_update" {
		s, err = model.Find[models.Server](ctx, a.Server)
		if err != nil {
			return nil, unavailable
		}
	} else if a.Server != 0 {
		return nil, unavailable
	}
	switch name {
	case "refresh_inventory":
		op, e := actions.QueueScan(ctx, s)
		return object{"operationId": op.ID, "status": op.Status}, e
	case "get_live_monitoring_config", "compare_monitoring_config", "plan_monitoring_update", "plan_monitoring_patch":
		live, e := services.From(ctx).Administrator.LiveMonitor(ctx, s)
		if e != nil {
			return nil, e
		}
		if name == "get_live_monitoring_config" {
			return object{"live": live}, nil
		}
		if name == "plan_monitoring_patch" {
			a.Configuration, e = live.Patch(a.Configuration)
			if e != nil {
				return nil, e
			}
		}
		diff, e := live.Compare(a.Configuration)
		if e != nil {
			return nil, e
		}
		if name == "compare_monitoring_config" {
			return object{"revision": live.Revision, "comparison": diff}, nil
		}
		a.MonitorRevision = live.Revision
		monitorSummary = diff.Summary()
	case "get_monitoring_history", "get_monitoring_config", "get_diagnostics":
		query := model.Query[models.Observation]().WhereEq("server_id", s.ID)
		if name == "get_diagnostics" {
			query = query.WhereEq("kind", "diagnostics")
		} else {
			query = query.WhereEq("kind", "monitoring")
		}
		rows, e := query.Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		result := object{"serverId": s.ID, "observations": rows, "issues": actions.Attention(rows, date.Now(ctx))}
		checks := []object{}
		for _, row := range rows {
			for _, item := range row.Items.V {
				if name == "get_monitoring_config" {
					delete(item, "history")
					delete(item, "incidents")
				}
				if item["review"] == "redirect" && row.Issue == "" {
					observed, e1 := strconv.Atoi(item["observedStatus"])
					expected, e2 := strconv.Atoi(item["expectedStatus"])
					if e1 != nil || e2 != nil {
						continue
					}
					checks = append(checks, object{"status": "needs_confirmation", "severity": "info", "resource": item["url"], "serverId": s.ID, "observedStatus": observed, "expectedStatus": expected, "summary": "The website returns a redirect.", "nextActions": []string{"get_monitoring_config", "plan_monitoring_update"}})
				}
			}
		}
		result["confirmations"] = checks
		if name == "get_monitoring_config" {
			drafts, e := model.Query[models.MonitorDraft]().WhereEq("server_id", s.ID).OrderByDesc("id").Limit(10).Get(ctx)
			if e != nil {
				return nil, unavailable
			}
			result["drafts"] = drafts
			result["nextAction"] = "Drafts are local versions. Check observed expectations before planning a replacement."
		}
		return result, nil
	case "get_attention_items", "get_recovery_coverage", "get_maintenance_recommendations", "diagnose_incident", "get_verification_progress", "get_operational_health", "get_independence_report", "get_certificate_renewal_report", "get_recovery_report", "get_observation_status", "get_handover_report", "get_handover_blockers":
		report, e := readiness.Build(ctx, s)
		if e != nil {
			return nil, unavailable
		}
		switch name {
		case "get_attention_items":
			return object{"items": report.Insights.Attention, "nextAction": report.NextAction}, nil
		case "get_maintenance_recommendations":
			return object{"recommendations": report.Insights.Maintenance, "status": report.Status}, nil
		case "diagnose_incident":
			return object{"incidents": report.Insights.Incidents, "status": report.Status, "nextAction": report.NextAction}, nil
		case "get_verification_progress":
			return object{"observation": report.Observation, "renewals": report.Renewals, "progress": report.Insights.Progress}, nil
		case "get_recovery_coverage":
			return object{"recovery": report.Recovery, "nextAction": "Use plan_recovery_verification to test the newest local archives."}, nil
		case "get_certificate_renewal_report":
			return object{"renewals": report.Renewals, "groups": certificateChecks(report.Groups), "nextAction": "Check timer and coverage separately from natural rotation."}, nil
		case "get_recovery_report":
			return object{"recovery": report.Recovery, "nextAction": "Use list_backups and plan_verify_backup. Verify shared data separately."}, nil
		case "get_observation_status":
			return object{"observation": report.Observation, "nextAction": "Harbor matches clean shutdown intervals with server samples. Review missing evidence in Operational health."}, nil
		case "get_operational_health", "get_independence_report":
			return object{"status": report.Status, "nextAction": report.NextAction, "report": report}, nil
		}
		if name == "get_handover_blockers" {
			for i := range report.Groups {
				g := &report.Groups[i]
				g.Checks = slices.DeleteFunc(g.Checks, func(c readiness.Check) bool { return c.Passed })
			}
		}
		return object{"report": report}, nil
	case "list_operations":
		rows, e := model.Query[models.Operation]().WhereEq("server_id", s.ID).OrderByDesc("id").Limit(60).Get(ctx)
		if e != nil {
			return nil, unavailable
		}
		ops := []object{}
		for _, o := range rows {
			ops = append(ops, object{"operationId": o.ID, "kind": o.Kind, "status": o.Status, "createdAt": o.CreatedAt, "finishedAt": o.FinishedAt})
		}
		return object{"operations": ops}, nil
	case "get_schedule_policy":
		policy, e := models.LatestReview(ctx, p, "schedule")
		return object{"policy": policy}, e
	case "preview_deployment":
		rev, e := actions.Inspect(ctx, p, "revision")
		rev = strings.TrimSpace(rev)
		if e != nil || !revisionPattern.MatchString(rev) {
			return nil, unavailable
		}
		return object{"revision": rev, "branch": p.Branch, "projectId": p.ID}, nil
	}
	summary, e := additionalPreview(ctx, name, s, p, &a)
	if e != nil {
		return nil, e
	}
	if monitorSummary != "" {
		summary = monitorSummary + "\n" + summary
	}
	if summary == "" || len(summary) > 16000 {
		return nil, errors.New("Review unavailable or too large. Split the request into smaller changes.")
	}
	q := proposal{Args: a, Tool: name, Scope: models.PlanDigest(s, p, []any{name, a}), Summary: fmt.Sprintf("%s · %s · %s\n%s", s.Name, s.Host, p.Domain, summary), Expires: time.Now().Add(10 * time.Minute)}
	ticket := rand.Text()
	storeProposal(ticket, q)
	result := object{"status": "requires_approval", "ticket": ticket, "expires": q.Expires, "summary": q.Summary, "nextAction": "Call execute_approved_operation once. Review on the Mac."}
	describeTrust(ctx, s, result)
	return result, nil
}

func parseToolArguments(name string, data json.RawMessage) (toolArgs, error) {
	var args toolArgs
	if len(data) == 0 {
		data = json.RawMessage("{}")
	}
	if json.Unmarshal(data, &args) != nil {
		return args, errors.New("Check the input types in tools/list.")
	}
	if fields, strict := extensions[name]; strict || productionAction(name) != "" || slices.Contains([]string{"plan_autodeploy", "plan_provision", "check_project_compatibility", "get_provision_status", "get_launch_readiness", "get_project_configuration_status", "plan_runtime_action"}, name) || name == "execute_approved_operation" || name == "plan_recovery_verification" {
		if !strict {
			fields = toolsList[name]
		}
		var inputs map[string]json.RawMessage
		if json.Unmarshal(data, &inputs) != nil || inputs == nil {
			return args, errors.New("Supply an arguments object.")
		}
		for _, field := range strings.Fields(fields) {
			key := strings.TrimSuffix(field, "?")
			value, ok := inputs[key]
			if (!ok && key == field) || string(value) == "null" {
				return args, fmt.Errorf("Supply %s as described in tools/list.", key)
			}
			delete(inputs, key)
		}
		if len(inputs) > 0 {
			return args, errors.New("Unexpected arguments. Send only fields listed for this tool.")
		}
	}
	return args, nil
}

func certificateChecks(groups []readiness.Group) []readiness.Group {
	for i := range groups {
		groups[i].Checks = slices.DeleteFunc(groups[i].Checks, func(c readiness.Check) bool {
			return !slices.Contains([]string{"tls", "monitor", "rehearsal"}, c.Key) && !strings.HasPrefix(c.Key, "alias-")
		})
	}
	return groups
}

func describeTrust(ctx context.Context, s models.Server, result object) {
	if s.ID > 0 && services.From(ctx).Administrator.Trust(s) == "trusted" {
		result["status"] = "ready"
		result["requiresMacApproval"] = false
		result["nextAction"] = "Call execute_approved_operation once with this ticket. This server is trusted."
	}
}
