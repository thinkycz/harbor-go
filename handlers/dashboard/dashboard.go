package dashboard

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/readiness"
	"app/models"
	"go.laravel.com/date"
)

func Show(r *web.Request) *web.Response { return Directory(r, "Dashboard") }
func Directory(r *web.Request, page string) *web.Response {
	servers, err := model.Query[models.Server]().OrderByDesc("checked_at").OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	query := model.Query[models.Observation]().OrderBy("id")
	if page != "Dashboard" {
		query = query.WhereEq("kind", "health")
	}
	inventory, err := query.Get(r)
	if err != nil {
		return web.Fail(err)
	}
	ops, err := model.Query[models.Operation]().OrderByDesc("id").Limit(20).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	counts := map[int64]int{}
	projects, err := model.Query[models.Project]().Get(r)
	if err != nil {
		return web.Fail(err)
	}
	for _, project := range projects {
		counts[project.ServerID]++
	}
	health := []models.Observation{}
	grouped := map[int64][]models.Observation{}
	for _, o := range inventory {
		if o.Kind == "health" {
			health = append(health, o)
		}
		grouped[o.ServerID] = append(grouped[o.ServerID], o)
	}
	running, e := model.Query[models.Operation]().WhereEq("kind", "Server scan").WhereIn("status", []string{"queued", "running"}).Get(r)
	if e != nil {
		return web.Fail(e)
	}
	checking := map[int64]bool{}
	for _, op := range running {
		checking[op.ServerID] = true
	}
	props := inertia.Props{"checking": checking, "counts": counts, "servers": servers, "inventory": health, "operations": ops}
	if page == "Dashboard" {
		insights := map[int64]readiness.Insights{}
		issues := map[int64][]actions.Issue{}
		for _, s := range servers {
			report, e := readiness.Build(r, s)
			if e != nil {
				return web.Fail(e)
			}
			insights[s.ID] = report.Insights
			issues[s.ID] = actions.Attention(grouped[s.ID], date.Now(r))
		}
		props["insights"] = insights
		props["issues"] = issues
		releases, e := model.Query[models.Deployment]().OrderByDesc("id").Limit(6).Get(r)
		if e != nil {
			return web.Fail(e)
		}
		names := map[int64]string{}
		for _, p := range projects {
			names[p.ID] = p.Domain
		}
		props["releases"] = releases
		props["domains"] = names
	}
	return inertia.Render(page, props)
}
