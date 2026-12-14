package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"bufio"
	"encoding/json"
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
	for _, stage := range []string{"refresh", "base", "go-1.27.5"} {
		tool := "plan_server_provision"
		if stage == "go-1.27.5" {
			tool = "plan_software_install"
			args.Software = stage
		}
		plan, err := callAgent(ctx, tool, args)
		if err != nil || plan["status"] != "requires_approval" || !strings.Contains(plan["summary"].(string), stage+" · ") {
			t.Fatal(stage, plan["status"], err)
		}
		ticket := plan["ticket"].(string)
		// Only this disposable fixture can acknowledge the exact reviewed native message.
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		original := os.Stdout
		os.Stdout = write
		approved := make(chan bool, 1)
		go func() {
			scan := bufio.NewScanner(read)
			scan.Buffer(nil, 1<<20)
			for scan.Scan() {
				raw, ok := strings.CutPrefix(scan.Text(), "HARBOR_DIALOG ")
				if !ok {
					continue
				}
				var req map[string]string
				valid := json.Unmarshal([]byte(raw), &req) == nil && req["kind"] == "approve" && req["body"] == plan["summary"]
				if valid {
					services.Reply(req["key"], []byte("APPLY"))
				} else {
					services.Reply(req["key"], nil)
				}
				approved <- valid
				return
			}
			approved <- false
		}()
		var result object
		func() {
			defer func() { os.Stdout = original; write.Close(); read.Close() }()
			result, err = callAgent(ctx, "execute_approved_operation", toolArgs{Ticket: ticket})
		}()
		if !<-approved || err != nil || result["stage"] != stage || result["status"] != "success" {
			t.Fatal(stage, err, result)
		}
		if _, err = callAgent(ctx, "execute_approved_operation", toolArgs{Ticket: ticket}); err == nil {
			t.Fatal("reused ticket")
		}
		state, err := callAgent(ctx, "get_server_provision_status", toolArgs{Server: s.ID})
		if err != nil || state["stage"] != stage || state["operationId"] == nil || state["nextAction"] == nil {
			t.Fatal(stage, err)
		}
		t.Log("verified", stage, "and rejected ticket replay")
		if state["status"] == "reboot_required" && stage == "base" {
			// The separate reboot is exercised by TestDisposableFreshServer.
			t.Log("reboot pending")
		}
	}
	if err := actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	checkDisposableCommand(t, ctx, s, false, false, true)
}
