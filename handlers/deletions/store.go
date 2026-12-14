package deletions

import (
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Bind[actions.Deletion]()
	if err != nil {
		return web.Abort(422)
	}
	res, err := actions.DeleteProject(r, p, form)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(res).WithHeader("Cache-Control", "no-store")
}
