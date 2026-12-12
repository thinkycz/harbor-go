package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/dashboard"
	"app/handlers/passwordlinks"
	"app/handlers/passwordresets"
	"app/handlers/registrations"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/verification"
)

func Web(route *routing.Router, _ *config.Config) {
	route.Get("/", dashboard.Home)

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store).
			Middleware(middleware.ThrottlePerMinute(30).WithBucket("login"))
		route.Get("/register", registrations.Create)
		route.Post("/register", registrations.Store).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("registration"))
		route.Get("/forgot-password", passwordlinks.Create).Name("password.request")
		route.Post("/forgot-password", passwordlinks.Store).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("password-link"))
		route.Get("/reset-password/{token}", passwordresets.Create).Name("password.reset")
		route.Get("/reset-password", func(*web.Request) *web.Response {
			return web.RedirectRoute("password.request")
		})
		route.Post("/reset-password", passwordresets.Store).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("password-reset"))
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy)
		route.Get("/dashboard", dashboard.Show).Name("dashboard")
		route.Get("/settings", settings.Edit).Name("settings.edit")
		route.Post("/settings/profile", settings.Update)
		route.Post("/settings/password", settings.UpdatePassword).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("password-change"))
		route.Get("/verify-email", verification.Create).Name("verification.notice")
		route.Post("/verify-email", verification.Store).
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-send"))
		route.Get("/email/verify/{id}/{hash}", verification.Show).Name("verification.verify").
			Middleware(middleware.ThrottlePerMinute(6).WithBucket("verification-link"))
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
