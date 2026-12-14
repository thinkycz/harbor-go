package feature_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"app/models"
	"app/services"
	"app/tests"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestConnectionChangeRequiresValidProbe(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "server", Host: "alias", RemoteUser: "old", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	services.From(ctx).Probe = func(_ context.Context, in services.Connection) (services.Identity, error) {
		if in.Username != "new" {
			return services.Identity{}, errors.New("Denied")
		}
		return services.Identity{User: "new", OS: "Ubuntu"}, nil
	}
	f := map[string]any{"name": "new server", "host": "alias", "username": "bad", "environment": "production"}
	c.PutJSON("/servers/1", f).AssertStatus(422)
	c.Get("/servers/1").AssertInertia("Server").AssertProp("server.remoteUser", "old")
	f["username"] = "new"
	f["host"] = "other"
	c.PutJSON("/servers/1", f).AssertStatus(422)
	f["host"] = "alias"
	c.PutJSON("/servers/1", f).AssertRedirect("/servers/1")
	c.Get("/servers/1").AssertInertia("Server").AssertProp("server.remoteUser", "new").AssertProp("operations.0.status", "queued")
	c.PutJSON("/servers/1", f).AssertStatus(422)
}

func TestReviewedBatchAndHandover(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "server", Host: "alias", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	now := date.Now(ctx)
	rows := []models.Resource{}
	forms := []map[string]any{}
	for _, name := range []string{"first", "second"} {
		root := "/srv/" + name
		rows = append(rows, models.Resource{"name": name, "owner": "site", "current": root + "/releases/1", "root": root, "revision": strings.Repeat("b", 40)})
		forms = append(forms, map[string]any{"serverId": s.ID, "kind": "Static site", "name": name, "root": root, "current": root + "/releases/1", "checkedAt": now.Format(time.RFC3339Nano), "trigger": "none", "workflow": "static-release", "domain": name + ".test", "branch": "main", "repo": "git@example.test:demo/repo.git"})
	}
	o := models.Observation{ServerID: s.ID, Kind: "projects", CheckedAt: &now, Items: db.NewJSON(rows)}
	if err := model.Create(ctx, &o); err != nil {
		t.Fatal(err)
	}
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		t.Fatal("remote write during local adoption")
		return nil, nil
	}
	batch := map[string]any{"projects": forms}
	c.PostJSON("/project-adoptions/batch", batch).AssertStatus(422)
	batch["confirm"] = true
	forms[1]["current"] = "/srv/changed"
	c.PostJSON("/project-adoptions/batch", batch).AssertStatus(422)
	if projects, err := model.Query[models.Project]().Get(ctx); err != nil || len(projects) != 0 {
		t.Fatal("partial adoption")
	}
	forms[1]["current"] = rows[1]["current"]
	forms[1]["branch"] = "-unsafe"
	c.PostJSON("/project-adoptions/batch", batch).AssertStatus(422)
	forms[1]["branch"] = "main"
	c.PostJSON("/project-adoptions/batch", batch).AssertRedirect("/servers/1/projects")
	c.Get("/projects/1").AssertInertia("Project").AssertProp("project.settings.trigger", "active")
	c.Get("/servers/1/handover").AssertSee("Workflow static-release").AssertSee("triggers active").AssertSee("staging renewal").AssertSee("Recovery guide")
	p, err := model.Find[models.Project](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	f := forms[0]
	f["updatedAt"] = p.UpdatedAt.Format(time.RFC3339Nano)
	f["workflow"] = "blocked-reset"
	f["deployKey"] = "harbor-demo"
	c.PutJSON("/project-adoptions/1", f).AssertStatus(422)
	f["repo"] = "git@github.com:org/demo.git"
	f["deployKey"] = "harbor-../default"
	c.PutJSON("/project-adoptions/1", f).AssertStatus(422)
	f["deployKey"] = "harbor-demo"
	c.PutJSON("/project-adoptions/1", f).AssertRedirect("/projects/1")
	c.Get("/projects/1").AssertInertia("Project").AssertProp("project.settings.deployKey", "harbor-demo")
	req := map[string]any{"token": strings.Repeat("e", 32), "health": "/", "scheme": "https", "instances": 1, "confirm": true}
	c.PostJSON("/projects/1/deployments", req).AssertStatus(422).AssertSee("unsafe Forge workflow")
	p, err = model.Find[models.Project](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	f["updatedAt"] = p.UpdatedAt.Format(time.RFC3339Nano)
	f["workflow"] = "static-release"
	c.PutJSON("/project-adoptions/1", f).AssertRedirect("/projects/1")
	c.PostJSON("/projects/1/deployments", req).AssertStatus(422).AssertSee("preview")
	p, err = model.Find[models.Project](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	req["reviewedAt"] = p.UpdatedAt.Format(time.RFC3339Nano)
	req["expectedRevision"] = strings.Repeat("a", 40)
	for _, key := range []string{"build", "migrate", "post"} {
		req[key] = "php artisan migrate:fresh --force"
		c.PostJSON("/projects/1/deployments", req).AssertStatus(422).AssertSee("reset commands")
		req[key] = "echo hook"
		c.PostJSON("/projects/1/deployments", req).AssertStatus(422).AssertSee("cannot run hooks")
		delete(req, key)
	}
	services.From(ctx).Remote = revisionFixture
	c.PostJSON("/projects/1/deployment-previews", req).AssertOK()
	c.PostJSON("/projects/1/deployments", req).AssertRedirect("/operations/1")
}

func TestBackupHistoryIsScopedToServer(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	for _, name := range []string{"alpha", "beta"} {
		s := models.Server{Name: name, Host: name, CheckedAt: date.Now(ctx)}
		if err := model.Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
		row := models.Observation{ServerID: s.ID, Kind: "backups", Items: db.NewJSON([]models.Resource{{"name": name + "-snapshot"}})}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	c.Get("/servers/1/backups").AssertInertia("Backups").AssertProp("inventory.0.items.0.name", "alpha-snapshot")
	c.Get("/servers/2/backups").AssertOK().AssertSee("beta-snapshot").AssertDontSee("alpha-snapshot")
}

func TestProjectDirectoryScopesServer(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := date.Now(ctx)
	for _, name := range []string{"east", "west"} {
		s := models.Server{Name: name, Host: name, CheckedAt: now}
		if err := model.Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
		p := models.Project{ServerID: s.ID, Name: name + "-app", Root: "/srv/" + name, Links: db.NewJSON(map[string]string{}), Settings: db.NewJSON(models.Resource{})}
		if err := model.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
		obs := models.Observation{ServerID: s.ID, Kind: "projects", CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"name": name + "-detected"}})}
		if err := model.Create(ctx, &obs); err != nil {
			t.Fatal(err)
		}
	}
	c.Get("/projects").AssertRedirect("/servers")
	c.Get("/servers/1/projects").AssertInertia("Projects").AssertProp("server.name", "east").AssertProp("projects.0.name", "east-app").AssertProp("inventory.0.items.0.name", "east-detected")
	c.Get("/servers/1/projects").AssertDontSee("west-app").AssertDontSee("west-detected")
	c.Get("/servers/2/projects").AssertSee("west-app").AssertDontSee("east-app")
	c.Get("/servers/999/projects").AssertStatus(404)
}

