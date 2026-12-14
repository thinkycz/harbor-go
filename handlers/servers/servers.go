package servers

import (
	"fmt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"net/url"
	"time"

	"app/actions"
	"app/handlers/dashboard"
	"app/handlers/serverinput"
	"app/models"
	"app/services"
)

func Index(r *web.Request) *web.Response {
	return dashboard.Directory(r, "Servers")
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[serverinput.Form]()
	if err != nil {
		return web.Fail(err)
	}
	identity, err := services.From(r).Probe(r, form.Connection())
	if err != nil {
		return web.Invalid("host", err.Error())
	}
	server := models.Server{
		Name: form.Name, Environment: form.Environment,
		Host: form.Host, Username: form.Username, Port: form.Port, KeyPath: form.KeyPath,
		OS: identity.OS, RemoteUser: identity.User, CheckedAt: date.Now(r),
	}
	if err := model.Create(r, &server); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("name", "That server name is already in use.")
		}
		return web.Fail(err)
	}
	if _, err := actions.QueueScan(r, server); err != nil {
		return web.Fail(err)
	}
	if form.Fresh {
		return web.Redirect(fmt.Sprintf("/servers/%d?tab=software&fresh=1&timezone=%s", server.ID, url.QueryEscape(form.Timezone)))
	}
	return web.Redirect("/servers")
}

func Update(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	form, err := r.Validate[serverinput.Form]()
	if err != nil {
		return web.Fail(err)
	}
	if form.Host != s.Host || form.Port != s.Port {
		return web.Invalid("host", "Register a different SSH endpoint as a new server.")
	}
	identity, err := services.From(r).Probe(r, form.Connection())
	if err != nil {
		return web.Invalid("host", err.Error())
	}
	busy, err := model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereIn("status", []string{"queued", "running", "unknown"}).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if len(busy) != 0 {
		return web.Invalid("host", "Resolve ongoing or unknown operations first.")
	}
	previous := s
	s.Name, s.Environment, s.Username, s.KeyPath = form.Name, form.Environment, form.Username, form.KeyPath
	s.OS, s.RemoteUser, s.CheckedAt = identity.OS, identity.User, date.Now(r)
	if err := model.Save(r, &s); err != nil {
		if db.IsUniqueViolation(err) {
			return web.Invalid("name", "That server name is already in use.")
		}
		return web.Fail(err)
	}
	services.From(r).Administrator.LockServer(previous)
	if _, err := actions.QueueScan(r, s); err != nil {
		return web.Fail(err)
	}
	return web.Redirect(fmt.Sprintf("/servers/%d", s.ID))
}

func Show(r *web.Request) *web.Response {
	s, err := model.FromRoute[models.Server](r, "server")
	if err != nil {
		return web.Fail(err)
	}
	inventory, err := model.Query[models.Observation]().WhereEq("server_id", s.ID).OrderBy("id").Get(r)
	if err != nil {
		return web.Fail(err)
	}
	ops, err := model.Query[models.Operation]().WhereEq("server_id", s.ID).OrderByDesc("id").Limit(10).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	audits, err := model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereEq("kind", "Administrator audit").WhereEq("target", s.RemoteUser).WhereEq("status", "success").OrderByDesc("id").Limit(1).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	projects, err := model.Query[models.Project]().WhereEq("server_id", s.ID).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	hosts := map[string]int64{}
	dependencies := map[string][]string{}
	for _, p := range projects {
		hosts[p.Domain] = p.ID
		for _, tool := range actions.ProjectSoftware(p) {
			dependencies[tool] = append(dependencies[tool], p.Domain)
		}
	}
	history, err := actions.ServerHistory(r, s.ID)
	if err != nil {
		return web.Fail(err)
	}
	return inertia.Render("Server", inertia.Props{"readiness": actions.ServerReadiness(inventory, history, time.Now()), "dependencies": dependencies, "attention": actions.Attention(inventory, time.Now()), "websites": hosts, "audits": audits, "server": s, "inventory": inventory, "operations": ops})
}
