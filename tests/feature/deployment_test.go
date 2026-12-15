package feature_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
)

func revisionFixture(context.Context, models.Server, string, any) ([]byte, error) {
	return []byte(`{"text":"` + strings.Repeat("a", 40) + `"}`), nil
}

func TestDetachedDeployment(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "demo", ServerID: s.ID, Kind: "Static site", Domain: "demo.test", Owner: "forge", Root: "/srv/demo", Repo: "git@example.test:demo/site.git", Branch: "main", Settings: db.NewJSON(models.Resource{"current": "/srv/demo/releases/1"})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"token": "0123456789abcdef0123456789abcdef", "health": "/", "scheme": "https", "instances": 1, "confirm": true}
	services.From(ctx).Remote = revisionFixture
	request["expectedRevision"] = strings.Repeat("a", 40)
	request["reviewedAt"] = p.UpdatedAt.Format(time.RFC3339Nano)
	c.PostJSON("/projects/1/deployment-previews", request).AssertOK()
	request["build"] = "echo altered"
	c.PostJSON("/projects/1/deployments", request).AssertStatus(422)
	delete(request, "build")
	c.PostJSON("/projects/1/deployments", request).AssertRedirect("/operations/1")
	c.PostJSON("/projects/1/deployments", request).AssertRedirect("/operations/1")
	request["token"] = "11111111111111111111111111111111"
	c.PostJSON("/projects/1/deployments", request).AssertStatus(422)
	sent := 0
	backups := 0
	services.From(ctx).BeforeDeployment = func(context.Context, models.Server, models.Project) error { backups++; return nil }
	services.From(ctx).Remote = func(ctx context.Context, s models.Server, script string, input any) ([]byte, error) {
		args := input.(map[string]any)["payload"].(map[string]any)
		if args["runner"] != nil {
			sent++
			return nil, errors.New("lost acknowledgement")
		}
		return []byte(`{"status":"success","summary":"Verified","candidate":"/srv/demo/releases/2","previous":"/srv/demo/releases/1","revision":"1234","steps":[]}`), nil
	}
	if err := actions.Deployments(ctx); err != nil {
		t.Fatal(err)
	}
	c.Get("/operations/1").AssertInertia("Operation").AssertProp("operation.status", "unknown")
	c.Travel(time.Minute)
	c.Tick("deployments")
	c.Get("/operations/1").AssertInertia("Operation").AssertProp("operation.status", "success")
	if sent != 1 || backups != 1 {
		t.Fatal("deployment replayed")
	}
	c.PostJSON("/projects/1/rollbacks", request).AssertStatus(422)
	active, err := model.Find[models.Project](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	request["reviewedAt"] = active.UpdatedAt.Format(time.RFC3339Nano)
	request["rollbackTarget"] = "/srv/demo/releases/1"
	c.PostJSON("/projects/1/rollbacks", request).AssertRedirect("/operations/3")
}

