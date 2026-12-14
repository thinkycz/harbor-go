package adminplans

import (
	"app/actions"
	"app/commands"
	"app/handlers/activity"
	"app/models"
	"context"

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
	switch actions.AdminScope(form.Task) {
	case "project":
		p, err = model.Query[models.Project]().WhereEq("server_id", s.ID).Find(r, form.ProjectID)
		if err != nil {
			return web.Fail(err)
		}
	case "server":
		if form.ProjectID != 0 {
			return web.Abort(422)
		}
	default:
		return web.Abort(422)
	}
	plan := actions.AdminPlan(s, p, form.Task)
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
		Ticket   string `json:"ticket"`
		Revision string `json:"revision"`
		Draft    int64  `json:"draft"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if (form.Ticket == "") == (form.Draft == 0) {
		return web.Abort(422)
	}
	return activity.Run(r, s.ID, "Administration · "+s.Name, func(ctx context.Context) (any, error) {
		output, err := commands.DesktopTask(ctx, s, form.Ticket, form.Draft, form.Revision)
		if err == nil {
			_, _ = actions.QueueScan(ctx, s)
		}
		return map[string]any{"ok": err == nil, "output": output}, err
	})
}
