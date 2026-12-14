package navigation

import (
	"app/models"
	"fmt"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

type item struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

func Index(r *web.Request) *web.Response {
	query, err := r.Query[struct {
		Server int64 `json:"server"`
	}]()
	if err != nil {
		return web.Fail(err)
	}
	servers, err := model.Query[models.Server]().OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	items := []item{}
	for _, s := range servers {
		items = append(items, item{"Server · " + s.Name, fmt.Sprintf("/servers/%d/projects", s.ID)})
		if query.Server != s.ID {
			continue
		}
		projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).OrderBy("name").Get(r)
		if err != nil {
			return web.Fail(err)
		}
		items = append(items, item{"Needs attention", fmt.Sprintf("/servers/%d", s.ID)}, item{"Add website", fmt.Sprintf("/servers/%d/projects?tab=create", s.ID)})
		for _, p := range projects {
			items = append(items, item{"Deploy · " + p.Name, fmt.Sprintf("/projects/%d?tab=deployments", p.ID)}, item{"Logs · " + p.Name, fmt.Sprintf("/projects/%d?tab=logs", p.ID)})
			items = append(items, item{"Website · " + p.Name, fmt.Sprintf("/projects/%d", p.ID)})
		}
	}
	return web.JSON(items).WithHeader("Cache-Control", "no-store")
}
