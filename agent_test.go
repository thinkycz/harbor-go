package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"os"
	"path/filepath"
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

func TestDeploymentBlockersAndResume(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "owner", CheckedAt: date.Now(ctx)}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(model.Create(ctx, &s))
	cfg := models.Resource{"current": "/srv/web/releases/1", "workflow": "php-assets-first", "trigger": "paused", "php": "8.4", "scheme": "https"}
	p := models.Project{Name: "fixture", Kind: "Laravel PHP", Domain: "fixture.test", Owner: s.RemoteUser, Root: "/srv/web", Repo: "git@repo.test:fixture/app", Branch: "main", ServerID: s.ID, Settings: db.NewJSON(cfg)}
	must(model.Create(ctx, &p))
	old, newRev := strings.Repeat("a", 40), strings.Repeat("b", 40)
	op := models.Operation{ServerID: s.ID, Kind: "Deploy", Status: "success", Target: p.Name}
	must(model.Create(ctx, &op))
	must(model.Create(ctx, &models.Deployment{ProjectID: p.ID, OperationID: op.ID, RequestID: "first", Revision: old, Candidate: cfg["current"], Status: "success", Settings: db.NewJSON(cfg)}))
	must(model.Create(ctx, &models.ProjectReview{ProjectID: p.ID, ServerID: s.ID, Area: "database", State: "verified", DatabaseName: "fixture", Runtime: fmt.Sprintf("hb_%x", sha256.Sum256([]byte(p.Root+"\nfixture")))[:19], Scope: models.ReviewScope(s, p)}))
	response := `{"blockers":[{"code":"history_changed","path":"database/migrations/2025_01_01_000000_start.php"},{"code":"foreign_key_action","path":"database/migrations/2026_01_01_000000_tokens.php"}]}`
	services.From(ctx).Remote = func(_ context.Context, _ models.Server, _ string, input any) ([]byte, error) {
		if in, ok := input.(map[string]any); ok && in["old"] == old {
			return []byte(response), nil
		}
		return []byte(`{"text":"` + newRev + `"}`), nil
	}
	request := toolArgs{Project: p.ID}
	result, e := callAgent(ctx, "plan_deployment", request)
	must(e)
	if result["status"] != "blocked" || result["ticket"] != nil || result["candidateRevision"] != newRev || result["liveRevision"] != old || len(result["blockers"].([]actions.Blocker)) != 2 {
		t.Fatal(result)
	}
	task := services.Tasks(s.ID, 0, false)[0]
	if task.State() != "blocked" || !strings.Contains(task.Next, result["blockers"].([]actions.Blocker)[0].Next) || task.ID != result["task"] || !strings.Contains(task.Title, p.Domain) {
		t.Fatal(task)
	}
	alternatives := result["alternatives"].([]object)
	if len(alternatives) != 2 || alternatives[0]["strategy"] != "preserve_data" || alternatives[1]["tool"] != "plan_rebuild" || alternatives[1]["requiresOwnerApproval"] != true {
		t.Fatal(alternatives)
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, e := os.UserConfigDir()
	must(e)
	dir = filepath.Join(dir, "Harbor Rehearsals")
	must(os.MkdirAll(dir, 0700))
	args := toolArgs{Project: p.ID, Live: old, Candidate: newRev}
	blocked, e := callAgent(ctx, "plan_rebuild", args)
	must(e)
	if blocked["ticket"] != nil || blocked["blockers"].([]actions.Blocker)[0].Code != "rehearsal" {
		t.Fatal(blocked)
	}
	recipe := map[string]any{"live": old, "candidate": newRev, "tables": map[string]string{"migrations": "CREATE TABLE `migrations` (\n  `id` int NOT NULL\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci", "users": "CREATE TABLE `users` (\n  `id` int NOT NULL\n) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci"}, "files": map[string]string{"2025_01_01_000000_start": strings.Repeat("a", 64)}}
	data, e := json.Marshal(recipe)
	must(e)
	file := filepath.Join(dir, old+"-"+newRev+".json")
	must(os.WriteFile(file, data, 0600))
	rebuild, e := callAgent(ctx, "plan_rebuild", args)
	must(e)
	if rebuild["status"] != "requires_approval" || !strings.Contains(rebuild["summary"].(string), "No data will be imported") {
		t.Fatal(rebuild)
	}
	proposalValue, _ := proposals.LoadAndDelete(rebuild["ticket"])
	reviewed := proposalValue.(proposal).Release
	must(os.WriteFile(file, append(data, ' '), 0600))
	if _, e := actions.RunRelease(ctx, reviewed, true); e == nil || actions.ReleaseProblem(e).Blockers[0].Code != "changed" {
		t.Fatal(e)
	}
	args.Live = newRev
	stale, e := callAgent(ctx, "plan_rebuild", args)
	must(e)
	if stale["ticket"] != nil || stale["status"] != "blocked" {
		t.Fatal(stale)
	}
	response = `{"blockers":[{"code":"history_changed","path":"../private-secret"}]}`
	result, e = callAgent(ctx, "plan_deployment", request)
	must(e)
	if result["status"] != "blocked" || strings.Contains(result["nextAction"].(string), "private-secret") {
		t.Fatal(result)
	}
	response = `{"blockers":[{"code":"legacy_history"}]}`
	result, e = callAgent(ctx, "plan_deployment", request)
	must(e)
	if result["ticket"] != nil || result["alternatives"] != nil || result["nextAction"] != result["blockers"].([]actions.Blocker)[0].Next || !strings.Contains(result["blockers"].([]actions.Blocker)[0].Next, "harbor-legacy-migrations.json") {
		t.Fatal(result)
	}
	approval := `{"legacy":{"changed":true,"names":["2020_01_01_000000_archived"],"expectedBefore":49,"expectedAfter":50},"review":["Approve legacy migration history · 2020_01_01_000000_archived"]}`
	raw, e := json.Marshal(map[string]string{"manifest": approval})
	must(e)
	response = string(raw)
	result, e = callAgent(ctx, "plan_deployment", request)
	must(e)
	if result["status"] != "requires_approval" || !strings.Contains(result["summary"].(string), "2020_01_01_000000_archived") {
		t.Fatal(result)
	}
	recorded, _ := proposals.LoadAndDelete(result["ticket"])
	response = `{"manifest":""}`
	if _, e := actions.RunRelease(ctx, recorded.(proposal).Release, true); e == nil || actions.ReleaseProblem(e).Blockers[0].Code != "changed" {
		t.Fatal("stale manifest accepted")
	}

	result, e = callAgent(ctx, "plan_deployment", request)
	must(e)
	if result["status"] != "requires_approval" || result["ticket"] == nil {
		t.Fatal(result)
	}
	proposals.Delete(result["ticket"])
	if busy, e := actions.Busy(ctx, p.ID); e != nil || busy {
		t.Fatal("plan queued without approval")
	}
}

