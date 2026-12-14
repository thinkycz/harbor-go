package projects

import (
	"fmt"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Index(r *web.Request) *web.Response {
	server, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	projects, err := model.Query[models.Project]().WhereEq("server_id", server.ID).OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	inventory, err := model.Query[models.Observation]().WhereEq("server_id", server.ID).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	plans, err := model.Query[models.Provision]().WhereEq("server_id", server.ID).WhereIn("status", []string{"prepare", "finish"}).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	ids := db.Table("deployments").SelectRaw("max(id)").WhereIn("project_id", db.Table("projects").Select("id").WhereEq("server_id", server.ID)).GroupBy("project_id")
	latest, err := model.Query[models.Deployment]().WhereIn("id", ids).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, o := range inventory {
		if o.Kind == "projects" {
			actions.ClassifyCheckouts(o.Items.V, projects)
		}
	}
	return inertia.Render("Projects", inertia.Props{"latest": latest, "plans": plans, "server": server, "projects": projects, "inventory": inventory})
}

func Show(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	s, err := model.Find[models.Server](r, p.ServerID)
	if err != nil {
		return web.Fail(err)
	}
	inventory, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	releases, err := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").Limit(10).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	dbReview, err := models.LatestReview(r, p, "database")
	if err != nil {
		return web.Fail(err)
	}
	schedule, err := models.LatestReview(r, p, "schedule")
	if err != nil {
		return web.Fail(err)
	}
	if models.ScheduleMatches(s, p, schedule, releases) {
		schedule.Scope = models.ScheduleScope(s, p)
	}
	return inertia.Render("Project", inertia.Props{"scheduleScope": models.ScheduleScope(s, p), "databaseReview": dbReview, "schedulePolicy": schedule, "reviewScope": models.ReviewScope(s, p), "deployments": releases, "project": p, "server": s, "inventory": inventory})
}

func Destroy(r *web.Request) *web.Response {
	p, err := model.FromRoute[models.Project](r, "project")
	if err != nil {
		return web.Fail(err)
	}
	busy, err := actions.Busy(r, p.ID)
	if err != nil {
		return web.Fail(err)
	}
	if busy {
		return web.Invalid("project", actions.ErrBusy.Error())
	}
	if err := model.Delete(r, &p); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/servers/%d/projects", p.ServerID))
}
