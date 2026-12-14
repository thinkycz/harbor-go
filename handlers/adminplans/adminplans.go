package adminplans

import (
	"app/actions"
	"app/commands"
	"app/handlers/activity"
	"app/models"
	"context"
	"crypto/rand"
	"encoding/hex"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Task      string `json:"task"`
		ProjectID int64  `json:"projectId"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	var p models.Project
	switch form.Task {
	case "db-isolate", "db-stage", "db-activate", "db-verify", "db-migrate", "db-recover", "process", "renew-due", "worker", "schedule", "php", "renewal":
		p, err = model.Query[models.Project]().WhereEq("server_id", s.ID).Find(r, form.ProjectID)
		if err != nil {
			return web.Fail(err)
		}
	case "monitor", "disk", "clean-cache", "audit", "mysql-create", "packages", "firewall", "restart", "database":
		if form.ProjectID != 0 {
			return web.Abort(422)
		}
	default:
		return web.Abort(422)
	}
	raw := make([]byte, 24)
	rand.Read(raw)
	plan := models.OperationPlan{ServerID: s.ID, ProjectID: p.ID, Task: form.Task, Ticket: hex.EncodeToString(raw), Digest: models.PlanDigest(s, p, form.Task), State: "ready"}
	if err := model.Create(r, &plan); err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{"ticket": plan.Ticket}).WithHeader("Cache-Control", "no-store")
}

func Execute(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[struct {
		Ticket string `json:"ticket"`
		Draft  int64  `json:"draft"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if (form.Ticket == "") == (form.Draft == 0) {
		return web.Abort(422)
	}
	return activity.Run(r, s.ID, "Administration · "+s.Name, func(ctx context.Context) (any, error) {
		output, err := commands.DesktopTask(ctx, s, form.Ticket, form.Draft)
		if err == nil {
			_, _ = actions.QueueScan(ctx, s)
		}
		return map[string]any{"ok": err == nil, "output": output}, err
	})
}
