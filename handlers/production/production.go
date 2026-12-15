package production

import (
	"app/actions"
	"app/handlers/activity"
	"app/models"
	"app/services"
	"context"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	p, e := model.FromRoute[models.Project](r, "project")
	if e != nil {
		return web.Fail(e)
	}
	s, e := model.Find[models.Server](r, p.ServerID)
	if e != nil {
		return web.Fail(e)
	}
	form, e := r.Validate[struct {
		Action string `json:"action"`
	}]()
	if e != nil {
		return web.Fail(e)
	}
	return activity.Run(r, s.ID, "Production · "+p.Domain, func(ctx context.Context) (any, error) {
		state, err := actions.Production(ctx, s, p, "status", "")
		if err != nil {
			return nil, err
		}
		if form.Action == "status" {
			return state, nil
		}
		summary, err := actions.ProductionReview(p, form.Action, state)
		if err != nil {
			return nil, err
		}
		if _, err = services.ServerDialog(ctx, s, "Review production change", summary, "approve"); err != nil {
			return nil, err
		}
		result, err := actions.Production(ctx, s, p, form.Action, state.Revision)
		if err != nil {
			return nil, err
		}
		return result, nil
	})
}
