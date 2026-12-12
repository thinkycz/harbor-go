package bootstrap

import (
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Users:  []laravel.UserProvider{laravel.Users[models.User](models.Users{})},
		Views:  resources.Views,
		Errors: web.Errors{DontFlash: []string{"token"}},

		Drivers:    []db.Driver{postgres.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

type userSummary struct {
	ID              int64      `json:"id"`
	Email           string     `json:"email"`
	Locale          string     `json:"locale"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
}

func share(r *web.Request) (inertia.Props, error) {
	var summary *userSummary
	locale := models.DefaultLocale
	if user := models.CurrentUser(r); user != nil {
		locale = user.Locale
		summary = &userSummary{ID: user.ID, Email: user.Email, Locale: locale, EmailVerifiedAt: user.EmailVerifiedAt}
	}
	return inertia.Props{
		"app": map[string]any{
			"name":    config.From(r).App.Name,
			"locale":  locale,
			"locales": models.SupportedLocales(),
		},
		"auth": map[string]any{"user": summary},
	}, nil
}
