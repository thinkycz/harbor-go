package operations

import (
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	ops, err := model.Query[models.Operation]().OrderByDesc("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	servers, err := model.Query[models.Server]().OrderBy("name").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	tasks, err := services.History(r, 0)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Operations", inertia.Props{"tasks": tasks, "operations": ops, "servers": servers})
}

func Show(r *web.Request) *web.Response {
	op, err := model.FromRoute[models.Operation](r, "operation")
	if err != nil {
		return web.Fail(err)
	}
	props := inertia.Props{"operation": op, "advice": op.RecoveryAdvice()}
	if server, err := model.Find[models.Server](r, op.ServerID); err == nil {
		props["server"] = server
	} else if !db.IsNotFound(err) {
		return web.Fail(err)
	}
	if op.Kind == "Deploy" || op.Kind == "Rollback" {
		deployment, err := model.Query[models.Deployment]().WhereEq("operation_id", op.ID).First(r)
		if err != nil && !db.IsNotFound(err) {
			return web.Fail(err)
		}
		if err == nil {
			props["deployment"] = deployment
			props["ownerJob"] = deployment.Settings.V["execution"] == "owner"
			exists, err := model.Query[models.Project]().WhereEq("id", deployment.ProjectID).WhereEq("server_id", op.ServerID).Exists(r)
			if err != nil {
				return web.Fail(err)
			}
			if exists {
				props["projectId"] = deployment.ProjectID
			}
		}
	}
	return inertia.Render("Operation", props)
}
