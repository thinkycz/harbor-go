package main

import (
	"app/actions"
	"app/models"
	"app/tests"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

func TestAutodeployDefaultsAndResume(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "Developer", "billing")
	for name, value := range map[string]string{
		".git/config": "[remote \"origin\"]\n url = https://github.com/example/billing.git\n", ".git/HEAD": "ref: refs/heads/main", ".git/refs/heads/main": strings.Repeat("a", 40),
		"artisan": "php", "composer.json": `{"require":{"laravel/framework":"*","php":"^8.5"}}`, "composer.lock": "{}", "package.json": "{}", "package-lock.json": "{}",
		"bootstrap/app.php": "health: '/up'", "config/filesystems.php": "INVOICE_BACKUP_PASSWORD", ".env.example": "APP_NAME=\"Billing Suite\"\nMAIL_PASSWORD=not-for-clients",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := date.Now(ctx)
	s := models.Server{Name: "fixture", Host: "127.0.0.1", CheckedAt: now, Environment: "production"}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	a := toolArgs{Server: s.ID, Path: root, Domain: "billing.test"}
	out, err := callAgent(ctx, "plan_autodeploy", a)
	if err != nil || out["status"] != "verification_required" || out["ticket"] != nil {
		t.Fatal(out, err)
	}
	spec := out["detection"].(actions.Detection).Spec
	if spec.Name != "Billing Suite" || !spec.PublicPreview || !spec.Mailpit || spec.Profile != actions.ProductionProfile || !spec.InvoiceBackup || spec.PHP != "8.5" || !spec.Scheduler || spec.Workers != 1 || !spec.TLS || spec.Health != "/up" {
		t.Fatal(spec)
	}
	c.PostJSON("/servers/1/detect", object{"path": root, "automatic": true}).AssertOK().AssertSee("laravel-production-v1").AssertSee("mailpit").AssertSee("publicPreview").AssertDontSee("not-for-clients")
	modules := "gd,dom,redis,zip,mbstring,pdo_mysql,pcntl"
	inventory := models.Observation{ServerID: s.ID, Kind: "runtimes", CheckedAt: &now, Items: db.NewJSON([]models.Resource{
		{"name": "php8.5", "state": "Installed", "version": "8.5.13", "service": "active", "fpm": "yes", "modulesChecked": "yes", "extensions": modules, "fpmExtensions": modules},
		{"name": "composer", "state": "Installed", "version": "2.8.0"}, {"name": "node", "state": "Installed", "version": "24.22.1"}, {"name": "npm", "state": "Installed", "version": "11.0.0"}, {"name": "mysql", "state": "Installed", "version": "8.4.11", "service": "active"},
		{"name": "redis-server", "state": "Installed"}, {"name": "nginx", "state": "Installed"}, {"name": "certbot", "state": "Installed"},
	})}
	if err := model.Create(ctx, &inventory); err != nil {
		t.Fatal(err)
	}
	out, err = callAgent(ctx, "plan_autodeploy", a)
	if err != nil || out["ticket"] == nil || !strings.Contains(out["summary"].(string), "Mailpit") {
		t.Fatal(out, err)
	}
	ticket, ok := proposals.LoadAndDelete(out["ticket"])
	if !ok || ticket.(proposal).Site.Spec != spec {
		t.Fatal("different settings in reviewed ticket")
	}
	if !strings.Contains(out["summary"].(string), "without a Harbor password") {
		t.Fatal(out)
	}
	private := a
	private.PrivatePreview = true
	restricted, err := callAgent(ctx, "plan_autodeploy", private)
	if err != nil || restricted["ticket"] == nil || restricted["detection"].(actions.Detection).Spec.PublicPreview || !strings.Contains(restricted["summary"].(string), "Require a Harbor password") || autoResume(private)["arguments"].(object)["privatePreview"] != true {
		t.Fatal(restricted, err)
	}
	proposals.Delete(restricted["ticket"])
	if err := os.WriteFile(filepath.Join(root, "harbor.yaml"), []byte("version: 1\nmailpit: false\nprivatePreview: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	manual, err := actions.DetectDefaults(ctx, root, s, a.Domain)
	if err != nil || manual.Spec.Mailpit || manual.Spec.PublicPreview {
		t.Fatal(manual, err)
	}
	if err := os.WriteFile(filepath.Join(root, "harbor.yaml"), []byte("version: 1\nprivatePreview: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	public, err := actions.DetectDefaults(ctx, root, s, a.Domain)
	if err != nil || !public.Spec.PublicPreview {
		t.Fatal(public, err)
	}
	if err := os.Remove(filepath.Join(root, "harbor.yaml")); err != nil {
		t.Fatal(err)
	}
	op := models.Operation{ServerID: s.ID, Status: "waiting", Kind: "Create project"}
	if err := model.Create(ctx, &op); err != nil {
		t.Fatal(err)
	}
	draft := models.Provision{ServerID: s.ID, OperationID: op.ID, Spec: db.NewJSON(manual.Spec), Root: spec.Root, Status: "finish", Token: strings.Repeat("b", 32)}
	if err := model.Create(ctx, &draft); err != nil {
		t.Fatal(err)
	}
	out, err = callAgent(ctx, "plan_autodeploy", toolArgs{Path: root})
	if err != nil || out["provisionId"] != draft.ID || out["ticket"] == nil || out["detection"].(actions.Detection).Spec != manual.Spec {
		t.Fatal(out, err)
	}
	op.Status = "unknown"
	if err := model.Save(ctx, &op); err != nil {
		t.Fatal(err)
	}
	out, err = callAgent(ctx, "plan_autodeploy", toolArgs{Path: root})
	if err != nil || out["operationId"] != op.ID || out["status"] != "review_required" || out["ticket"] != nil {
		t.Fatal(out, err)
	}
}

func TestAutodeployDestination(t *testing.T) {
	spec := models.Plan{Repo: "git@github.com:example/billing.git", Branch: "main"}
	p := models.Project{ID: 1, ServerID: 2, Repo: "https://github.com/example/billing", Branch: "main", Domain: "billing.test"}
	other := p
	other.ID, other.ServerID, other.Domain = 2, 3, "other.test"
	projects := []models.Project{p, other}
	if _, ok := matchDestination(toolArgs{}, spec, projects, nil); ok {
		t.Fatal("ambiguous destination")
	}
	spec.Domain = p.Domain
	if target, ok := matchDestination(toolArgs{}, spec, projects, nil); !ok || target.project != 1 {
		t.Fatal(target)
	}
	spec.Branch = "other"
	if _, ok := matchDestination(toolArgs{}, spec, projects, nil); ok {
		t.Fatal("branch drift")
	}
	if _, err := parseToolArguments("plan_autodeploy", json.RawMessage(`{"path":"site","password":"ignored"}`)); err == nil {
		t.Fatal("unexpected argument")
	}
}

func TestPreviewMonitoring(t *testing.T) {
	p := models.Project{ServerID: 2, Domain: "billing.test", Owner: "billing", Links: db.NewJSON(map[string]string{
		"managed:harbor-billing-redis.service": "exclusive", "systemd:harbor-billing-worker-0.service": "exclusive",
		"managed:harbor-other-redis.service": "exclusive", "managed:harbor-billing-mailpit.service": "shared",
	})}
	p.Settings = db.NewJSON(models.Resource{"health": "/up"})
	if !strings.Contains(previewMonitoring(p, true)["arguments"].(object)["configuration"].(string), "https://billing.test/up") {
		t.Fatal("missing public health check")
	}
	patch := previewMonitoring(p, false)["arguments"].(object)["configuration"].(string)
	if patch != `{"renewals":["billing.test"],"services":["harbor-billing-redis.service","harbor-billing-worker-0.service"]}` {
		t.Fatal(patch)
	}
}