func TestServerContinuityEvidenceIsScoped(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	for _, name := range []string{"east", "west"} {
		s := models.Server{Name: name, Host: name, CheckedAt: date.Now(ctx)}
		if err := model.Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
		o := models.Observation{ServerID: s.ID, Kind: "monitoring", Items: db.NewJSON([]models.Resource{{"name": "Monitor", "healthyHours": "5", "heartbeat": "Configured"}, {"name": "Incident", "detail": name + "-worker"}})}
		if err := model.Create(ctx, &o); err != nil {
			t.Fatal(err)
		}
	}
	c.Get("/servers/1?tab=monitoring").AssertInertia("Server").AssertProp("inventory.0.kind", "monitoring").AssertProp("inventory.0.items.1.detail", "east-worker")
	c.Get("/servers/1/handover").AssertSee("5 healthy hours").AssertSee("east-worker").AssertDontSee("west-worker")
}

func TestMonitorVersionsStayOnSelectedServer(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	for _, name := range []string{"east", "west"} {
		s := models.Server{Name: name, Host: name, CheckedAt: date.Now(ctx)}
		if err := model.Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
	}
	config := `{"mode":"local","routes":{"https://demo.test/":200},"services":["nginx.service"],"memoryWarning":90,"diskWarning":80,"diskCritical":95}`
	c.PostJSON("/servers/1/monitoring", map[string]string{"configuration": config}).AssertOK()
	c.PostJSON("/servers/1/monitoring", map[string]string{"configuration": strings.Replace(config, "https://", "http://", 1)}).AssertStatus(422)
	c.Get("/servers/1/monitoring").AssertOK().AssertSee("demo.test")
	c.Get("/servers/2/monitoring").AssertOK().AssertDontSee("demo.test")
	c.Get("/servers/999/monitoring").AssertStatus(404)
}

