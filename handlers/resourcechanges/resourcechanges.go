package resourcechanges

import (
	"app/handlers/activity"
	"app/services"
	"context"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[actions.Change]()
	if err != nil {
		return web.Abort(422)
	}
	if form.Action == "view" || form.Action == "preview" || form.Action == "test" {
		res, e := actions.Manage(r, s, form)
		if e != nil {
			return web.Fail(e)
		}
		return web.JSON(res).WithHeader("Cache-Control", "no-store")
	}
	return activity.Run(r, s.ID, "Manage resources · "+s.Name, func(ctx context.Context) (any, error) {
		res, e := actions.Manage(ctx, s, form)
		if e != nil {
			return nil, e
		}
		if !res.OK || res.Warning {
			services.Milestone(ctx, "warning", "Change unconfirmed. Verify the resource and review the operation before retrying.")
		}
		return res, nil
	})
}
