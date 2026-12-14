package projectchecks

import (
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Show(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Query[struct {
		Source string `json:"source"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Source != "releases" && form.Source != "revision" && form.Source != "readiness" && form.Source != "application" && (p.Links.V[form.Source] != "exclusive" || !(strings.HasPrefix(form.Source, "systemd:") || strings.HasPrefix(form.Source, "supervisor:"))) {
		return web.Abort(404)
	}
	text, err := actions.Inspect(r, p, form.Source)
	if err != nil {
		return web.Abort(502)
	}
	return web.Text(text).WithHeader("Cache-Control", "no-store")
}
