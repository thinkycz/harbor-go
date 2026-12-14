package main

import (
	"app/models"
	"app/tests"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"strings"
	"testing"
)

func TestManagedServicePlanScope(t *testing.T) {
	c := tests.New(t)
	ctx := c.Context()
	s := models.Server{Name: "fixture", Host: "alias", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "site", Kind: "Laravel PHP", Domain: "site.test", Owner: "site", ServerID: s.ID, Root: "/var/www/site/html", Links: db.NewJSON(map[string]string{"managed:harbor-site-mailpit.service": "exclusive"}), Settings: db.NewJSON(models.Resource{"mailpit": "yes", "provision": strings.Repeat("b", 32), "environment": "development"})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	a := toolArgs{Project: p.ID, Service: "mailpit", Action: "clear"}
	result, err := callAgent(ctx, "plan_service_action", a)
	if err != nil || result["status"] != "requires_approval" || !strings.Contains(result["summary"].(string), "Permanently delete") {
		t.Fatal(result, err)
	}
	ticket := result["ticket"].(string)
	defer proposals.Delete(ticket)
	a.Service = "meilisearch"
	if _, err = callAgent(ctx, "plan_service_action", a); err == nil {
		t.Fatal("unowned resource accepted")
	}
	if _, err = callAgent(ctx, "get_server_provision_status", toolArgs{Server: s.ID}); err != nil {
		t.Fatal(err)
	}
}