func TestScriptHistoryScopedAndMigrationReview(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"demo", "other"} {
		p := models.Project{Name: name, ServerID: s.ID, Kind: "Laravel PHP", Domain: name + ".test", Owner: "app", Root: "/srv/" + name, Repo: "git@example.test:demo/site.git", Branch: "main"}
		if err := model.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	op := models.Operation{ServerID: s.ID, Kind: "Deploy", Status: "success"}
	if err := model.Create(ctx, &op); err != nil {
		t.Fatal(err)
	}
	d := models.Deployment{ProjectID: 1, OperationID: op.ID, RequestID: "fixture", Status: "success", Settings: db.NewJSON(models.Resource{"build": "echo reviewed", "current": "private-path"})}
	if err := model.Create(ctx, &d); err != nil {
		t.Fatal(err)
	}
	c.Get("/projects/1/deployments/1/script").AssertOK().AssertSee("echo reviewed").AssertDontSee("private-path").AssertHeaderContains("Cache-Control", "no-store")
	c.Get("/projects/2/deployments/1/script").AssertStatus(404)
	request := map[string]any{"token": "0123456789abcdef0123456789abcdef", "health": "/", "scheme": "https", "instances": 1, "confirm": true, "migrate": "php artisan migrate --force"}
	c.PostJSON("/projects/1/deployments", request).AssertStatus(422).AssertSee("compatibility")
	request["migrationReviewed"] = true
	services.From(ctx).Remote = revisionFixture
	p, err := model.Find[models.Project](ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	request["expectedRevision"] = strings.Repeat("a", 40)
	request["reviewedAt"] = p.UpdatedAt.Format(time.RFC3339Nano)
	c.PostJSON("/projects/1/deployment-previews", request).AssertOK()
	c.Travel(11 * time.Minute)
	c.PostJSON("/projects/1/deployments", request).AssertStatus(422)
	c.PostJSON("/projects/1/deployment-previews", request).AssertOK()
	c.PostJSON("/projects/1/deployments", request).AssertRedirect("/operations/2")
}

func TestScopedAdminPlan(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	for _, name := range []string{"east", "west"} {
		s := models.Server{Name: name, Host: name, CheckedAt: date.Now(ctx)}
		if err := model.Create(ctx, &s); err != nil {
			t.Fatal(err)
		}
		p := models.Project{Name: name + " app", ServerID: s.ID, Root: "/srv/" + name}
		if err := model.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	c.Get("/navigation?server=1").AssertOK().AssertSee("east app").AssertDontSee("west app")
	url := "/servers/1/admin-plans"
	c.PostJSON(url, map[string]any{"task": "ubuntu-security", "projectId": 1}).AssertStatus(422)
	c.PostJSON(url, map[string]any{"task": "ubuntu-security"}).AssertOK()
	c.PostJSON(url, map[string]any{"task": "ubuntu-patches", "projectId": 1}).AssertStatus(422)
	c.PostJSON(url, map[string]any{"task": "ubuntu-patches"}).AssertOK()
	c.PostJSON(url, map[string]any{"task": "shell"}).AssertStatus(422)
	for _, action := range []string{"forge-review", "forge-retire"} {
		c.PostJSON(url, map[string]any{"task": action, "projectId": 1}).AssertStatus(422)
		c.PostJSON(url, map[string]any{"task": action}).AssertStatus(422)
	}
	c.PostJSON(url, map[string]any{"task": "worker", "projectId": 2}).AssertStatus(404)
	for i := range 2 {
		c.PostJSON(url, map[string]any{"task": "worker", "projectId": 1}).AssertOK()
		plan, err := model.Query[models.OperationPlan]().OrderByDesc("id").First(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if _, err := models.ConsumeAdminPlan(ctx, plan.Ticket); err != nil {
				t.Fatal(err)
			}
		} else {
			c.Travel(11 * time.Minute)
		}
		if _, err := models.ConsumeAdminPlan(ctx, plan.Ticket); err == nil {
			t.Fatal("replayed or stale plan")
		}
	}
}

func TestScriptVersionsArePrivateAndScoped(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"east", "west"} {
		p := models.Project{Name: name, ServerID: s.ID, Root: "/srv/" + name}
		if err := model.Create(ctx, &p); err != nil {
			t.Fatal(err)
		}
	}
	url := "/projects/1/script-versions"
	for _, bad := range []string{"php artisan migrate:fresh", "export DB_PASSWORD=fixture", strings.Repeat("x", 16385)} {
		c.PostJSON(url, map[string]string{"build": bad}).AssertStatus(422)
	}
	c.PostJSON(url, map[string]string{"build": "npm ci"}).AssertOK()
	c.GetJSON(url).AssertHeaderContains("Cache-Control", "no-store").AssertSee("npm ci")
	c.GetJSON("/projects/2/script-versions").AssertDontSee("npm ci")
}

func TestBackupFailureStopsRelease(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "demo", ServerID: s.ID, Kind: "Static site", Domain: "demo.test", Owner: "forge", Root: "/srv/demo", Settings: db.NewJSON(models.Resource{"current": "/srv/demo/releases/1"})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	services.From(ctx).BeforeDeployment = func(context.Context, models.Server, models.Project) error { return errors.New("disk full") }
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		t.Fatal("remote deployment started")
		return nil, nil
	}
	if _, err := actions.QueueDeployment(ctx, p, "backup-test", models.Resource{}, ""); err != nil {
		t.Fatal(err)
	}
	if err := actions.Deployments(ctx); err != nil {
		t.Fatal(err)
	}
	c.Get("/operations/1").AssertInertia("Operation").AssertProp("operation.status", "failed").AssertSee("disk full")
}

