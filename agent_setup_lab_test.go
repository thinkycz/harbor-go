package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/model"
)

func TestDisposableAgentSetup(t *testing.T) {
	if os.Getenv("HARBOR_SETUP_LAB") != "1" {
		t.Skip("requires disposable Ubuntu host")
	}
	home := os.Getenv("LIMA_HOME")
	if filepath.Clean(home) != home || !strings.HasPrefix(home, "/tmp/harbor-check.") || filepath.Dir(filepath.Dir(home)) != "/tmp" || filepath.Base(home) != "vms" {
		t.Fatal("isolated Lima directory required")
	}
	config := filepath.Join(home, "harbor-bootstrap", "ssh.config")
	data, err := os.ReadFile(config)
	if err != nil || !strings.Contains(string(data), "127.0.0.1") {
		t.Fatal("expected loopback SSH")
	}
	t.Setenv("HARBOR_SSH_CONFIG", config)
	t.Setenv("HOME", t.TempDir())
	ctx := tests.New(t).Context()
	s := models.Server{Name: "Disposable", Host: "lima-harbor-bootstrap", CheckedAt: date.Now(ctx)}
	id, err := services.ProbeSSH(ctx, services.Connection{Host: s.Host})
	if err != nil {
		t.Fatal(err)
	}
	s.Username, s.RemoteUser, s.OS = id.User, id.User, id.OS
	if err = model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	admin := services.From(ctx).Administrator
	defer admin.Lock()
	args := toolArgs{Server: s.ID, Timezone: "UTC"}
	locked, err := callAgent(ctx, "plan_server_provision", args)
	if err != nil || locked["status"] != "requires_authentication" || locked["ticket"] != nil {
		t.Fatal(locked, err)
	}
	if err = admin.Unlock(ctx, s, []byte("disposable-nopasswd")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBOR_DESKTOP", "1")
	checkDisposableCommand(t, ctx, s, true, true, false)
	checkDisposableCommand(t, ctx, s, false, false, false)
	checkDisposableCommand(t, ctx, s, true, false, false)
	b := newFixtureBridge(t, ctx)
	server := object{"serverId": s.ID}
	for _, stage := range []string{"refresh", "base", "go-1.27.5"} {
		tool, params := "plan_server_provision", object{"serverId": s.ID, "timezone": "UTC"}
		if stage == "go-1.27.5" {
			tool, params = "plan_software_install", object{"serverId": s.ID, "software": stage}
		}
		result := b.review(tool, params)
		if result["stage"] != stage || result["status"] != "success" {
			t.Fatal(stage, result)
		}
		state := b.call("get_server_provision_status", server)
		ready := b.call("get_server_readiness", server)
		if state["stage"] != stage || state["operationId"] == nil || state["nextAction"] == nil || ready["stage"] != stage || ready["status"] != state["status"] || ready["checks"] == nil {
			t.Fatal(stage, state, ready)
		}
		t.Log("verified", stage, "and rejected ticket replay")
	}
	if err := actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	checkDisposableCommand(t, ctx, s, false, false, true)
}
