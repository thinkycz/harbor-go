package bootstrap

import (
	"os"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"app/actions"
	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/jobs"
	"app/listeners"
	"app/middleware"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
)

func Options() laravel.Options {
	return laravel.Options{
		Ticks: []laravel.Tick{
			{Name: "deployments", Every: 2 * time.Second, Immediately: true, Run: actions.Deployments, When: func(host laravel.Host) bool { return host.IsServer() }},
			{Name: "scans", Every: time.Second, Immediately: true, Run: actions.NextScan, When: func(host laravel.Host) bool { return host.IsServer() }},
		},
		Routes: laravel.Routes{
			Web:    routes.Web,
			API:    routes.API,
			Health: "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Global.Prepend(middleware.Local{Origin: cfg.App.URL})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Views:  resources.Views,
		Errors: web.Errors{DontFlash: []string{"token", "keyPath", "value", "build", "migrate", "post"}},

		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	defaults, err := models.Defaults(r)
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
	cli := quote(exe)
	if services.Laboratory() {
		cli = "HARBOR_MODE=lab HARBOR_DATA_DIR=" + quote(os.Getenv("HARBOR_DATA_DIR")) + " " + cli
	}
	return inertia.Props{"cli": cli, "laboratory": services.Laboratory(), "defaults": defaults, "app": map[string]string{"name": "Harbor", "locale": "en"}}, nil
}
