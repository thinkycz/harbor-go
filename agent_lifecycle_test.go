package main

import (
	"app/actions"
	"app/models"
	"app/services"
	"app/tests"
	"bufio"
	"crypto/rand"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
)

// The isolated native peer implements credential storage only. Any user dialog fails the test.
func TestTrustedFreshLifecycle(t *testing.T) {
	if os.Getenv("HARBOR_LIFECYCLE") != "1" {
		t.Skip("requires disposable Lima guest")
	}
	home := os.Getenv("LIMA_HOME")
	if filepath.Clean(home) != home || !strings.HasPrefix(home, "/tmp/harbor-check.") || filepath.Dir(filepath.Dir(home)) != "/tmp" || filepath.Base(home) != "vms" {
		t.Fatal("expected isolated fixture")
	}
	config := filepath.Join(home, "harbor-bootstrap", "ssh.config")
	data, err := os.ReadFile(config)
	if err != nil || !strings.Contains(string(data), "127.0.0.1") {
		t.Fatal("expected loopback SSH")
	}
	t.Setenv("HARBOR_SSH_CONFIG", config)
	hostEnv := os.Environ()
	run := func(name string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), name, args...)
		cmd.Env = append(hostEnv, "HARBOR_MODE=lab")
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatalf("%s: %v %s", name, e, out)
		}
		return strings.TrimSpace(string(out))
	}
	if run("limactl", "shell", "harbor-bootstrap", "--", "hostname") != "lima-harbor-bootstrap" {
		t.Fatal("unexpected guest")
	}
	key := run("limactl", "shell", "harbor-bootstrap", "--", "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	local := t.TempDir()
	t.Setenv("HOME", local)
	if err = os.Mkdir(filepath.Join(local, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(local, ".ssh", "known_hosts"), []byte("git.example.test "+key+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HARBOR_DESKTOP", "1")
	ctx := tests.New(t).Context()
	s := models.Server{Name: "Disposable", Host: "lima-harbor-bootstrap", OS: "Ubuntu 24.04", RemoteUser: "root", Username: "root", CheckedAt: date.Now(ctx)}
	if err = model.Create(ctx, &s); err != nil {
		t.Fatal(err)
	}
	admin := services.From(ctx).Administrator
	defer admin.Lock()
	source := services.SessionScope(s)
	next := s
	next.RemoteUser, next.Username = "harboradmin", "harboradmin"
	target := services.SessionScope(next)
	admin.SetTrust(ctx, source, "trusted")
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	before := os.Stdout
	os.Stdout = write
	done := make(chan struct{})
	defer func() { os.Stdout = before; write.Close(); <-done; read.Close() }()
	go func() {
		defer close(done)
		secret := rand.Text()
		scanner := bufio.NewScanner(read)
		scanner.Buffer(nil, 1<<20)
		for scanner.Scan() {
			payload, ok := strings.CutPrefix(scanner.Text(), "HARBOR_DIALOG ")
			if !ok {
				continue
			}
			var req map[string]string
			if json.Unmarshal([]byte(payload), &req) != nil {
				t.Error("invalid native frame")
				return
			}
			var reply []byte
			switch {
			case req["kind"] == "credential" && (req["title"] == source || req["title"] == target):
				reply = []byte(secret)
			case req["kind"] == "bootstrapVerified" && req["title"] == source && req["body"] == target:
				admin.SetTrust(ctx, target, "trusted")
				admin.SetTrust(ctx, source, "")
				reply = []byte{1}
			default:
				t.Errorf("unexpected user prompt %s", req["kind"])
			}
			services.Reply(req["key"], reply)
		}
	}()
	b := newFixtureBridge(t, ctx)
	setupArgs := object{"serverId": s.ID, "timezone": "UTC"}
	for _, stage := range []string{"bootstrap", "refresh", "base", "reboot", "php8.3", "mysql", "redis", "node-22"} {
		tool, args := "plan_server_provision", setupArgs
		if stage == "reboot" && args == nil {
			continue
		}
		if stage == "php8.3" || stage == "mysql" || stage == "redis" || stage == "node-22" {
			tool, args = "plan_software_install", object{"serverId": s.ID, "software": stage}
		}
		plan := b.call(tool, args)
		if plan["status"] != "ready" || plan["requiresMacApproval"] != false || plan["ticket"] == nil {
			t.Fatal(stage, plan)
		}
		result := b.call("execute_approved_operation", object{"ticket": plan["ticket"]})
		if result["stage"] != stage || result["status"] != "success" {
			t.Fatal(stage, result)
		}
		if tool == "plan_server_provision" {
			if plan["stage"] != stage || result["operationId"] == nil {
				t.Fatal("missing setup receipt", stage)
			}
			setupArgs = nil
			if resume, ok := result["resume"].(map[string]any); ok {
				if resume["tool"] != tool {
					t.Fatal("unexpected resume tool")
				}
				setupArgs = object(resume["arguments"].(map[string]any))
			}
			if (stage == "bootstrap" || stage == "refresh") && setupArgs == nil {
				t.Fatal("missing continuation", stage)
			}
		}
		t.Log("verified unattended", stage)
	}

	run("bash", "scripts/laravel-fixture.sh")
	run("bash", "scripts/acme-fixture.sh", "lifecycle")
	t.Log("created Laravel application and isolated ACME and Git providers")
	b.call("refresh_inventory", object{"serverId": s.ID})
	if err = actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(local, "Developer", "fixtureweb")
	run("git", "clone", "-q", "-b", "main", filepath.Join(os.Getenv("HARBOR_DATA_DIR"), "fixture.bundle"), dir)
	run("git", "-C", dir, "remote", "set-url", "origin", "git@git.example.test:git/site.git")
	args := object{"serverId": s.ID, "path": dir, "domain": "provision.test"}
	trusted := func(tool string, args object) object {
		t.Helper()
		plan := b.call(tool, args)
		if plan["status"] != "ready" || plan["requiresMacApproval"] != false || plan["ticket"] == nil {
			t.Fatal(tool, plan)
		}
		return b.call("execute_approved_operation", object{"ticket": plan["ticket"]})
	}
	guest := func(script string) string {
		t.Helper()
		return run("limactl", "shell", "harbor-bootstrap", "--", "sudo", "bash", "-ec", `test "$(hostname)" = lima-harbor-bootstrap
`+script)
	}

	inventory := func() string {
		return guest(`set -o pipefail
 for path in /var/www /home /etc/nginx/sites-{available,enabled} /etc/php/8.3/fpm/pool.d /etc/systemd/system /etc/letsencrypt/{live,renewal,archive} /var/lib/private /var/lib/harbor/projects /var/spool/cron/crontabs; do
     if [[ -d "$path" ]]; then find "$path" -mindepth 1 -maxdepth 1 ! -path /etc/letsencrypt/live/README -printf '%p\n' | sort; fi
 done
 cut -d: -f1 /etc/passwd | sort
 mysql -NBe "SHOW DATABASES; SELECT user,host FROM mysql.user ORDER BY user,host"`)
	}
	baseline := inventory()
	prepared := trusted("plan_autodeploy", args)
	if prepared["phase"] != "prepare" || prepared["status"] != "requires_configuration" {
		t.Fatal(prepared["message"], prepared["status"])
	}
	run("limactl", "shell", "harbor-bootstrap", "--", "sudo", "bash", "-ec", `test "$(hostname)" = lima-harbor-bootstrap
printf '%s ' 'restrict,command="git-upload-pack /home/git/site.git"' > /home/git/.ssh/authorized_keys
cat /home/fixtureweb/.ssh/id_ed25519.pub >> /home/git/.ssh/authorized_keys
chmod 644 /home/git/.ssh/authorized_keys`)
	result := trusted("plan_autodeploy", args)
	if result["phase"] != "finish" || result["status"] != "queued" {
		t.Fatal(result["message"], result["status"])
	}
	t.Log("verified unattended preparation and Git resume")
	for i := 0; i < 420; i++ {
		if err = actions.Deployments(ctx); err != nil {
			t.Fatal(err)
		}
		state := b.call("get_operation", object{"operationId": result["operationId"]})
		if state["status"] == "success" {
			break
		}
		if i == 419 || state["status"] != "running" {
			t.Fatal(state)
		}
		time.Sleep(time.Second)
	}
	if run("limactl", "shell", "harbor-bootstrap", "--", "curl", "-fsS", "https://provision.test/fixture") != "first" {
		t.Fatal("unexpected release")
	}
	t.Log("verified HTTPS Laravel release")

	p, err := model.Query[models.Project]().WhereEq("server_id", s.ID).WhereEq("domain", "provision.test").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p.Settings.V["current"] == "" || p.Owner != "fixtureweb" {
		t.Fatal("missing active mapping")
	}
	site := object{"projectId": p.ID}
	if err = actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	inspection := b.call("verify_project", site)
	// Public DNS intentionally excludes .test. Verify the HTTPS route from the guest above.
	if inspection["revision"] != run("git", "-C", dir, "rev-parse", "HEAD") {
		t.Fatal("live inventory does not match the published revision", inspection["revision"])
	}
	guest(`cd /var/www/fixtureweb/fixtureweb/current
test -s public/build/manifest.json
systemctl is-active --quiet harbor-fixtureweb-worker-0
systemctl is-active --quiet harbor-fixtureweb-mailpit
test -f /etc/letsencrypt/renewal/provision.test.conf
grep -q 'https://provision.test/' /etc/harbor/continuity.json
grep -q 'harbor-fixtureweb-worker-0.service' /etc/harbor/continuity.json
runuser -u fixtureweb -- php artisan fixture:dispatch
for i in {1..90}; do
    if [[ -s storage/processed && -s storage/tick ]]; then break; fi
    sleep 1
done
test "$(cat storage/processed)" = first
test "$(cat storage/tick)" = first`)
	status := trusted("plan_service_action", object{"projectId": p.ID, "service": "mailpit", "action": "status"})
	if status["service"].(map[string]any)["count"] != float64(1) {
		t.Fatal("missing queued mail")
	}
	t.Log("verified live monitoring, worker, scheduler and Mailpit")
	verified := trusted("plan_admin_action", object{"serverId": s.ID, "projectId": p.ID, "task": "db-verify"})
	if verified["status"] != "success" {
		t.Fatal(verified)
	}
	backup := trusted("plan_backup", site)
	if backup["status"] != "saved" {
		t.Fatal(backup)
	}
	t.Log("verified isolated MySQL grants, encrypted backup and restore")
	boot := guest("cat /proc/sys/kernel/random/boot_id")
	admin.Disconnect(next)
	guest("systemd-run --on-active=2s /usr/bin/systemctl reboot")
	for i := 0; i < 60; i++ {
		time.Sleep(2 * time.Second)
		cmd := exec.CommandContext(t.Context(), "limactl", "shell", "harbor-bootstrap", "--", "bash", "-ec", `test "$(cat /proc/sys/kernel/random/boot_id)" != "`+boot+`"
 for unit in nginx mysql redis-server cron harbor-fixtureweb-worker-0 harbor-fixtureweb-mailpit; do systemctl is-active --quiet "$unit"; done
 test "$(curl -fsS --max-time 5 https://provision.test/fixture)" = first`)
		cmd.Env = hostEnv
		if cmd.Run() == nil {
			break
		}
		if i == 59 {
			t.Fatal("website recovery after reboot not verified")
		}
	}
	t.Log("verified application and services after reboot")
	retired := trusted("plan_retire_project", site)
	if retired["status"] != "success" {
		t.Fatal(retired)
	}
	if err = actions.NextScan(ctx); err != nil {
		t.Fatal(err)
	}
	if len(b.call("list_projects", object{"serverId": s.ID})["projects"].([]any)) != 0 {
		t.Fatal("mapping retained")
	}
	guest(`test ! -e /etc/nginx/sites-available/provision.test
test ! -L /etc/nginx/sites-enabled/provision.test
test ! -e /etc/letsencrypt/renewal/provision.test.conf
test ! -e /var/www/fixtureweb/fixtureweb
test ! -e /var/spool/cron/crontabs/fixtureweb
python3 -IB - <<'PY'
import json
from pathlib import Path
monitor = json.loads(Path("/etc/harbor/continuity.json").read_text())
assert not any("provision.test" in url for url in monitor["routes"])
assert "provision.test" not in monitor["renewals"]
assert not any(unit.startswith("harbor-fixtureweb-") for unit in monitor["services"])
assert "provision.test" not in json.loads(Path("/etc/harbor/renewals.json").read_text())
PY
for unit in harbor-fixtureweb-worker-0 harbor-fixtureweb-mailpit; do
    test "$(systemctl show -P ActiveState "$unit")" = inactive
done`)
	t.Log("verified unattended TLS retirement and removal of mapping and checks")
	cleanup, err := os.ReadFile("scripts/purge-fixture.py")
	if err != nil {
		t.Fatal(err)
	}
	token := p.Settings.V["provision"]
	if len(token) != 32 || strings.Trim(token, "0123456789abcdef") != "" {
		t.Fatal("missing ownership receipt")
	}
	guest("python3 -IB - <<'PY'\nexpected_owner='fixtureweb'\ntoken='" + token + "'\n" + string(cleanup) + "\nPY")
	if final := inventory(); final != baseline {
		t.Fatalf("server inventory differs after cleanup\ninitial %s\nfinal %s", baseline, final)
	}
	t.Log("verified original server inventory before guest teardown")
}
