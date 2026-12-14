package dashboard

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
)

func Show(r *web.Request) *web.Response { return Directory(r, "Dashboard") }
func Directory(r *web.Request, page string) *web.Response {
	servers, err := model.Query[models.Server]().OrderByDesc("checked_at").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	inventory, err := model.Query[models.Observation]().WhereEq("kind", "health").Get(r)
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
	return inertia.Render(page, inertia.Props{"counts": counts, "servers": servers, "inventory": inventory, "operations": ops})
}
