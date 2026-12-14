package feature_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
)

func TestScanRecoveryAndAdoption(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "alias", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	calls := 0
	services.From(ctx).Remote = func(ctx context.Context, s models.Server, script string, input any) ([]byte, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("Connection timed out")
		}
		return []byte(`{"health":{"items":[{"cpu":"22"}]},"projects":{"items":[{"name":"demo","root":"/srv/demo","current":"/srv/demo/releases/1","owner":"forge"}]},"nginx":{"items":[{"name":"demo.test"}]},"systemd":{"issue":"Access denied"}}`), nil
	}
	if err := actions.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	first, err := actions.QueueScan(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := actions.QueueScan(ctx, s)
	if err != nil || first.ID != duplicate.ID {
		t.Fatal("expected one scan")
	}
	c.Get("/servers/1").AssertInertia("Server").AssertProp("operations.0.status", "queued")
	c.Tick("scans")
	c.Get("/operations/1").AssertInertia("Operation").AssertProp("operation.status", "warning")
	c.Get("/operations").AssertInertia("Operations")
	c.Get("/servers/999").AssertStatus(404)
	c.Get("/servers/1/projects").AssertInertia("Projects")
	obs, err := model.Query[models.Observation]().WhereEq("kind", "projects").First(ctx)
	if err != nil || obs.CheckedAt == nil {
		t.Fatal(err)
	}
	input := map[string]any{"serverId": s.ID, "name": "demo", "kind": "Static site", "root": "/srv/demo", "current": "/srv/demo/releases/1", "checkedAt": obs.CheckedAt.Format(time.RFC3339Nano), "links": map[string]string{"nginx:demo.test": "exclusive"}}
	c.PostJSON("/project-adoptions", input).AssertRedirect("/projects/1")
	c.PostJSON("/project-adoptions", input).AssertStatus(422)
	c.Get("/projects/1").AssertInertia("Project").AssertProp("project.owner", "forge")
	request := map[string]any{"token": "0123456789abcdef0123456789abcdef", "health": "/", "scheme": "https", "instances": 1, "confirm": true}
	c.PostJSON("/projects/1/deployments", request).AssertStatus(422).AssertSee("Review external deployments")
	c.PostJSON("/projects/1/rollbacks", request).AssertStatus(422).AssertSee("Review external deployments")
	saved, err := model.Find[models.Project](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	input["updatedAt"] = saved.UpdatedAt.Format(time.RFC3339Nano)
	input["branch"] = "release"
	input["trigger"] = "active"
	input["kind"] = "Laravel PHP"
	input["php"] = "8.4"
	c.Travel(time.Second)
	c.PutJSON("/project-adoptions/1", input).AssertRedirect("/projects/1")
	c.Get("/projects/1").AssertInertia("Project").AssertProp("project.branch", "release").AssertProp("project.settings.trigger", "active").AssertProp("project.settings.php", "8.4")
	c.PostJSON("/projects/1/deployments", request).AssertStatus(422).AssertSee("Pause the external deploy trigger")
	c.PostJSON("/projects/1/rollbacks", request).AssertStatus(422).AssertSee("Pause the external deploy trigger")
	c.PutJSON("/project-adoptions/1", input).AssertStatus(422)
	c.Delete("/projects/1").AssertRedirect("/servers/1/projects")
	input["current"] = "/srv/demo/releases/2"
	c.PostJSON("/project-adoptions", input).AssertStatus(422)
	input["current"] = "/srv/demo/releases/1"
	c.PostJSON("/project-adoptions", input).AssertRedirect("/projects/2")
	if calls != 1 {
		t.Fatal("adoption issued a remote command")
	}
	c.Post("/servers/1/scans", nil).AssertRedirect("/operations/2")
	c.Tick("scans")
	c.Get("/operations/2").AssertInertia("Operation").AssertProp("operation.status", "failed")
	old, err := model.Find[models.Observation](ctx, obs.ID)
	if err != nil || old.Issue == "" || !old.CheckedAt.Equal(*obs.CheckedAt) || len(old.Items.V) != 1 {
		t.Fatalf("lost previous scan: %v", err)
	}
	c.Post("/servers/1/scans", nil).AssertRedirect("/operations/3")
	c.Tick("scans")
	fresh, err := model.Find[models.Observation](ctx, obs.ID)
	if err != nil || fresh.Issue != "" || len(fresh.Items.V) != 1 {
		t.Fatal("expected scan recovery")
	}
	c.Get("/projects/2").AssertInertia("Project").AssertProp("project.name", "demo")
}

func TestMissingResourcesRequireSuccessfulInventory(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	server := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &server); err != nil {
		t.Fatal(err)
	}
	var response string
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) { return []byte(response), nil }
	scan := func(payload string) models.Observation {
		t.Helper()
		response = `{"projects":` + payload + `}`
		c.Travel(time.Minute)
		if _, err := actions.QueueScan(ctx, server); err != nil {
			t.Fatal(err)
		}
		if err := actions.NextScan(ctx); err != nil {
			t.Fatal(err)
		}
		row, err := model.Query[models.Observation]().WhereEq("kind", "projects").First(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	initial := scan(`{"items":[{"name":"demo","root":"/srv/one"},{"name":"demo","root":"/srv/two"}]}`)
	if initial.Issue != "" || len(initial.Items.V) != 2 {
		t.Fatal("different roots were collapsed")
	}
	duplicate := scan(`{"items":[{"name":"first","root":"/srv/one"},{"name":"second","root":"/srv/one"}]}`)
	if duplicate.Issue == "" || len(duplicate.Missing.V) != 0 || len(duplicate.Items.V) != 2 {
		t.Fatal("ambiguous response replaced inventory")
	}
	for _, payload := range []string{`{"items":[{"name":"renamed","root":"/srv/two"}]}`, `{"issue":"Access denied"}`, `{"items":[{"name":"renamed","root":"/srv/two"}]}`} {
		row := scan(payload)
		if len(row.Missing.V) != 1 || row.Missing.V[0].NativeID != "/srv/one" || !row.Missing.V[0].LastSeen.Equal(*initial.CheckedAt) {
			t.Fatalf("missing evidence lost: %+v", row.Missing.V)
		}
	}
	c.Get("/servers/1/handover").AssertSee("MISSING · /srv/one")
	restored := scan(`{"items":[{"name":"demo","root":"/srv/one"},{"name":"renamed","root":"/srv/two"}]}`)
	if len(restored.Missing.V) != 0 {
		t.Fatal("recovered root still missing")
	}
	c.Get("/servers/1/handover").AssertDontSee("MISSING · /srv/one")
}