func TestRebuildPairsDatabaseWithActiveRelease(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s := models.Server{Name: "fixture", RemoteUser: "owner", CheckedAt: date.Now(ctx)}
	must(model.Create(ctx, &s))
	old, newPath := "/srv/demo/releases/1", "/srv/demo/releases/2"
	oldRev, newRev := strings.Repeat("a", 40), strings.Repeat("b", 40)
	schema := "hbnew0123456789abcdef"
	cfg := models.Resource{"current": old, "scheme": "https", "php": "8.4", "workflow": "php-assets-first", "trigger": "none"}
	p := models.Project{Name: "site", Kind: "Laravel PHP", Domain: "site.test", Owner: "owner", ServerID: s.ID, Root: "/srv/demo", Repo: "git@repo.test:site.git", Branch: "main", Settings: db.NewJSON(cfg)}
	must(model.Create(ctx, &p))
	backups := 0
	services.From(ctx).BeforeDeployment = func(_ context.Context, _ models.Server, site models.Project) error {
		if site.Settings.V["current"] != []string{old, newPath}[backups] {
			t.Fatal("wrong backup source")
		}
		backups++
		return nil
	}
	for i := range 2 {
		settings := models.Resource{"scheme": "https", "initiator": "Codex", "sourceSchema": "legacy", "sourceRevision": oldRev, "legacyAnchor": old, "switchSchema": schema, "rebuildSchema": schema, "blueprint": "fixture"}
		target, previous, active, rev := "", old, newPath, newRev
		if i == 1 {
			plan, e := actions.PrepareRelease(ctx, p, true)
			if !errors.Is(e, services.ErrLocked) || plan.StoragePin != "" || plan.Scope != "" {
				t.Fatal("cannot approve a database switch without inspecting storage", e)
			}
			if plan.Target != old || plan.SwitchSchema != "legacy" || plan.SwitchRevision != oldRev || plan.Live != newRev {
				t.Fatal("lost rollback pairing")
			}
			target, previous, active, rev = old, newPath, old, oldRev
			delete(settings, "blueprint")
			settings["sourceSchema"], settings["switchSchema"], settings["sourceRevision"] = schema, "legacy", newRev
		}
		services.From(ctx).Remote = func(_ context.Context, _ models.Server, _ string, input any) ([]byte, error) {
			args := input.(map[string]any)["payload"].(map[string]any)
			if args["ownerMode"] == true || !strings.Contains(args["runner"].(string), "def rebuild_database") {
				t.Fatal("wrong runner")
			}
			return []byte(`{"status":"success","candidate":"` + active + `","previous":"` + previous + `","revision":"` + rev + `","steps":[]}`), nil
		}
		_, e := actions.QueueDeployment(ctx, p, rev[:32], settings, target)
		must(e)
		must(actions.Deployments(ctx))
		p, e = model.Find[models.Project](ctx, p.ID)
		must(e)
		review, e := services.BackupReview(ctx, s, p)
		must(e)
		if review.DatabaseName != settings["switchSchema"] || p.Settings.V["current"] != active || p.Settings.V["legacyAnchor"] != old || p.Settings.V["blueprint"] != "" || p.Settings.V["switchSchema"] != "" {
			t.Fatal("database and release out of sync")
		}
	}
	if backups != 2 {
		t.Fatal("expected backup on both switches")
	}
}

func TestFirstPostgresBackup(t *testing.T) {
	for _, tc := range []struct {
		name, current, initial string
		backups                int
	}{
		{"first", "", "yes", 0}, {"untracked", "", "", 1}, {"existing", "/srv/demo/releases/1", "yes", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tests.New(t)
			ctx := c.Context()
			s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
			if err := model.Create(ctx, &s); err != nil {
				t.Fatal(err)
			}
			p := models.Project{Name: "demo", ServerID: s.ID, Kind: "Laravel Go", Domain: "demo.test", Owner: "demo", Root: "/srv/demo", Settings: db.NewJSON(models.Resource{"interactive": "postgres", "current": tc.current})}
			if err := model.Create(ctx, &p); err != nil {
				t.Fatal(err)
			}
			calls := 0
			services.From(ctx).BeforeDeployment = func(context.Context, models.Server, models.Project) error {
				calls++
				return errors.New("stop before release")
			}
			if _, err := actions.QueueDeployment(ctx, p, "first-test", models.Resource{"initiator": "Codex", "initial": tc.initial}, ""); err != nil {
				t.Fatal(err)
			}
			if err := actions.Deployments(ctx); err != nil {
				t.Fatal(err)
			}
			if calls != tc.backups {
				t.Fatalf("got %d backups, want %d", calls, tc.backups)
			}
		})
	}
}

func TestRetryFailedPostgresProvision(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-b", "main"}, {"-c", "user.name=Test", "-c", "user.email=test@example.org", "-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "fixture"}, {"remote", "add", "origin", dir}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	s := models.Server{Name: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "demo", ServerID: s.ID, Kind: "Laravel Go", Domain: "demo.test", Owner: "demo", Root: "/srv/demo", Repo: dir, Branch: "main", Settings: db.NewJSON(models.Resource{"interactive": "postgres", "checkout": dir})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	for _, initial := range []string{"yes", ""} {
		if _, err := actions.QueueDeployment(ctx, p, "retry-test-"+initial, models.Resource{"initiator": "Codex", "initial": initial}, ""); err != nil {
			t.Fatal(err)
		}
		services.From(ctx).BeforeDeployment = func(context.Context, models.Server, models.Project) error { return errors.New("stop before release") }
		if err := actions.Deployments(ctx); err != nil {
			t.Fatal(err)
		}
		plan, err := actions.PrepareRelease(ctx, p, false)
		if err != nil {
			t.Fatal(err)
		}
		if plan.Initial != (initial == "yes") {
			t.Fatalf("retry with prior initial=%q produced initial=%t", initial, plan.Initial)
		}
	}
}
