package schedulepolicies

import (
	"app/models"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

func Store(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	s, err := model.Find[models.Server](r, p.ServerID)
	if err != nil {
		return web.Fail(err)
	}
	f, err := r.Bind[struct {
		Scope string `json:"scope"`
		State string `json:"state"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	if p.Kind != "Laravel PHP" || (f.Scope != models.ScheduleScope(s, p) && f.Scope != models.ReviewScope(s, p)) || (f.State != "inactive" && f.State != "active" && f.State != "review") {
		return web.Invalid("state", "Refresh the project and select a scheduler policy.")
	}
	v := models.ProjectReview{ServerID: s.ID, ProjectID: p.ID, Scope: models.ScheduleScope(s, p), Area: "schedule", State: f.State}
	if err = model.Create(r, &v); err != nil {
		return web.Fail(err)
	}
	return web.JSON(v).WithHeader("Cache-Control", "no-store")
}
