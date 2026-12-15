package actions

import (
	"app/models"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestProductionResolution(t *testing.T) {
	now := time.Now()
	o := models.Observation{CheckedAt: &now}
	o.Items.V = []models.Resource{
		{"name": "php8.5", "state": "Installed", "version": "8.5.12", "service": "inactive", "fpm": "no"},
		{"name": "php8.4", "state": "Installed", "version": "8.4.28", "service": "active", "fpm": "yes"},
		{"name": "php8.3", "state": "Missing", "available": "8.3.37"},
	}
	d := Detection{Spec: models.Plan{Kind: "Laravel PHP"}, phpConstraint: "^8.3.0"}
	d.resolve(o)
	if d.Spec.PHP != "8.4" {
		t.Fatal(d)
	}
	d.Spec.PHP = "8.3"
	d.fixedPHP = true
	d.resolve(o)
	if d.Spec.PHP != "8.3" || d.Compatibility[1].Install != "php8.3" {
		t.Fatal(d)
	}
	d.Spec.PHP = "8.5"
	d.resolve(o)
	if d.Compatibility[1].Install != "start-php8.5-fpm" {
		t.Fatal(d)
	}
	d.Spec.Profile = ProductionProfile
	d.Requirements = []string{"ext-pcntl", "ext-redis"}
	d.Spec.PHP = "8.4"
	o.Items.V[1]["modulesChecked"] = "yes"
	o.Items.V[1]["extensions"] = "pcntl,redis"
	o.Items.V[1]["fpmExtensions"] = "gd"
	d.resolve(o)
	if d.Compatibility[2].Install != "php8.4-redis" {
		t.Fatal(d)
	}
}

func TestProductionProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := filepath.Join(home, "Developer", "billing")
	for path, value := range map[string]string{
		".git/config": "[remote \"origin\"]\n url = https://github.com/example/billing.git\n", ".git/HEAD": "ref: refs/heads/main", ".git/refs/heads/main": strings.Repeat("a", 40),
		"artisan": "php", "composer.json": `{"require":{"laravel/framework":"*","php":"^8.3.0"}}`, "composer.lock": "{}", "package.json": "{}", "package-lock.json": "{}",
		"harbor.yaml": "version: 1\nprofile: laravel-production-v1\nphp: 8.3\n", "provision/supervisor/default.sh": "exec php artisan queue:work", "provision/crontab/scheduler.sh": "exec ./artisan schedule:run", "config/filesystems.php": "INVOICE_BACKUP_PASSWORD",
	} {
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := Detect(root, 1, "billing.test")
	if err != nil || !ValidSite(d.Spec) || !d.Spec.InvoiceBackup || !d.Spec.WorkerScript || !d.Spec.SchedulerScript || d.Spec.PHP != "8.3" || d.Spec.Workers != 1 || !d.Spec.Scheduler {
		t.Fatal(d, err)
	}
	if _, err = detectSite(root, models.Server{}, "", "", "8.4", ""); err == nil {
		t.Fatal("overrode repository PHP pin")
	}
	p, cfg := newProject(d.Spec)
	if !strings.Contains(cfg["build"], "npm ci --include=dev --install-links") || strings.Contains(cfg["build"], "artisan migrate") || cfg["migrate"] != "php8.3 artisan migrate --force" || p.Links.V["managed:harbor-billing-redis.service"] != "exclusive" {
		t.Fatal(cfg)
	}
	if _, err = ProductionReview(p, "launch", ProductionStatus{Access: "private", Blockers: []string{"worker stopped"}}); err == nil {
		t.Fatal("allowed blocked launch")
	}
	if _, err = ProductionReview(p, "launch", ProductionStatus{Access: "private", Revision: d.Revision, Checks: []string{"Confirm restore"}}); err != nil {
		t.Fatal(err)
	}
}

func TestProductionSettings(t *testing.T) {
	python(t, productionScript+`
values = dict(APP_NAME="Billing", MAIL_HOST="smtp.test", MAIL_PORT="587", MAIL_USERNAME="owner",
              MAIL_PASSWORD='secret "test" $var', MAIL_FROM_NAME="Example Team", MAIL_FROM_ADDRESS="test@example.test")
assert 'MAIL_PASSWORD="secret \\"test\\" \\$var"' in production_values(values,False)
for key,value in (("APP_KEY","replace"), ("MAIL_PASSWORD","foo\nBAR=yes"), ("MAIL_PORT","0")):
    try:
        production_values({**values,key:value},False)
    except ValueError:
        continue
    raise AssertionError(key)
`)
}

// Run only in the isolated guest prepared by scripts/invoice-lab.sh.
func TestDisposableProductionRelease(t *testing.T) {
	path := os.Getenv("HARBOR_INVOICE_LAB")
	if path == "" || !strings.HasPrefix(os.Getenv("LIMA_HOME"), "/tmp/harbor-invoice.") {
		t.Skip("requires isolated production guest")
	}
	d, err := detectSite(path, models.Server{ID: 1}, "invoice.test", "production", "8.3", ProductionProfile)
	if err != nil || !ValidSite(d.Spec) || d.Revision != "5531664ba038d40ec89fdf59db8b3fcb60b3fc82" || !d.Spec.InvoiceBackup {
		t.Fatal(d, err)
	}
	spec := d.Spec
	spec.Node = "22"
	spec.Repo = "/tmp/invoice.git"
	token := strings.Repeat("b", 32)
	vm := func(source string) string {
		cmd := exec.CommandContext(t.Context(), "limactl", "shell", "harbor-invoice", "--", "sudo", "python3", "-IB", "-")
		cmd.Stdin = strings.NewReader("import socket,json,os\nassert socket.gethostname()=='lima-harbor-invoice'\nos.chdir('/')\n" + source)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	encode := func(v any) string {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return "args=json.loads(" + strconv.Quote(string(b)) + ")\n"
	}
	for _, phase := range []string{"prepare", "finish"} {
		data := map[string]any{"phase": phase, "token": token, "revision": d.Revision, "spec": spec, "preview": "private-preview-password", "values": map[string]string{"APP_NAME": "EasyInvoice", "MAIL_HOST": "127.0.0.1", "MAIL_PORT": "1025", "MAIL_USERNAME": "fixture", "MAIL_PASSWORD": "test", "MAIL_FROM_ADDRESS": "billing@example.test", "MAIL_FROM_NAME": "Billing", "INVOICE_BACKUP_PASSWORD": strings.Repeat("x", 40), "INVOICE_BACKUP_MIRROR": "/mnt/mirror"}}
		out := vm(encode(data) + nginxHelper + "\n" + mysqlHelper + "\n" + productionScript + "\n" + provisionScript)
		var res Preparation
		if json.Unmarshal([]byte(out), &res) != nil || !res.OK {
			t.Fatal(phase, out)
		}
		if phase == "prepare" {
			vm("import shutil\nshutil.chown('/tmp/invoice.git',user='" + spec.Owner + "')")
		}
	}
	p, cfg := newProject(spec)
	p.Settings.V["provision"] = token
	cfg["expectedRevision"] = d.Revision
	input := map[string]any{"project": p, "settings": cfg, "token": token}
	out := vm(encode(input) + `
from pathlib import Path
base=Path('/var/lib/harbor/jobs/fixture')
base.mkdir()
os.chdir(base)
Path('input.json').write_text(json.dumps(args))
` + nginxHelper + "\n" + ownership + "\n" + runner + "\nprint(json.dumps(result))")
	var result outcome
	if json.Unmarshal([]byte(out), &result) != nil || result.Status != "success" || result.Revision != d.Revision {
		t.Fatal(out)
	}
	vm(`
import socketserver, threading, subprocess
from pathlib import Path
assert Path('/var/www/easyinvoice/easyinvoice/current').is_symlink()
delivered = threading.Event()
class Capture(socketserver.StreamRequestHandler):
    def handle(self):
        self.wfile.write(b"220 localhost SMTP\r\n")
        for line in self.rfile:
            if line.startswith(b'EHLO'):
                response = b"250-localhost\r\n250 AUTH PLAIN\r\n"
            elif line.startswith(b'AUTH'):
                response = b"235 OK\r\n"
            elif line.startswith(b'DATA'):
                self.wfile.write(b"354 Ready\r\n")
                while self.rfile.readline() != b".\r\n":
                    pass
                delivered.set()
                response = b"250 accepted\r\n"
            elif line.startswith(b'QUIT'):
                self.wfile.write(b"221 Bye\r\n")
                return
            else:
                response = b"250 OK\r\n"
            self.wfile.write(response)
with socketserver.TCPServer(('127.0.0.1',1025),Capture) as server:
    threading.Thread(target=server.handle_request,daemon=True).start()
    php = r"""
require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
Illuminate\Support\Facades\Mail::raw("fixture",function($mail){ $mail->to('guest@example.test')->subject('Fixture'); });
dispatch(new App\Jobs\AccountBackupJob());
"""
    subprocess.run(['runuser','-u','easyinvoice','--','php8.3','-r',php],cwd='/var/www/easyinvoice/easyinvoice/current',check=True,timeout=30)
    assert delivered.wait(3)
import time
for _ in range(25):
    if list(Path('/mnt/mirror').glob('accounts-*.zip')):
        break
    time.sleep(1)
else:
    raise RuntimeError("The supervised queue did not deliver the mirrored archive")
`)
	for _, action := range []string{"status", "configure", "failedProbe", "launch", "restrict", "blocked"} {
		data := map[string]any{"action": action, "owner": spec.Owner, "token": token, "root": spec.Root, "current": result.Candidate, "domain": spec.Domain, "revision": d.Revision, "keys": configurationKeys(true)}
		if action == "configure" {
			data["values"] = map[string]string{"APP_NAME": "EasyInvoice", "MAIL_HOST": "127.0.0.1", "MAIL_PORT": "1025", "MAIL_USERNAME": "fixture", "MAIL_PASSWORD": "private-value-after-update", "MAIL_FROM_ADDRESS": "billing@example.test", "MAIL_FROM_NAME": "New name", "INVOICE_BACKUP_PASSWORD": strings.Repeat("x", 40), "INVOICE_BACKUP_MIRROR": "/mnt/mirror"}
		}
		if action == "blocked" {
			vm("os.unlink('/mnt/mirror/.easyinvoice-backup-volume')")
			data["action"] = "launch"
		}
		script := launchScript
		if action == "failedProbe" {
			data["action"] = "launch"
			script = strings.Replace(script, `if not http(False).startswith("2")`, `if True`, 1)
		}
		out = vm(encode(data) + nginxHelper + "\n" + productionScript + "\n" + script)
		var state ProductionStatus
		if json.Unmarshal([]byte(out), &state) != nil || strings.Contains(out, "private-value-after-update") || (len(state.Blockers) > 0) != (action == "blocked" || action == "failedProbe") || state.Revision != d.Revision || (state.Access == "public") != (action == "launch") {
			t.Fatal(action, out)
		}
	}
}
