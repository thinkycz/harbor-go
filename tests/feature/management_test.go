package feature_test

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
)

func TestSettingsPersist(t *testing.T) {
	c := tests.New(t)
	c.Get("/settings").AssertInertia("Settings").AssertProp("defaults.php", "8.4").AssertPropMissing("defaults.incidentNotifications")
	c.PostJSON("/settings/codex", map[string]string{}).AssertStatus(404)
	c.PostJSON("/settings", map[string]string{"folder": "../", "php": "8.5"}).AssertStatus(422)
	c.PostJSON("/settings", map[string]string{"folder": "site", "php": "8.5", "port": "2200", "username": "fixture"}).AssertRedirect("/settings")
	c.Get("/servers").AssertInertia("Servers").AssertProp("defaults.folder", "site").AssertProp("defaults.port", "2200")
}

func TestPrivateProjectActions(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "site", Root: "/srv/site", ServerID: s.ID, Links: db.NewJSON(map[string]string{"systemd:shared.service": "shared"}), Settings: db.NewJSON(models.Resource{"build": "private script"})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	calls := 0
	services.From(ctx).Remote = func(ctx context.Context, s models.Server, script string, input any) ([]byte, error) {
		calls++
		return []byte(`{"ok":true,"message":"Completed","value":"synthetic-private-value","revision":"123"}`), nil
	}
	path := "/servers/1/resource-changes"
	c.PostJSON(path, actions.Change{ProjectID: p.ID, Kind: "systemd", Name: "shared.service", Action: "stop", Confirm: "shared.service"}).AssertJSON(map[string]bool{"ok": false})
	c.PostJSON(path, actions.Change{ProjectID: p.ID, Kind: "environment", Name: "site", Action: "save", Confirm: "wrong"}).AssertJSON(map[string]bool{"ok": false})
	c.Get("/projects/1/checks?source=systemd:shared.service").AssertStatus(404)
	c.Get("/projects/1/checks?source=systemd:unlinked.service").AssertStatus(404)
	c.PostJSON("/projects/1/deletions", actions.Deletion{Action: "preview"}).AssertJSON(map[string]bool{"ok": false})
	if calls != 0 {
		t.Fatal("unreviewed command dispatched")
	}
	c.PostJSON(path, actions.Change{ProjectID: p.ID, Kind: "environment", Name: "site", Action: "view"}).AssertJSON(map[string]bool{"ok": false}).AssertDontSee("synthetic-private-value")
	c.PostJSON(path, actions.Change{ProjectID: p.ID, Kind: "environment", Name: "site", Action: "save", Confirm: "site", Revision: "123", Value: "synthetic-private-value"}).AssertJSON(map[string]bool{"ok": false})

	c.Get("/servers/1/handover").AssertOK().AssertHeaderContains("Cache-Control", "no-store").AssertSee("Verify SSH").AssertDontSee("Forge").AssertSee("/srv/site").AssertDontSee("private script").AssertDontSee("synthetic-private-value")
	if calls != 0 {
		t.Fatal("unexpected remote access")
	}
}

func TestProvisionResume(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	spec := models.Plan{Name: "site", Kind: "Static site", Domain: "site.test", Owner: "site", Root: "/var/www/site/html", Repo: "git@example.test:demo/site.git", Branch: "main", Instances: 1, ServerID: s.ID}
	path := "/servers/1/provisions"
	calls := 0
	var token string
	services.From(ctx).Remote = func(ctx context.Context, s models.Server, script string, input any) ([]byte, error) {
		payload := input.(map[string]any)["payload"].(map[string]any)
		calls++
		if calls == 1 {
			token = payload["token"].(string)
		}
		if payload["token"] != token || payload["spec"] != spec {
			t.Fatal("resume changed the plan")
		}
		if calls == 2 {
			return []byte(`{"ok":false,"message":"Verify repository","completed":["Repository access tested"]}`), nil
		}
		return []byte(`{"ok":true,"publicKey":"public-fixture","message":"Verified"}`), nil
	}
	c.PostJSON(path, map[string]any{"phase": "prepare", "spec": spec}).AssertStatus(422)
	c.PostJSON(path, map[string]any{"phase": "prepare", "spec": spec, "confirm": true}).AssertJSON(map[string]any{"ok": true, "id": 1})
	finish := map[string]any{"phase": "finish", "id": 1, "confirm": true}
	c.PostJSON(path, finish).AssertJSON(map[string]bool{"ok": false})
	c.Get("/servers/1/projects").AssertInertia("Projects").AssertProp("plans.0.publicKey", "public-fixture").AssertProp("plans.0.operationId", 1)
	c.Get("/operations/1").AssertSee("Repository access tested")
	c.PostJSON(path, finish).AssertJSON(map[string]bool{"ok": true})
	c.PostJSON(path, finish).AssertJSON(map[string]bool{"ok": false})
	c.Get("/projects/1").AssertInertia("Project").AssertProp("deployments.0.status", "queued")
	c.PostJSON("/projects/1/deletions", actions.Deletion{Action: "delete", Confirm: "other", Revision: strings.Repeat("a", 64)}).AssertJSON(map[string]bool{"ok": false})
	c.PostJSON("/projects/1/deletions", actions.Deletion{Action: "preview"}).AssertJSON(map[string]bool{"ok": false})
	if calls != 3 {
		t.Fatal("operation replayed")
	}
}

func TestServerChangesRespectSiteAndRenewalOwnership(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := date.Now(ctx)
	server := models.Server{Name: "fixture", CheckedAt: now}
	if err := model.Create(ctx, &server); err != nil {
		t.Fatal(err)
	}
	project := models.Project{ServerID: server.ID, Name: "demo", Root: "/srv/demo", Links: db.NewJSON(map[string]string{"nginx:demo.test": "shared"})}
	if err := model.Create(ctx, &project); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"nginx", "certificates"} {
		row := models.Observation{ServerID: server.ID, Kind: kind, CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"name": "demo.test", "renewal": "Unknown"}})}
		if err := model.Create(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		calls++
		return []byte(`{"ok":true,"message":"Completed"}`), nil
	}
	path := "/servers/1/resource-changes"
	for _, change := range []actions.Change{
		{Kind: "nginx", Action: "disable"},
		{Kind: "nginx", Action: "reload", ProjectID: project.ID},
		{Kind: "certificates", Action: "renew"},
		{Kind: "certificates", Action: "delete"},
	} {
		change.Name, change.Confirm = "demo.test", "demo.test"
		c.PostJSON(path, change).AssertJSON(map[string]bool{"ok": false})
	}
	if calls != 0 {
		t.Fatal("unreviewed mutation reached the host")
	}
	c.PostJSON(path, actions.Change{Kind: "nginx", Action: "test", Name: "demo.test"}).AssertJSON(map[string]bool{"ok": true})
	if calls != 1 {
		t.Fatal("read-only validation blocked")
	}
}
