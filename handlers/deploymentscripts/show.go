package deploymentscripts

import (
	"app/models"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	d, err := model.FromRoute[models.Deployment](r, "deployment")
	if err != nil {
		return web.Fail(err)
	}
	if d.ProjectID != p.ID || d.Settings.V["rollback"] != "" || d.Status != "success" {
		return web.Abort(404)
	}
	return web.JSON(models.Resource{"build": d.Settings.V["build"], "migrate": d.Settings.V["migrate"], "post": d.Settings.V["post"]}).WithHeader("Cache-Control", "no-store")
}
