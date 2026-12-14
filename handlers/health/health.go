package health

import (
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
	if err := actions.RefreshHealth(r, s); err != nil {
		return web.Fail(err)
	}
	return web.Back()
}
