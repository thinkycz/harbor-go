package commandreviews

import (
	"app/actions"
	"app/models"
	"app/services"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	op, err := model.FromRoute[models.Operation](r, "operation")
	if err != nil {
		return web.Fail(err)
	}
	if op.Kind != "Custom SSH" || op.Status != "unknown" {
		return web.Abort(422)
	}
	if _, err = services.ReviewServer(r, op.ServerID, "Acknowledge uncertain command", actions.CommandReview(op), "approve"); err != nil {
		return web.Back()
	}
	if err = actions.ReviewCommand(r, op.ServerID, op.ID); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
