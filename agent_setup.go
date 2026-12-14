package main

import (
	"app/actions"
	"app/models"
	"context"
	"go.laravel.com/model"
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
		return "Review each missing component separately with plan_software_install. Refresh inventory and check compatibility again."
	case "verification_required":
		return "Refresh inventory and check the unverified requirements on the selected runtime."
	default:
		return "Resolve the listed version or service blockers before planning the website."
	}
}

func setupLocked(a toolArgs) object {
	return object{"serverId": a.Server, "status": "requires_authentication", "nextAction": "Unlock administrator access in Harbor, then request a new plan. Never reuse an execution ticket."}
}
