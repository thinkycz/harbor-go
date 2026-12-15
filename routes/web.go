package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/activity"
	"app/handlers/adminplans"
	"app/handlers/adminsessions"
	"app/handlers/backups"
	"app/handlers/commandreviews"
	"app/handlers/connectiontests"
	"app/handlers/dashboard"
	"app/handlers/deletions"
	"app/handlers/deploymentpreviews"
	"app/handlers/deployments"
	"app/handlers/deploymentscripts"
	"app/handlers/handovers"
	"app/handlers/health"
	"app/handlers/monitoring"
	"app/handlers/navigation"
	"app/handlers/operations"
	"app/handlers/production"
	"app/handlers/projectadoptions"
	"app/handlers/projectchecks"
	"app/handlers/projects"
	"app/handlers/provisions"
	"app/handlers/readiness"
	"app/handlers/resourcechanges"
	"app/handlers/restores"
	"app/handlers/rollbacks"
	"app/handlers/scans"
	"app/handlers/schedulepolicies"
	"app/handlers/scriptversions"
	"app/handlers/servers"
	"app/handlers/settings"
	"app/handlers/setup"
)

func Web(route *routing.Router, _ *config.Config) {
	route.Post("/servers/{server}/backup-checks", backups.Check)
	route.Post("/servers/{server}/setup", setup.Store)
	route.Get("/servers/{server}/setup-prerequisites", setup.Prerequisites)
	route.Post("/servers/{server}/server-provisions", setup.Server)
	route.Get("/servers/{server}/server-provisions", setup.Status)
	route.Post("/projects/{project}/production", production.Store)
	route.Post("/projects/{project}/managed-services", setup.Service)
	route.Post("/activity/cancel", activity.Cancel)
	route.Post("/activity/results", activity.Result)
	route.Get("/activity/live", activity.Index)
	route.Get("/", dashboard.Show)
	route.Post("/servers/{server}/detect", provisions.Detect)
	route.Post("/servers/{server}/postgres-sites", provisions.Postgres)
	route.Get("/navigation", navigation.Index)
	route.Get("/servers/{server}/sudo-session", adminsessions.Show)
	route.Post("/servers/{server}/admin-executions", adminplans.Execute)
	route.Post("/servers/{server}/admin-plans", adminplans.Store)
	route.Get("/projects/{project}/script-versions", scriptversions.Index)
	route.Post("/projects/{project}/script-versions", scriptversions.Store)
	route.Post("/projects/{project}/deployment-previews", deploymentpreviews.Store)
	route.Post("/settings/codex", settings.Connect)
	route.Get("/settings", settings.Show)
	route.Post("/settings", settings.Store)
	route.Get("/dashboard", dashboard.Show)
	route.Get("/servers", servers.Index)
	route.Post("/servers", servers.Store)
	route.Put("/servers/{server}", servers.Update)
	route.Post("/server-connection-tests", connectiontests.Store)
	route.Get("/servers/{server}/monitoring", monitoring.Show)
	route.Get("/servers/{server}/readiness", readiness.Show)
	route.Post("/servers/{server}/readiness", readiness.Store)
	route.Post("/servers/{server}/monitoring/compare", monitoring.Compare)
	route.Post("/servers/{server}/monitoring", monitoring.Store)
	route.Get("/servers/{server}/backups", backups.Show)
	route.Post("/servers/{server}/backup-retention", backups.Update)
	route.Post("/servers/{server}/restores", restores.Store)
	route.Post("/servers/{server}/backups/{project}", backups.Store)
	route.Get("/servers/{server}/handover", handovers.Show)
	route.Get("/servers/{server}", servers.Show)
	route.Post("/servers/{server}/scans", scans.Store)
	route.Post("/servers/{server}/health", health.Store)
	route.Get("/operations", operations.Index)
	route.Post("/operations/{operation}/review", commandreviews.Store)
	route.Get("/operations/{operation}", operations.Show)
	route.Get("/projects", func(*web.Request) *web.Response { return web.Redirect("/servers") })
	route.Get("/servers/{server}/projects", projects.Index)
	route.Get("/projects/{project}", projects.Show)
	route.Post("/projects/{project}/schedule-policy", schedulepolicies.Store)
	route.Get("/projects/{project}/checks", projectchecks.Show)
	route.Post("/projects/{project}/deletions", deletions.Store)
	route.Delete("/projects/{project}", projects.Destroy)
	route.Post("/project-adoptions/batch", projectadoptions.StoreBatch)
	route.Post("/project-adoptions", projectadoptions.Store)
	route.Put("/project-adoptions/{project}", projectadoptions.Update)
	route.Get("/projects/{project}/deployments/{deployment}/script", deploymentscripts.Show)
	route.Post("/projects/{project}/deploy-now", deployments.Quick)
	route.Post("/projects/{project}/deployments", deployments.Store)
	route.Post("/projects/{project}/rollbacks", rollbacks.Store)
	route.Post("/servers/{server}/resource-changes", resourcechanges.Store)
	route.Post("/servers/{server}/provisions", provisions.Store)
	route.Fallback(func(*web.Request) *web.Response { return web.Abort(404) })
}