func TestParallelReleaseRebindsOriginalProjectOnlyAfterVerifiedSwitch(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := date.Now(ctx)
	server := models.Server{Name: "server", Host: "alias", CheckedAt: now}
	if err := model.Create(ctx, &server); err != nil {
		t.Fatal(err)
	}
	rev := strings.Repeat("a", 40)
	links := map[string]string{"nginx:shop.test": "exclusive"}
	p := models.Project{ServerID: server.ID, Name: "Shop", Domain: "shop.test", Root: "/srv/old", Owner: "site", Kind: "Laravel PHP", Branch: "main", Repo: "git@github.com:org/shop", Links: db.NewJSON(links), Settings: db.NewJSON(models.Resource{"workflow": "blocked-layout", "trigger": "paused", "current": "/srv/old", "php": "8.4", "adoptedRevision": rev})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	for k, items := range map[string][]models.Resource{
		"projects": {{"root": p.Root, "name": p.Domain, "owner": p.Owner, "current": p.Root, "revision": rev}, {"root": "/srv/new", "current": "/srv/new/releases/a", "sites": p.Domain, "owner": p.Owner, "type": p.Kind, "revision": rev, "branch": p.Branch, "repo": p.Repo + ".git", "releases": "Yes", "environment": p.Root + "/.env", "storage": p.Root + "/storage"}},
		"nginx":    {{"name": p.Domain, "root": "/srv/new/current/public", "state": "Enabled", "php": "8.4"}},
	} {
		row := models.Observation{ServerID: server.ID, Kind: k, CheckedAt: &now, Items: db.NewJSON(items)}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	f := map[string]any{"serverId": server.ID, "name": p.Name, "domain": p.Domain, "kind": p.Kind, "root": "/srv/new", "current": "/srv/new/releases/a", "updatedAt": p.UpdatedAt.Format(time.RFC3339Nano), "checkedAt": now.Format(time.RFC3339Nano), "php": "8.4", "trigger": "paused", "workflow": "php-assets-first", "branch": p.Branch, "repo": p.Repo, "links": links}
	c.PutJSON("/project-adoptions/1", f).AssertStatus(422)
	f["previousRoot"] = p.Root
	f["trigger"] = "active"
	c.PutJSON("/project-adoptions/1", f).AssertStatus(422)
	f["trigger"] = "paused"
	c.PutJSON("/project-adoptions/1", f).AssertRedirect("/projects/1")
	c.Get("/projects/1").AssertInertia("Project").AssertProp("project.root", "/srv/new").AssertProp("project.settings.legacyRoot", p.Root)
}
