package scans

import (
	"fmt"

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
	op, err := actions.QueueScan(r, s)
	if err != nil {
		return web.Fail(err)
	}
	if r.WantsJSON() {
		return web.JSON(op)
	}
	return web.Redirect(fmt.Sprintf("/operations/%d", op.ID))
}
