package main

import (
	"app/models"
	"app/services"
	"app/tests"
	"context"
	"encoding/json"
	"go.laravel.com/date"
	"go.laravel.com/model"
	"strings"
	"testing"
)

func TestFilteredAgentOutput(t *testing.T) {
	result := filteredResult(object{"ticket": "keep", "versions": []models.ScriptVersion{{Build: "make\nexport DB_PASSWORD=hidden\ncat log", Post: "-----BEGIN PRIVATE KEY-----\nhidden"}},
		"details": object{"token": "hidden", "logs": []string{"Authorization: Bearer hidden", "postgres://user:hidden@db:5432/test", "--password hidden", "\x1b[31mhidden", "{\"api_key\":\"hidden\"}", "plain output"}}})
	data, err := json.Marshal(result)
	if err != nil || strings.Contains(string(data), "hidden") || !strings.Contains(string(data), "plain output") || result["ticket"] != "keep" {
		t.Fatal(err, string(data))
	}
}

func TestTrustedCommandWithoutNativeDialogs(t *testing.T) {
	ctx := tests.New(t).Context()
	t.Setenv("HARBOR_DESKTOP", "0")
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "fixture", CheckedAt: date.Now(ctx)}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	svc := services.From(ctx)
	svc.Administrator.SetTrust(ctx, services.SessionScope(s), "trusted")
	defer svc.Administrator.Lock()
	calls := 0
	svc.Remote = func(context.Context, models.Server, string, any) ([]byte, error) {
		calls++
		return []byte(`{"exitCode":0,"output":"hello\nDB_PASSWORD=hidden"}`), nil
	}
	args := toolArgs{Server: s.ID, Command: "pwd", Path: "/tmp", Purpose: "fixture", Timeout: 5}
	plan, err := callAgent(ctx, "plan_ssh_command", args)
	if err != nil || plan["requiresMacApproval"] != false {
		t.Fatal(err, plan)
	}
	ticket := plan["ticket"].(string)
	result, err := executeAgent(ctx, ticket)
	if err != nil || result["output"] != "hello\n[redacted]" {
		t.Fatal(err, result)
	}
	if _, err := executeAgent(ctx, ticket); err == nil {
		t.Fatal("ticket replay")
	}
	plan, err = callAgent(ctx, "plan_ssh_command", args)
	if err != nil {
		t.Fatal(err)
	}
	svc.Administrator.Lock()
	if _, err := executeAgent(ctx, plan["ticket"].(string)); err == nil || calls != 1 {
		t.Fatal("executed while locked")
	}
}
