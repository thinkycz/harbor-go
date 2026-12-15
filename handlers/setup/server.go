package setup

import (
	"app/actions"
	"app/handlers/activity"
	"app/models"
	"app/services"
	"context"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Server(r *web.Request) *web.Response {
	s, e := model.FromRoute[models.Server](r, "server")
	if e != nil {
		return web.Fail(e)
	}
	form, e := r.Validate[struct {
		Software string `json:"software"`
		Timezone string `json:"timezone"`
	}]()
	if e != nil {
		return web.Fail(e)
	}
	return activity.Run(r, s.ID, "Server setup · "+s.Name, func(ctx context.Context) (any, error) {
		p, e := actions.PlanSetup(ctx, s, form.Software, form.Timezone)
		if e != nil {
			return map[string]string{"message": e.Error()}, e
		}
		if _, e = services.ServerDialog(ctx, s, "Review server setup", p.Summary, "approve"); e != nil {
			return nil, e
		}
		msg, e := actions.ApplySetup(ctx, s, p)
		return map[string]string{"message": msg}, e
	})
}
func Status(r *web.Request) *web.Response {
	s, e := model.FromRoute[models.Server](r, "server")
	if e != nil {
		return web.Fail(e)
	}
	history, e := actions.ServerHistory(r, s.ID)
	if e != nil {
		return web.Fail(e)
	}
	return web.JSON(history).WithHeader("Cache-Control", "no-store")
}
func Service(r *web.Request) *web.Response {
	p, e := model.FromRoute[models.Project](r, "project")
	if e != nil {
		return web.Fail(e)
	}
	s, e := model.Find[models.Server](r, p.ServerID)
	if e != nil {
		return web.Fail(e)
	}
	f, e := r.Validate[struct {
		Name   string `json:"name"`
		Action string `json:"action"`
		Class  string `json:"class"`
	}]()
	if e != nil {
		return web.Fail(e)
	}
	summary, e := actions.ServiceReview(p, f.Name, f.Action, f.Class)
	if e != nil {
		return web.Abort(422)
	}
	return activity.Run(r, s.ID, summary, func(ctx context.Context) (any, error) {
		if f.Action != "status" {
			if _, e := services.ServerDialog(ctx, s, "Review website service", summary, "approve"); e != nil {
				return nil, e
			}
		}
		result, e := actions.ServiceAction(ctx, s, p, f.Name, f.Action, f.Class)
		if e != nil {
			return nil, e
		}
		return result, nil
	})
}

func Prerequisites(r *web.Request) *web.Response {
	s, e := model.FromRoute[models.Server](r, "server")
	if e != nil {
		return web.Fail(e)
	}
	f, e := services.FreshProbe(r, s)
	if e != nil {
		return web.JSON(map[string]string{"message": e.Error()}).WithHeader("Cache-Control", "no-store")
	}
	return web.JSON(map[string]bool{"bootstrap": f.Bootstrap}).WithHeader("Cache-Control", "no-store")
}
