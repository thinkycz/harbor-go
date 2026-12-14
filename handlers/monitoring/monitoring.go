package monitoring

import (
	"app/models"
	"app/services"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Show(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	rows, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).WhereEq("kind", "monitoring").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	drafts, err := model.Query[models.MonitorDraft]().WhereEq("server_id", s.ID).OrderByDesc("id").Limit(10).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]any{"history": rows, "drafts": drafts}).WithHeader("Cache-Control", "no-store")
}

func Store(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	input, err := r.Bind[struct {
		Configuration string `json:"configuration"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if err := services.ValidateMonitor([]byte(input.Configuration)); err != nil {
		return web.Invalid("configuration", err.Error())
	}
	draft := models.MonitorDraft{ServerID: s.ID, Configuration: input.Configuration}
	if err := model.Create(r, &draft); err != nil {
		return web.Fail(err)
	}
	return web.JSON(draft).WithHeader("Cache-Control", "no-store")
}
