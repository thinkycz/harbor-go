package dashboard

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/models"
)

func Home(r *web.Request) *web.Response {
	if models.CurrentUser(r) == nil {
		return web.RedirectRoute("login")
	}
	return web.RedirectRoute("dashboard")
}

func Show(*web.Request) *web.Response {
	return inertia.Render("Dashboard")
}
