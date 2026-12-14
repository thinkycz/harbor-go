package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"context"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"strings"
	"testing"
	"time"
)

func TestAgentOneUseAndBranchDrift(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	cfg := models.Resource{"current": "/srv/web/releases/1", "scheme": "https", "health": "/", "workflow": "static-release", "trigger": "none", "instances": "1"}
	p := models.Project{Name: "site", Kind: "Static site", Domain: "site.test", Owner: "forge", Root: "/srv/web", Repo: "git@demo.test:demo/site.git", Branch: "main", ServerID: s.ID, Settings: db.NewJSON(cfg)}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	op := models.Operation{ServerID: s.ID, Status: "success", Kind: "Deploy", Target: "fixture"}
	if e := model.Create(ctx, &op); e != nil {
		t.Fatal(e)
	}
	d := models.Deployment{ProjectID: p.ID, OperationID: op.ID, RequestID: "initial", Candidate: cfg["current"], Status: "success", Settings: db.NewJSON(cfg)}
	if e := model.Create(ctx, &d); e != nil {
		t.Fatal(e)
	}
	revision := strings.Repeat("a", 40)
	services.From(ctx).Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		return []byte(`{"text":"` + revision + `"}`), nil
	}
	res, e := callAgent(ctx, "plan_deployment", toolArgs{Project: p.ID})
	if e != nil {
		t.Fatal(e)
	}
	key := res["ticket"].(string)
	raw, _ := proposals.Load(key)
	q := raw.(proposal)
	revision = strings.Repeat("b", 40)
	if _, e = actions.RunRelease(ctx, q.Release, true); e == nil {
		t.Fatal("moved branch accepted")
	}
	q.Expires = time.Now().Add(-time.Minute)
	proposals.Store(key, q)
	if _, e = executeAgent(ctx, key); e == nil {
		t.Fatal("expired plan")
	}
	if _, found := proposals.Load(key); found {
		t.Fatal("replayable ticket")
	}
	if _, e = callAgent(ctx, "approve", toolArgs{}); e == nil {
		t.Fatal("agent can approve")
	}
	revision = strings.Repeat("a", 40)
	id, e := actions.RunRelease(ctx, q.Release, true)
	if e != nil || id == 0 {
		t.Fatal(e)
	}
	if _, e = actions.RunRelease(ctx, q.Release, true); e == nil {
		t.Fatal("concurrent release")
	}
}

func TestScopedInventoryTools(t *testing.T) {
	ctx := tests.New(t).Context()
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "owner", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	now := date.Now(ctx)
	row := models.Observation{ServerID: s.ID, Kind: "projects", CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"domains": "app.test", "type": "Static", "repo": "private-token", "environment": "private-location"}})}
	if err := model.Create(ctx, &row); err != nil {
		t.Fatal(err)
	}
	a := toolArgs{Server: s.ID, Domain: "app.test"}
	result, err := callAgent(ctx, "plan_adoption", a)
	if err != nil || result["status"] != "review_required" {
		t.Fatal(result, err)
	}
	for _, v := range result["projects"].([]object) {
		if v["repo"] != nil || v["environment"] != nil {
			t.Fatal("private metadata")
		}
	}
	a.Domain = "other.test"
	if _, err = callAgent(ctx, "plan_adoption", a); err == nil {
		t.Fatal("unobserved site")
	}
	row.Issue = "inaccessible"
	if err = model.Save(ctx, &row); err != nil {
		t.Fatal(err)
	}
	a.Domain = "app.test"
	if _, err = callAgent(ctx, "plan_adoption", a); err == nil {
		t.Fatal("stale site")
	}
}
