package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDisposableAgentRelease(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_AGENT_LAB") != "1" {
		t.Skip("requires disposable primary after release tests")
	}
	t.Setenv("HOME", t.TempDir())
	c := tests.New(t)
	ctx := c.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	const alias = "harbor-lab-primary"
	id, e := services.ProbeSSH(ctx, services.Connection{Host: alias})
	check(e)
	s := models.Server{Name: "Disposable", Host: alias, RemoteUser: id.User, CheckedAt: date.Now(ctx)}
	check(model.Create(ctx, &s))
	admin := services.From(ctx).Administrator
	check(admin.Unlock(ctx, s, []byte("disposable-nopasswd")))
	defer admin.Lock()
	const root = "/srv/harbor-lab"
	cfg := models.Resource{"current": root + "/releases/initial", "scheme": "http", "health": "/", "workflow": "static-release", "trigger": "none", "instances": "1"}
	p := models.Project{Name: "fixture", ServerID: s.ID, Kind: "Static site", Domain: "app.test", Owner: id.User, Root: root, Repo: root + "/source", Branch: "main", Links: db.NewJSON(map[string]string{"nginx:app.test": "exclusive"}), Settings: db.NewJSON(cfg)}
	check(model.Create(ctx, &p))
	prior := models.Operation{ServerID: s.ID, Kind: "Deploy", Status: "success", Target: p.Name}
	check(model.Create(ctx, &prior))
	d := models.Deployment{ProjectID: p.ID, OperationID: prior.ID, RequestID: "initial", Candidate: cfg["current"], Status: "success", Settings: db.NewJSON(cfg)}
	check(model.Create(ctx, &d))
	client, server := net.Pipe()
	defer client.Close()
	go serveAgent(ctx, server, "fixture")
	check(client.SetDeadline(time.Now().Add(90 * time.Second)))
	_, e = fmt.Fprintln(client, "fixture")
	check(e)
	input, output := json.NewDecoder(client), json.NewEncoder(client)
	call := func(tool string, args object) object {
		t.Helper()
		check(output.Encode(object{"id": 1, "jsonrpc": "2.0", "method": "tools/call", "params": object{"name": tool, "arguments": args}}))
		var reply struct {
			Result struct {
				StructuredContent object
				IsError           bool
			}
		}
		check(input.Decode(&reply))
		if reply.Result.IsError {
			t.Fatal(tool, reply.Result.StructuredContent)
		}
		return reply.Result.StructuredContent
	}
	t.Setenv("HARBOR_DESKTOP", "1")
	checkAgentRecovery(t, ctx, p)
	t.Setenv("HARBOR_DESKTOP", "0")
	arg := object{"projectId": p.ID}
	call("inspect_project", arg)
	var obs models.Observation
	for _, tool := range []string{"plan_deployment", "plan_rollback"} {
		plan := call(tool, arg)
		if plan["status"] != "requires_approval" {
			t.Fatal(plan)
		}
		// Only the test renderer answers the private native pipe on the isolated fixture.
		t.Setenv("HARBOR_DESKTOP", "1")
		r, w, e := os.Pipe()
		check(e)
		original := os.Stdout
		os.Stdout = w
		if tool == "plan_deployment" {
			admin.Lock()
		}
		done := make(chan bool, 1)
		go func() {
			scan := bufio.NewScanner(r)
			unlocked := tool != "plan_deployment"
			for scan.Scan() {
				if !unlocked && strings.HasPrefix(scan.Text(), "HARBOR_NOTICE ") && strings.Contains(scan.Text(), "Unlock administrator access") {
					if e := admin.Unlock(ctx, s, []byte("disposable-nopasswd")); e != nil {
						t.Error(e)
						done <- false
						return
					}
					unlocked = true
					continue
				}
				if payload, ok := strings.CutPrefix(scan.Text(), "HARBOR_DIALOG "); ok {
					var dialog map[string]string
					valid := unlocked && json.Unmarshal([]byte(payload), &dialog) == nil && dialog["kind"] == "approve" && dialog["body"] == plan["summary"] && strings.Contains(dialog["body"], "app.test")
					if valid {
						services.Reply(dialog["key"], []byte("APPLY"))
					} else {
						services.Reply(dialog["key"], nil)
					}
					done <- valid
					return
				}
			}
			done <- false
		}()
		var result object
		func() {
			defer func() { os.Stdout = original; w.Close(); r.Close() }()
			result = call("execute_approved_operation", object{"ticket": plan["ticket"]})
		}()
		if !<-done {
			t.Fatal("missing approval")
		}
		t.Setenv("HARBOR_DESKTOP", "0")
		op := object{"operationId": result["operationId"]}
		launches := 0
		remote := services.From(ctx).Remote
		services.From(ctx).Remote = func(parent context.Context, server models.Server, program string, data any) ([]byte, error) {
			params, _ := data.(map[string]any)
			if params["runner"] != nil {
				launches++
				if tool == "plan_deployment" {
					// Let the detached runner start, then drop SSH before its acknowledgement.
					timed, cancel := context.WithTimeout(parent, 2*time.Second)
					defer cancel()
					return remote(timed, server, strings.Replace(program, "def report(state, summary):", "def report(state, summary):\n    import time; time.sleep(5)", 1), data)
				}
			}
			return remote(parent, server, program, data)
		}
		for i := 0; i < 60; i++ {
			check(actions.Deployments(ctx))
			status := call("get_operation", op)
			if i == 0 && tool == "plan_deployment" {
				if status["status"] != "unknown" {
					t.Fatal("expected lost acknowledgement", status)
				}
				c.Travel(time.Minute)
				continue
			}
			if status["status"] == "success" {
				break
			}
			if status["status"] != "running" || i == 59 {
				t.Fatal(status)
			}
			time.Sleep(400 * time.Millisecond)
		}
		services.From(ctx).Remote = remote
		if launches != 1 {
			t.Fatal("unexpected runner launches", launches)
		}
		call("get_logs", op)
		rev, e := services.From(ctx).Remote(ctx, s, `import subprocess
print(subprocess.check_output(["git","-C","/srv/harbor-lab/current","rev-parse","HEAD"],text=True).strip())`, nil)
		check(e)
		now := date.Now(ctx)
		obs.ServerID = s.ID
		obs.Kind = "projects"
		obs.CheckedAt = &now
		obs.Items = db.NewJSON([]models.Resource{{"root": root, "revision": strings.TrimSpace(string(rev))}})
		if obs.ID == 0 {
			check(model.Create(ctx, &obs))
		} else {
			check(model.Save(ctx, &obs))
		}
		if result := call("verify_project", arg); result["latestReleaseVerified"] != true {
			t.Fatal(result)
		}
		t.Log(tool, "passed, active Git revision and HTTP response verified")
	}
}
