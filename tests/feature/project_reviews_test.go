package feature_test

import (
	"app/handlers/readiness"
	"app/models"
	"app/tests"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"testing"
)

func TestProjectReviewTracksDriftAndScheduleIntent(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	now := date.Now(ctx)
	s := models.Server{Name: "fixture", Host: "alias", CheckedAt: now}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{ServerID: s.ID, Root: "/srv/sample", Name: "example", Owner: "site", Kind: "Laravel PHP", Domain: "example.test", Repo: "https://example.test/owner/project.git", Branch: "main", Settings: db.NewJSON(models.Resource{"current": "/srv/sample/releases/1"})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	scope := models.ReviewScope(s, p)
	c.Get("/projects/1").AssertInertia("Project").AssertProp("reviewScope", scope)
	url := "/projects/1/schedule-policy"
	c.PostJSON(url, map[string]string{"state": "inactive", "scope": "stale"}).AssertStatus(422)
	c.PostJSON(url, map[string]string{"state": "anything", "scope": scope}).AssertStatus(422)
	c.PostJSON(url, map[string]string{"state": "inactive", "scope": scope}).AssertOK()
	c.Get("/projects/1").AssertInertia("Project").AssertProp("schedulePolicy.state", "inactive")
	ob := models.Observation{ServerID: s.ID, Kind: "projects", CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"root": p.Root, "current": p.Settings.V["current"], "databaseGeneration": "sample"}})}
	cron := models.Observation{ServerID: s.ID, Kind: "systemCron", CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"task": "Other"}})}
	if err := model.Create(ctx, &ob); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &cron); err != nil {
		t.Fatal(err)
	}
	check := func(key string, want bool) {
		t.Helper()
		report, err := readiness.Build(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range report.Groups[1].Checks {
			if item.Key == key {
				if item.Passed != want || item.Manual {
					t.Fatal(item)
				}
				return
			}
		}
		t.Fatal("missing", key)
	}
	check("schedulePolicy", true)
	check("database", false)
	v := models.ProjectReview{ProjectID: p.ID, ServerID: s.ID, Area: "database", State: "verified", Scope: scope, DatabaseName: "fixture", Runtime: "runtime", Migration: "migration", Generation: "sample"}
	if err := model.Create(ctx, &v); err != nil {
		t.Fatal(err)
	}
	check("database", true)
	p.Settings.V["current"] = "/srv/sample/releases/2"
	if err := model.Save(ctx, &p); err != nil {
		t.Fatal(err)
	}
	check("database", false)
	check("schedulePolicy", true)
	p.Settings.V["current"] = "/srv/sample/releases/1"
	if err := model.Save(ctx, &p); err != nil {
		t.Fatal(err)
	}
	check("database", true)
	cron.Items.V[0] = models.Resource{"task": "Laravel scheduler", "directory": p.Root + "/current/"}
	if err := model.Save(ctx, &cron); err != nil {
		t.Fatal(err)
	}
	check("schedulePolicy", false)
	ob.Items.V[0]["databaseGeneration"] = "changed"
	if err := model.Save(ctx, &ob); err != nil {
		t.Fatal(err)
	}
	check("database", false)
	c.PostJSON("/projects/1/deployments", map[string]any{"confirm": true, "token": "0123456789abcdef0123456789abcdef", "instances": 1, "scheme": "https", "health": "/", "migrationReviewed": true, "migrate": "php artisan migrate --force"}).AssertStatus(422)
}