func TestProvisionStatusDuringResume(t *testing.T) {
	ctx := tests.New(t).Context()
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "owner", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	op := models.Operation{ServerID: s.ID, Kind: "Provision", Status: "waiting"}
	if err := model.Create(ctx, &op); err != nil {
		t.Fatal(err)
	}
	draft := models.Provision{ServerID: s.ID, OperationID: op.ID, Status: "finish", Token: "testing", Root: "/var/www/fixture"}
	if err := model.Create(ctx, &draft); err != nil {
		t.Fatal(err)
	}
	b := newFixtureBridge(t, ctx)
	args := object{"serverId": s.ID, "provisionId": draft.ID}
	if result := b.call("get_provision_status", args); result["operationStatus"] != "waiting" {
		t.Fatal(result)
	}
	task := services.Begin(ctx, s.ID, op.ID, "Codex", "Finish provisioning")
	defer services.Finish(task, nil)
	if result := b.call("get_provision_status", args); result["operationStatus"] != "running" || strings.Contains(result["nextAction"].(string), "Register") {
		t.Fatal(result)
	}
}

func TestVerificationDuringInventoryRefresh(t *testing.T) {
	ctx := tests.New(t).Context()
	s := models.Server{ID: 9811}
	task := services.BeginScan(ctx, s.ID, 9812, "Refresh")
	defer services.Finish(task, nil)
	result, err := agentStatus(ctx, s, models.Project{ID: 9813}, true)
	if err != nil || result["latestReleaseVerified"] != false || result["resume"].(object)["tool"] != "verify_project" || result["revision"] != nil {
		t.Fatal(result, err)
	}
}
