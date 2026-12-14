package scriptversions

import (
	"app/models"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Index(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	versions, err := model.Query[models.ScriptVersion]().WhereEq("project_id", p.ID).OrderByDesc("id").Limit(20).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(versions).WithHeader("Cache-Control", "no-store")
}
func Store(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	body, err := r.Validate[struct {
		Build   string `json:"build"`
		Migrate string `json:"migrate"`
		Post    string `json:"post"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	for _, step := range []string{body.Build, body.Migrate, body.Post} {
		if msg := models.InvalidStep(step); msg != "" {
			return web.Invalid("build", msg)
		}
	}
	v := models.ScriptVersion{ProjectID: p.ID, Build: body.Build, Migrate: body.Migrate, Post: body.Post}
	if err := model.Create(r, &v); err != nil {
		return web.Fail(err)
	}
	return web.JSON(v).WithHeader("Cache-Control", "no-store")
}
