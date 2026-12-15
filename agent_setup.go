package main

import (
	"app/actions"
	"app/models"
	"context"
	"go.laravel.com/model"
	"strings"
	"time"
)

func setupStatus(ctx context.Context, id int64, history bool) (object, error) {
	rows, err := model.Query[models.Observation]().WhereEq("server_id", id).Get(ctx)
	if err != nil {
		return nil, unavailable
	}
	h, err := actions.ServerHistory(ctx, id)
	if err != nil {
		return nil, unavailable
	}
	r := actions.ServerReadiness(rows, h, time.Now())
	out := object{"serverId": id, "status": r.Status, "nextAction": r.Next, "checks": r.Checks}
	if history {
		out["history"] = h
	}
	if len(h) > 0 {
		out["operationId"] = h[0].OperationID
		out["stage"] = h[0].Stage
	}
	return out, nil
}

func compatibilityAdvice(state string) string {
	switch state {
	case "ready":
		return "Review the website settings with plan_provision."
	case "requires_configuration":
		return "Review each missing component separately using the tool listed in blockers. Refresh inventory and check compatibility again."
	case "verification_required":
		return "Refresh inventory and check the unverified requirements on the selected runtime."
	default:
		return "Resolve the listed version or service blockers before planning the website."
	}
}

func setupLocked(a toolArgs) object {
	return object{"serverId": a.Server, "status": "requires_authentication", "nextAction": "Unlock administrator access in Harbor, then request a new plan. Never reuse an execution ticket."}
}

func productionAction(tool string) string {
	switch tool {
	case "plan_open_preview":
		return "open_preview"
	case "plan_launch":
		return "launch"
	case "plan_restrict_access":
		return "restrict"
	case "plan_project_configuration":
		return "configure"
	}
	return ""
}
func productionResponse(state actions.ProductionStatus) object {
	status := state.Access
	if state.PublicPreview && state.PreviewVerified {
		status = "public_preview"
	} else if len(state.Blockers) > 0 {
		status = "blocked"
	}
	return object{"status": status, "production": state, "nextAction": state.Next}
}

func siteArguments(a toolArgs) object {
	args := object{"serverId": a.Server, "path": a.Path}
	if a.Environment != "" {
		args["environment"] = a.Environment
	}
	if a.PHP != "" {
		args["php"] = a.PHP
	}
	if a.Profile != "" {
		args["profile"] = a.Profile
	}
	return args
}

func compatibilityResponse(a toolArgs, d actions.Detection) object {
	status := d.CompatibilityStatus()
	out := object{"serverId": a.Server, "status": status, "requirements": d.Compatibility, "nextAction": compatibilityAdvice(status), "detection": d}
	if status == "ready" {
		return out
	}
	out["resume"] = object{"tool": "check_project_compatibility", "arguments": siteArguments(a)}
	var blockers []object
	for _, req := range d.Compatibility {
		if req.State == "installed" {
			continue
		}
		item := object{"name": req.Name, "state": req.State, "reason": req.Reason}
		switch {
		case strings.HasPrefix(req.Install, "start-php"):
			item["tool"] = "plan_runtime_action"
			item["arguments"] = object{"serverId": a.Server, "php": d.Spec.PHP, "action": "start"}
		case req.Install != "":
			item["tool"] = "plan_software_install"
			item["arguments"] = object{"serverId": a.Server, "software": req.Install}
		case req.State == "unverified":
			item["tool"] = "refresh_inventory"
			item["arguments"] = object{"serverId": a.Server}
		}
		blockers = append(blockers, item)
	}
	out["blockers"] = blockers
	return out
}
