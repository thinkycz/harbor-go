package main

import (
	"app/actions"
	"app/commands"
	"app/models"
	"app/services"
	"app/tests"
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go.laravel.com/date"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

type fixtureBridge struct {
	t   *testing.T
	in  *json.Decoder
	out *json.Encoder
}

func newFixtureBridge(t *testing.T, ctx context.Context) fixtureBridge {
	t.Helper()
	client, server := net.Pipe()
	t.Cleanup(func() { client.Close() })
	go serveAgent(ctx, server, "fixture")
	if err := client.SetDeadline(time.Now().Add(25 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintln(client, "fixture"); err != nil {
		t.Fatal(err)
	}
	return fixtureBridge{t, json.NewDecoder(client), json.NewEncoder(client)}
}
func (b fixtureBridge) request(name string, args object, blocked bool) object {
	b.t.Helper()
	if err := b.out.Encode(object{"id": 1, "jsonrpc": "2.0", "method": "tools/call", "params": object{"name": name, "arguments": args}}); err != nil {
		b.t.Fatal(err)
	}
	var reply struct {
		Result struct {
			StructuredContent object
			IsError           bool
		}
	}
	if err := b.in.Decode(&reply); err != nil {
		b.t.Fatal(err)
	}
	res := reply.Result.StructuredContent
	if res == nil || reply.Result.IsError != blocked {
		b.t.Fatal(name, res)
	}
	return res
}
func (b fixtureBridge) call(name string, args object) object {
	b.t.Helper()
	return b.request(name, args, false)
}

// This renderer exists only in the test binary, with a temporary home and fixture database.
func (b fixtureBridge) review(name string, args object) object {
	b.t.Helper()
	return b.reviewOutcome(name, args, false)
}

func (b fixtureBridge) reviewOutcome(name string, args object, blocked bool) object {
	t := b.t
	t.Helper()
	plan := b.call(name, args)
	if plan["status"] != "requires_approval" || plan["ticket"] == nil {
		t.Fatal(name, plan)
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	before := os.Stdout
	os.Stdout = write
	done := make(chan int, 1)
	go func() {
		count := 0
		defer func() { done <- count }()
		scan := bufio.NewScanner(read)
		scan.Buffer(nil, 1<<20)
		for scan.Scan() {
			payload, ok := strings.CutPrefix(scan.Text(), "HARBOR_DIALOG ")
			if !ok {
				continue
			}
			var req map[string]string
			if json.Unmarshal([]byte(payload), &req) != nil {
				return
			}
			var answer []byte
			switch {
			case count == 0 && req["kind"] == "approve" && req["body"] == plan["summary"]:
				answer = []byte("APPLY")
			case count == 1 && name == "plan_resource_change" && req["kind"] == "approve" && strings.Contains(req["body"], `"ok": true`):
				answer = []byte("APPLY")
			case count == 1 && name == "plan_backup_retention" && req["kind"] == "approve" && strings.Contains(req["body"], "latest 7 verified"):
				answer = []byte("APPLY")
			case count == 1 && name == "get_deployment_script" && req["kind"] == "approve" && strings.Contains(req["body"], "echo fixture"):
				answer = []byte("APPLY")
			case count == 1 && name == "plan_restore_backup" && req["kind"] == "approve" && strings.Contains(req["body"], "new encrypted disk image"):
				answer = []byte("APPLY")
			case count == 2 && name == "plan_restore_backup" && req["kind"] == "secret":
				answer = []byte(rand.Text())
			default:
				t.Errorf("unexpected %s prompt for %s", req["kind"], name)
			}
			count++
			services.Reply(req["key"], answer)
		}
	}()
	defer func() {
		os.Stdout = before
		write.Close()
		count := <-done
		read.Close()
		want := 1
		if name == "plan_restore_backup" {
			want = 3
		}
		if name == "plan_resource_change" || name == "get_deployment_script" || name == "plan_backup_retention" {
			want = 2
		}
		if count != want {
			t.Errorf("%s dialogs %d want %d", name, count, want)
		}
	}()
	ticket := object{"ticket": plan["ticket"]}
	result := b.request("execute_approved_operation", ticket, blocked)
	b.request("execute_approved_operation", ticket, true)
	return result
}

func TestAgentLocalWorkflows(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	s := models.Server{Name: "Disposable", Host: "fixture.test"}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{Name: "fixture", ServerID: s.ID, Kind: "Laravel PHP", Domain: "app.test", Settings: db.NewJSON(models.Resource{}), Links: db.NewJSON(map[string]string{})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	b := newFixtureBridge(t, ctx)
	site := object{"projectId": p.ID}
	server := object{"serverId": s.ID}
	b.review("plan_preferences_update", object{"configuration": `{"username":"","folder":"html","php":"8.4","port":"","incidentNotifications":false}`})
	if b.call("get_preferences", object{})["preferences"].(map[string]any)["folder"] != "html" {
		t.Fatal("preferences")
	}
	b.review("plan_schedule_update", object{"projectId": p.ID, "state": "inactive"})
	if b.call("get_schedule_policy", site)["policy"].(map[string]any)["state"] != "inactive" {
		t.Fatal("schedule")
	}
	b.review("plan_script_update", object{"projectId": p.ID, "build": "echo fixture", "migrate": "", "post": ""})
	if len(b.review("get_deployment_script", site)["versions"].([]any)) != 1 {
		t.Fatal("script")
	}
	task := services.Begin(ctx, s.ID, 0, "Desktop", "Queued test")
	defer services.Finish(task, nil)
	started := make(chan bool, 1)
	go func() { started <- services.AwaitStart(task, 10*time.Second) }()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if rows := services.Tasks(s.ID, 0, true); len(rows) > 0 && rows[0].Cancellable {
			break
		}
		time.Sleep(time.Millisecond)
	}
	b.review("cancel_operation", object{"serverId": s.ID, "task": services.ActivityID(task)})
	if <-started {
		t.Fatal("cancelled task started")
	}
	op := models.Operation{ServerID: s.ID, Kind: "Custom SSH", Status: "unknown"}
	if err := model.Create(ctx, &op); err != nil {
		t.Fatal(err)
	}
	b.review("plan_acknowledge_command", object{"serverId": s.ID, "operationId": op.ID})
	if b.call("get_operation", object{"operationId": op.ID})["status"] != "reviewed" {
		t.Fatal("outcome")
	}
	b.review("plan_remove_mapping", site)
	if len(b.call("list_projects", server)["projects"].([]any)) != 0 {
		t.Fatal("mapping")
	}
}

func checkAgentRecovery(t *testing.T, ctx context.Context, p models.Project) {
	t.Helper()
	b := newFixtureBridge(t, ctx)
	site := object{"projectId": p.ID}
	preview := b.call("preview_deployment", site)
	comparison := b.call("compare_revisions", site)
	if preview["revision"] != comparison["target"] || preview["branch"] != "main" || comparison["matches"] != false {
		t.Fatal("unexpected target", comparison)
	}
	if b.review("plan_backup", site)["status"] != "saved" {
		t.Fatal("snapshot")
	}
	b.review("plan_backup_retention", object{"serverId": p.ServerID, "count": 7})
	if got := b.call("list_backups", object{"serverId": p.ServerID})["retention"]; got != float64(7) {
		t.Fatal("retention", got)
	}
	rows, err := services.LocalBackups(p.ServerID)
	if err != nil || len(rows) != 1 || !rows[0].Key || rows[0].Verified == "" {
		t.Fatal("encrypted backup", err)
	}
	args := object{"projectId": p.ID, "snapshot": snapshotID(rows[0])}
	key := filepath.Join(os.Getenv("HOME"), ".harbor-recovery", rows[0].File+".key")
	if err = os.Rename(key, key+".missing"); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"plan_verify_backup", "plan_restore_backup"} {
		b.request(tool, args, true)
	}
	if err = os.Rename(key+".missing", key); err != nil {
		t.Fatal(err)
	}
	if result := b.review("plan_recovery_verification", object{"serverId": p.ServerID, "projectId": p.ID}); result["status"] != "verified" {
		t.Fatal(result)
	}
	if b.review("plan_verify_backup", args)["status"] != "verified" || b.review("plan_restore_backup", args)["status"] != "restored" {
		t.Fatal("recovery")
	}
	files, err := filepath.Glob(filepath.Join(os.Getenv("HOME"), "Harbor Backups", "server-*", "Restored-*", "Recovery.sparseimage"))
	if err != nil || len(files) != 1 {
		t.Fatal("isolated restore missing", err)
	}
}

func TestAgentMappingWorkflow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	s := models.Server{Name: "Disposable", Host: "fixture.test"}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	now := date.Now(ctx)
	row := models.Observation{ServerID: s.ID, Kind: "projects", CheckedAt: &now, Items: db.NewJSON([]models.Resource{{"name": "Other", "root": "/srv/other", "current": "/srv/other/current", "domains": "other.test"}})}
	if err := model.Create(ctx, &row); err != nil {
		t.Fatal(err)
	}
	b := newFixtureBridge(t, ctx)
	server := object{"serverId": s.ID}
	mapping := object{"serverId": s.ID, "root": "/srv/other", "current": "/srv/other/current", "name": "Other", "kind": "Static site", "branch": "main", "domain": "other.test", "workflow": "static-release", "checkedAt": b.call("discover_websites", server)["checkedAt"]}
	encode := func() string {
		raw, err := json.Marshal([]object{mapping})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	b.review("plan_batch_adoption", object{"serverId": s.ID, "configuration": encode()})
	rows := b.call("list_projects", server)["projects"].([]any)
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	p := rows[0].(map[string]any)
	mapping["previousRoot"], mapping["trigger"], mapping["updatedAt"], mapping["name"] = mapping["root"], "none", p["updatedAt"], "Renamed"
	args := object{"projectId": p["id"], "configuration": encode()}
	b.review("plan_update_project", args)
	if b.call("inspect_project", object{"projectId": p["id"]})["project"].(map[string]any)["name"] != "Renamed" {
		t.Fatal("mapping unchanged")
	}
	b.request("plan_update_project", args, true)
}

func TestDisposableAgentConnections(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_AGENT_LAB") != "1" {
		t.Skip("requires disposable primary")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	b := newFixtureBridge(t, ctx)
	const host = "harbor-lab-primary"
	id, err := services.ProbeSSH(ctx, services.Connection{Host: host})
	if err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`{"name":"Lab","host":"harbor-lab-primary","username":%q,"port":22,"environment":"development"}`, id.User)
	args := object{"configuration": config}
	if b.review("test_connection", args)["user"] != id.User {
		t.Fatal("wrong identity")
	}
	saved := b.review("plan_add_server", args)
	if saved["status"] != "saved" {
		t.Fatal(saved)
	}
	if err = actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	args["serverId"] = saved["serverId"]
	args["configuration"] = strings.Replace(config, "Lab", "Updated", 1)
	updated := b.review("plan_update_server", args)
	if updated["serverId"] != saved["serverId"] || updated["status"] != "saved" {
		t.Fatal(updated)
	}
	if err = actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	rows := b.call("list_servers", object{})["servers"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["name"] != "Updated" {
		t.Fatal(rows)
	}
	s, err := model.Find[models.Server](ctx, int64(saved["serverId"].(float64)))
	if err != nil {
		t.Fatal(err)
	}
	admin := services.From(ctx).Administrator
	if err = admin.Unlock(ctx, s, []byte("disposable-nopasswd")); err != nil {
		t.Fatal(err)
	}
	defer admin.Lock()
	res := b.review("plan_resource_change", object{"serverId": s.ID, "configuration": `{"kind":"nginx","action":"test","name":"app.test"}`})
	if res["status"] != "success" || res["details"] == nil {
		t.Fatal(res)
	}
	for _, tool := range []string{"plan_admin_action", "run_monitoring_check"} {
		args := object{"serverId": s.ID}
		if tool == "plan_admin_action" {
			args["task"] = "disk"
		}
		t.Log(tool)
		if tool == "run_monitoring_check" {
			if err = admin.ApplyBaseMonitor(ctx, s); err != nil {
				t.Fatal(err)
			}
		}
		result := b.review(tool, args)
		if result["status"] != "success" || result["refreshOperationId"] == nil {
			t.Fatal(tool, result)
		}
		if err = actions.NextScan(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDisposableAgentRetirement(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_AGENT_LAB") != "1" {
		t.Skip("requires disposable managed service")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	s := models.Server{Name: "Disposable secondary", Host: "harbor-lab-secondary"}
	id, err := services.ProbeSSH(ctx, services.Connection{Host: s.Host})
	if err != nil {
		t.Fatal(err)
	}
	s.RemoteUser = id.User
	if err = model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	admin := services.From(ctx).Administrator
	if err = admin.Unlock(ctx, s, []byte("disposable-nopasswd")); err != nil {
		t.Fatal(err)
	}
	defer admin.Lock()
	const token = "1234567890abcdef1234567890abcdef"
	p := models.Project{Name: "Owned", ServerID: s.ID, Domain: "owned.test", Kind: "Static site", Root: "/srv/harborfixture", Owner: "harborfixture", Settings: db.NewJSON(models.Resource{"current": "/srv/harborfixture/releases/harbor-" + token, "provision": token, "mailpit": "yes"}), Links: db.NewJSON(map[string]string{"managed:harbor-harborfixture-mailpit.service": "exclusive", "nginx:owned.test": "exclusive"})}
	if err = model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	b := newFixtureBridge(t, ctx)
	for _, action := range []string{"restart", "status"} {
		res := b.review("plan_service_action", object{"projectId": p.ID, "service": "mailpit", "action": action})
		if res["service"].(map[string]any)["state"] != "active" {
			t.Fatal(res)
		}
	}
	result := b.review("plan_retire_project", object{"projectId": p.ID})
	if result["status"] != "success" || len(b.call("list_projects", object{"serverId": s.ID})["projects"].([]any)) != 0 {
		t.Fatal(result)
	}
	data, err := services.From(ctx).Remote(ctx, s, `import pathlib,subprocess
assert not pathlib.Path('/srv/harborfixture').exists()
assert not pathlib.Path('/etc/nginx/sites-enabled/owned.test').is_symlink()
assert subprocess.run(['systemctl','is-active','--quiet','harbor-harborfixture-mailpit.service']).returncode!=0
print("retired")`, nil)
	if err != nil || strings.TrimSpace(string(data)) != "retired" {
		t.Fatal("retirement verification", err)
	}
}

func TestDisposableAgentProvision(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_AGENT_LAB") != "1" || !strings.HasPrefix(os.Getenv("LIMA_HOME"), "/tmp/harbor-check.") {
		t.Skip("requires isolated local ACME and Git")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	s := models.Server{Name: "Disposable secondary", Host: "harbor-lab-secondary"}
	run := func(command string, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, command, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", command, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if run("limactl", "shell", s.Host, "--", "hostname") != "lima-harbor-lab-secondary" {
		t.Fatal("lab secondary required")
	}
	id, err := services.ProbeSSH(ctx, services.Connection{Host: s.Host})
	if err != nil {
		t.Fatal(err)
	}
	s.RemoteUser = id.User
	s.CheckedAt = date.Now(ctx)
	if err = model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	admin := services.From(ctx).Administrator
	if err = admin.Unlock(ctx, s, []byte("disposable-nopasswd")); err != nil {
		t.Fatal(err)
	}
	defer admin.Lock()
	b := newFixtureBridge(t, ctx)
	b.call("refresh_inventory", object{"serverId": s.ID})
	if err = actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "Developer", "fixtureweb")
	run("git", "clone", "-q", "-b", "main", filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "fixture.bundle"), dir)
	run("git", "-C", dir, "remote", "set-url", "origin", "git@git.example.test:git/site.git")
	rev := run("git", "-C", dir, "rev-parse", "HEAD")
	detected := b.call("detect_project", object{"path": dir})["detection"].(map[string]any)
	if detected["revision"] != rev || detected["spec"].(map[string]any)["kind"] != "Static site" {
		t.Fatal(detected)
	}
	lookup := object{"serverId": s.ID, "path": dir}
	if res := b.call("check_project_compatibility", lookup); res["status"] != "ready" {
		t.Fatal(res)
	}
	if len(b.call("match_project", lookup)["matches"].([]any)) != 0 {
		t.Fatal("premature match")
	}
	args := object{"serverId": s.ID, "path": dir, "domain": "provision.test"}
	prepared := b.review("plan_provision", args)
	if prepared["phase"] != "prepare" || prepared["status"] != "requires_configuration" {
		t.Fatal(prepared["message"], prepared["status"])
	}
	// The isolated repository accepts only the new account's read-only upload-pack command.
	run("limactl", "shell", s.Host, "--", "sudo", "bash", "-ec", `test "$(hostname)" = lima-harbor-lab-secondary
printf '%s ' 'restrict,command="git-upload-pack /home/git/site.git"' > /home/git/.ssh/authorized_keys
cat /home/fixtureweb/.ssh/id_ed25519.pub >> /home/git/.ssh/authorized_keys
chmod 644 /home/git/.ssh/authorized_keys`)
	args["provisionId"] = prepared["provisionId"]
	result := b.review("plan_provision", args)
	if result["phase"] != "finish" || result["status"] != "queued" || !strings.Contains(fmt.Sprint(result["nextAction"]), "get_operation") {
		t.Fatal(result["message"], result["status"])
	}
	matches := b.call("match_project", lookup)["matches"].([]any)
	if len(matches) != 1 || matches[0].(map[string]any)["domain"] != "provision.test" {
		t.Fatal(matches)
	}
	op := object{"operationId": result["operationId"]}
	for i := 0; i < 60; i++ {
		if err = actions.Deployments(ctx); err != nil {
			t.Fatal(err)
		}
		state := b.call("get_operation", op)
		if state["status"] == "success" {
			break
		}
		if i == 59 || state["status"] != "running" {
			t.Fatal(state)
		}
		time.Sleep(time.Second)
	}
	if run("limactl", "shell", s.Host, "--", "curl", "-fsS", "https://provision.test/") != "Harbor provisioned" {
		t.Fatal("route failed")
	}
	fix := b.review("plan_fix", object{"projectId": matches[0].(map[string]any)["id"], "fix": "test_renewal"})
	if fix["status"] != "success" {
		t.Fatal(fix)
	}
	run("limactl", "shell", s.Host, "--", "sudo", "grep", "-q", "simulation", "/var/lib/harbor-status/tls-provision.test.json")
}

func TestDisposableAgentRebuild(t *testing.T) {
	if !services.Laboratory() || os.Getenv("HARBOR_AGENT_LAB") != "1" {
		t.Skip("requires disposable MySQL site")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "rehearsal.json"))
	must(err)
	var recipe struct{ Live, Candidate string }
	must(json.Unmarshal(raw, &recipe))
	if !revisionPattern.MatchString(recipe.Live) || !revisionPattern.MatchString(recipe.Candidate) {
		t.Fatal("missing revisions")
	}
	s := models.Server{Name: "Disposable secondary", Host: "harbor-lab-secondary", CheckedAt: date.Now(ctx)}
	id, err := services.ProbeSSH(ctx, services.Connection{Host: s.Host})
	must(err)
	s.RemoteUser = id.User
	must(model.Create(ctx, &s))
	admin := services.From(ctx).Administrator
	must(admin.Unlock(ctx, s, []byte("disposable-nopasswd")))
	defer admin.Lock()
	cfg := models.Resource{"current": "/srv/rebuild/releases/legacy", "workflow": "php-assets-first", "trigger": "none", "php": "8.5", "scheme": "https", "health": "/", "instances": "1"}
	p := models.Project{Name: "Rebuild", Kind: "Laravel PHP", Domain: "rebuild.test", Owner: s.RemoteUser, Root: "/srv/rebuild", Repo: "/srv/rebuild/source", Branch: "main", ServerID: s.ID, Settings: db.NewJSON(cfg), Links: db.NewJSON(map[string]string{"nginx:rebuild.test": "exclusive"})}
	must(model.Create(ctx, &p))
	prior := models.Operation{ServerID: s.ID, Kind: "Deploy", Status: "success", Target: p.Name}
	must(model.Create(ctx, &prior))
	must(model.Create(ctx, &models.Deployment{ProjectID: p.ID, OperationID: prior.ID, RequestID: "first", Revision: recipe.Live, Candidate: cfg["current"], Status: "success", Settings: db.NewJSON(cfg)}))
	must(model.Create(ctx, &models.ProjectReview{ProjectID: p.ID, ServerID: s.ID, Area: "database", State: "verified", DatabaseName: "legacy", Runtime: fmt.Sprintf("hb_%x", sha256.Sum256([]byte(p.Root+"\nlegacy")))[:19], Scope: models.ReviewScope(s, p)}))
	b := newFixtureBridge(t, ctx)
	site := object{"projectId": p.ID}
	args := object{"projectId": p.ID, "liveRevision": recipe.Live, "candidateRevision": recipe.Candidate}
	if blocked := b.call("plan_rebuild", args); blocked["status"] != "blocked" || blocked["ticket"] != nil {
		t.Fatal(blocked)
	}
	dir, err := os.UserConfigDir()
	must(err)
	dir = filepath.Join(dir, "Harbor Rehearsals")
	must(os.MkdirAll(dir, 0700))
	must(os.WriteFile(filepath.Join(dir, recipe.Live+"-"+recipe.Candidate+".json"), raw, 0600))
	for _, tool := range []string{"plan_rebuild", "plan_rollback"} {
		if tool == "plan_rollback" {
			args = site
		}
		res := b.review(tool, args)
		op := object{"operationId": res["operationId"]}
		for i := 0; i < 60; i++ {
			must(actions.Deployments(ctx))
			st := b.call("get_operation", op)
			if st["status"] == "success" {
				break
			}
			if i == 59 || st["status"] != "running" {
				t.Fatal(st)
			}
			time.Sleep(time.Second)
		}
		p, err = model.Find[models.Project](ctx, p.ID)
		must(err)
		review, err := services.BackupReview(ctx, s, p)
		must(err)
		want := "rebuilt"
		if tool == "plan_rollback" {
			want = "legacy"
			if review.DatabaseName != "legacy" {
				t.Fatal("wrong rollback schema")
			}
		} else if !strings.HasPrefix(review.DatabaseName, "hbnew") {
			t.Fatal("missing new schema")
		}
		body, err := services.From(ctx).Remote(ctx, s, `import subprocess
print(subprocess.check_output(["curl","-fsS","https://rebuild.test/"],text=True).strip())
`, nil)
		must(err)
		if strings.TrimSpace(string(body)) != want {
			t.Fatal("wrong release")
		}
		if tool == "plan_rebuild" {
			verify := object{"serverId": s.ID, "projectId": p.ID, "task": "db-verify"}
			deployment, e := model.Query[models.Deployment]().WhereEq("project_id", p.ID).OrderByDesc("id").First(ctx)
			must(e)
			source := deployment.Settings.V["sourceRevision"]
			if source != recipe.Live {
				t.Fatal("missing source revision")
			}
			originalSchema := deployment.Settings.V["sourceSchema"]
			deployment.Settings.V["sourceSchema"] = "unrelated"
			must(model.Save(ctx, &deployment))
			mismatch := b.reviewOutcome("plan_admin_action", verify, true)
			if mismatch["code"] != "database_check_previous_mapping" {
				t.Fatal(mismatch)
			}
			deployment.Settings.V["sourceSchema"] = originalSchema
			deployment.Settings.V["sourceRevision"] = strings.Repeat("0", 40)
			must(model.Save(ctx, &deployment))
			denied := b.reviewOutcome("plan_admin_action", verify, true)
			if denied["code"] != "database_check_previous_revision" || !strings.Contains(fmt.Sprint(denied["nextAction"]), "previous checkout") {
				t.Fatal(denied)
			}
			failure, e := model.Query[models.Operation]().WhereEq("server_id", s.ID).WhereEq("kind", "Database db-verify "+p.Domain).OrderByDesc("id").First(ctx)
			must(e)
			if failure.Status != "failed" || failure.Summary != denied["nextAction"] {
				t.Fatal("desktop diagnosis does not match MCP")
			}
			deployment.Settings.V["sourceRevision"] = source
			must(model.Save(ctx, &deployment))
			t.Log("verified scoped previous-release mismatch in Activity and MCP")
			stale := b.call("plan_admin_action", verify)
			if !strings.Contains(fmt.Sprint(stale["summary"]), review.DatabaseName) {
				t.Fatal("missing database preview")
			}
			result := b.review("plan_admin_action", verify)
			raw, _ := proposals.LoadAndDelete(stale["ticket"])
			q := raw.(proposal)
			if err := commands.VerifyDatabase(ctx, s.ID, p.ID, q.Args.DatabaseCheckDigest); err != commands.ErrDatabaseChanged {
				t.Fatal("prior review was reused", err)
			}
			if result["permissionsVerified"] != true || result["releaseAccessVerified"] != true {
				t.Fatal(result)
			}
			receipt, e := models.LatestReview(ctx, p, "database")
			must(e)
			if receipt.State != "verified" || receipt.Generation == "" || receipt.DatabaseName != review.DatabaseName {
				t.Fatal("missing verification receipt")
			}
			t.Log("verified isolated database pair with one approval and no typing")
		}
		t.Log(tool, want)
	}
	if b.call("get_recovery_status", site)["verifiedLocalSnapshots"] != float64(2) {
		t.Fatal("both releases require verified snapshots")
	}
}

func TestLatestRecoveryScope(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	s := models.Server{Name: "fixture", Host: "fixture"}
	if err := model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	p := models.Project{ServerID: s.ID, Domain: "fixture.test", Name: "fixture", Kind: "Static site", Settings: db.NewJSON(models.Resource{}), Links: db.NewJSON(map[string]string{})}
	if err := model.Create(ctx, &p); err != nil {
		t.Fatal(err)
	}
	b := newFixtureBridge(t, ctx)
	b.request("plan_recovery_verification", object{"serverId": s.ID, "projectId": p.ID + 1}, true)
	result := b.review("plan_recovery_verification", object{"serverId": s.ID})
	if result["status"] != "review" || result["archives"].([]any)[0].(object)["status"] != "unavailable" {
		t.Fatal(result)
	}
	targets, err := services.RecoveryTargets(ctx, s, p.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	targets[0].Domain = "changed.test"
	if _, err := services.VerifyRecovery(ctx, s, p.ID, targets); err == nil {
		t.Fatal("changed approval accepted")
	}
}

func TestDatabaseVerificationBindsProvisionAndRebuildHistory(t *testing.T) {
	ctx := tests.New(t).Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s := models.Server{Name: "fixture", Host: "fixture.test", RemoteUser: "forge"}
	must(model.Create(ctx, &s))
	token := strings.Repeat("c", 32)
	root := "/var/www/app/app"
	p := models.Project{Name: "site", Kind: "Laravel PHP", Domain: "site.test", Owner: "app", Root: root, Repo: "git@github.com:example/app.git", Branch: "main", ServerID: s.ID,
		Settings: db.NewJSON(models.Resource{"current": root + "/releases/one", "profile": actions.ProductionProfile, "provision": token, "php": "8.5"}),
		Links:    db.NewJSON(map[string]string{"mysql:app": "exclusive"})}
	must(model.Create(ctx, &p))
	op := models.Operation{ServerID: s.ID, Status: "success", Kind: "Deploy", Target: p.Name}
	must(model.Create(ctx, &op))
	first := models.Deployment{ProjectID: p.ID, OperationID: op.ID, RequestID: token, Revision: strings.Repeat("a", 40), Candidate: p.Settings.V["current"], Status: "success", Settings: p.Settings}
	must(model.Create(ctx, &first))
	check, err := commands.PrepareDatabaseCheck(ctx, s, p)
	must(err)
	if !strings.Contains(check.Summary, "provisioning record") || check.Digest == "" {
		t.Fatal("no initial verification")
	}
	first.RequestID = "subsequent"
	must(model.Save(ctx, &first))
	if _, err := commands.PrepareDatabaseCheck(ctx, s, p); err == nil {
		t.Fatal("missing rollback release accepted")
	}
	p.Owner = s.RemoteUser
	schema := "hbnew0123456789abcdef"
	p.Settings.V = models.Resource{"current": root + "/releases/two", "legacyAnchor": first.Candidate, "rebuildSchema": schema, "runtimeSchema": schema}
	must(model.Save(ctx, &p))
	key := fmt.Sprintf("hb_%x", sha256.Sum256([]byte(root+"\n"+schema)))[:19]
	must(model.Create(ctx, &models.ProjectReview{ProjectID: p.ID, ServerID: s.ID, Area: "database", State: "review", DatabaseName: schema, Runtime: key, Migration: key + "_ddl"}))
	op.ID = 0
	op.Steps = db.NewJSON([]models.Step{{Name: "Verify runtime database identity", Status: "success"}})
	must(model.Create(ctx, &op))
	d := models.Deployment{ProjectID: p.ID, OperationID: op.ID, RequestID: "rebuilt", Revision: strings.Repeat("b", 40), Previous: first.Candidate, Candidate: p.Settings.V["current"], Status: "success", Settings: db.NewJSON(models.Resource{"sourceSchema": "legacy", "runtimeSchema": "legacy", "sourceRevision": first.Revision, "switchSchema": schema})}
	must(model.Create(ctx, &d))
	check, err = commands.PrepareDatabaseCheck(ctx, s, p)
	must(err)
	if !strings.Contains(check.Summary, "older receipts") {
		t.Fatal("missing legacy history")
	}
	first.Revision = strings.Repeat("f", 40)
	must(model.Save(ctx, &first))
	changed, err := commands.PrepareDatabaseCheck(ctx, s, p)
	must(err)
	if changed.Digest == check.Digest || strings.Contains(changed.Summary, "older receipts") {
		t.Fatal("source revision mismatch accepted")
	}
}
