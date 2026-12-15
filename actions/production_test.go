package actions

import (
	"app/models"
	"app/ops"
	"encoding/json"
	jsonv2 "encoding/json/v2"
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
	if err != nil || !ValidSite(d.Spec) || !d.Spec.PublicPreview || !d.Spec.InvoiceBackup || !d.Spec.WorkerScript || !d.Spec.SchedulerScript || d.Spec.PHP != "8.3" || d.Spec.Workers != 1 || !d.Spec.Scheduler {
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
	d, err := detectSite(path, models.Server{ID: 1}, "invoice.test", "production", "8.5", ProductionProfile)
	if err != nil || !ValidSite(d.Spec) || !d.Spec.PublicPreview || d.Revision != "8dca1305de4e634039d75b4a1185a0c5327ba33b" || !d.Spec.InvoiceBackup {
		t.Fatal(d, err)
	}
	spec := d.Spec
	spec.Node = "22"
	spec.Mailpit = os.Getenv("HARBOR_INVOICE_CAPTURE") == "1"
	if spec.Mailpit {
		spec.Name = d.appName
	}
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
		if spec.Mailpit {
			delete(data, "values")
			data["backup"] = strings.Repeat("a", 64)
		}
		out := vm(encode(data) + nginxHelper + "\n" + mysqlHelper + "\n" + addonScript + "\n" + productionScript + "\n" + provisionScript)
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
	deploy := func(request string) outcome {
		t.Helper()
		input := map[string]any{"project": p, "settings": cfg, "token": request}
		out := vm(encode(input) + `
from pathlib import Path
base=Path('/var/lib/harbor/jobs')/args['token']
base.mkdir()
os.chdir(base)
Path('input.json').write_text(json.dumps(args))
` + nginxHelper + "\n" + ownership + "\n" + runner + "\nprint(json.dumps(result))")
		var result outcome
		if json.Unmarshal([]byte(out), &result) != nil || result.Status != "success" || result.Revision != d.Revision {
			t.Fatal(out)
		}
		return result
	}
	result := deploy(token)
	if last := result.Steps[len(result.Steps)-1]; last.Name != "Set up monitoring" || last.Status != "success" {
		t.Fatal(result, vm(`
from pathlib import Path
report = Path("/var/lib/harbor-status/monitor.json")
print(json.loads(report.read_bytes())["failures"] if report.exists() else "missing report")
`))
	}
	vm(ops.DeploymentMonitoring + `
from pathlib import Path
import subprocess
cfg = json.loads(Path("/etc/harbor/continuity.json").read_bytes())
report = json.loads(Path("/var/lib/harbor-status/monitor.json").read_bytes())
url = "https://invoice.test/up"
assert cfg["routes"] == {url:200} and report["checks"][url] == [200,200]
assert cfg["renewals"] == report["renewalHosts"] == ["invoice.test"]
assert report["timerCovered"] and not report["failures"]
assert {"nginx.service","php8.5-fpm.service","cron.service","mysql.service","certbot.timer",
        "harbor-easyinvoice-worker-0.service","harbor-easyinvoice-redis.service"} <= set(report["serviceNames"])
if "harbor-easyinvoice-mailpit.service" in cfg["services"]:
    assert "harbor-easyinvoice-mailpit.service" in report["serviceNames"]
subprocess.run(["systemctl","is-active","--quiet","harbor-monitor.timer"],check=True)
config = Path("/etc/harbor/continuity.json")
before = config.stat().st_ino
monitor_deployment("invoice.test", ("/up", 200), [], True)
assert config.stat().st_ino == before
try:
    monitor_deployment("invoice.test", ("/up", 204), ["systemd-journald.service"], True)
except RuntimeError as err:
    assert str(err) == "Health route not verified"
else:
    raise AssertionError("Conflicting route incorrectly verified")
cfg["services"].append("systemd-journald.service")
assert json.loads(config.read_bytes()) == cfg
`)
	data := map[string]any{"action": "status", "owner": spec.Owner, "token": token, "root": spec.Root, "current": result.Candidate, "domain": spec.Domain, "revision": d.Revision, "keys": configurationKeys(true)}
	out := vm(encode(data) + nginxHelper + "\n" + productionScript + "\n" + launchScript)
	var state ProductionStatus
	if json.Unmarshal([]byte(out), &state) != nil || !state.PreviewVerified || !state.PublicPreview || state.Attested || state.Access != "public" || state.Revision != d.Revision {
		t.Fatal(out)
	}
	data["action"] = "restrict"
	out = vm(encode(data) + nginxHelper + "\n" + productionScript + "\n" + launchScript)
	if json.Unmarshal([]byte(out), &state) != nil || !state.PreviewVerified || state.Access != "private" || state.PublicPreview {
		t.Fatal(out)
	}
	p.Settings.V["current"] = result.Candidate
	next := deploy(strings.Repeat("c", 32))
	if last := next.Steps[len(next.Steps)-1]; last.Name != "Set up monitoring" || last.Status != "warning" {
		t.Fatal("existing public check must flag private denial", next)
	}
	if next.Previous != result.Candidate || next.Candidate == result.Candidate {
		t.Fatal(next)
	}
	result = next
	data["action"], data["current"] = "status", result.Candidate
	out = vm(encode(data) + nginxHelper + "\n" + productionScript + "\n" + launchScript)
	if json.Unmarshal([]byte(out), &state) != nil || !state.PreviewVerified || state.Access != "private" || state.PublicPreview {
		t.Fatal("redeployment changed restricted access", out)
	}
	if spec.Mailpit {
		if !strings.Contains(out, "Mailpit captures") || !strings.Contains(out, "off-site mount") || strings.Contains(out, "Verify HTTPS") {
			t.Fatal(out)
		}
		vm(`
import subprocess,time,base64,urllib.request,zipfile
from pathlib import Path
info=json.loads((Path('/var/lib/harbor/projects')/('b'*32)/'mailpit.json').read_text())
req=urllib.request.Request('http://127.0.0.1:%s/api/v1/messages'%info['port'])
req.add_header('Authorization','Basic '+base64.b64encode(('harbor:'+info['key']).encode()).decode())
def send():
    php = r"""
require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
Illuminate\Support\Facades\Mail::raw("fixture",function($mail){ $mail->to('guest@example.test')->subject('Fixture'); });
dispatch(new App\Jobs\AccountBackupJob());
"""
    subprocess.run(['runuser','-u','easyinvoice','--','php8.5','-r',php],cwd='/var/www/easyinvoice/easyinvoice/current',check=True,timeout=30)
send()
for _ in range(30):
    archives=list(Path('/var/www/easyinvoice/easyinvoice/shared/storage/backups').glob('accounts-*.zip'))
    if archives and json.load(urllib.request.urlopen(req,timeout=3))['total']>0:
        with zipfile.ZipFile(archives[0]) as z:
            assert z.infolist() and all(item.flag_bits&1 for item in z.infolist())
        break
    time.sleep(1)
else:
    raise RuntimeError("Missing captured mail or encrypted local backup")
`)
		data["action"] = "configure"
		data["group"] = "identity"
		data["values"] = map[string]string{"APP_NAME": "Billing Suite", "MAIL_FROM_NAME": "Billing Team", "MAIL_FROM_ADDRESS": "billing@example.test"}
		out = vm(encode(data) + nginxHelper + "\n" + productionScript + "\n" + launchScript)
		if json.Unmarshal([]byte(out), &state) != nil || state.Access != "private" || !strings.Contains(out, "Mailpit captures") {
			t.Fatal(out)
		}
		vm(`
from pathlib import Path
env=Path("/var/www/easyinvoice/easyinvoice/shared/.env").read_text()
assert 'APP_NAME="Billing Suite"' in env
assert 'INVOICE_BACKUP_PASSWORD="'+'a'*64+'"' in env
assert 'MAIL_HOST=127.0.0.1' in env and 'LOG_CHANNEL="daily"' in env
`)
		for _, action := range []string{"launch", "open_preview", "status", "restrict"} {
			data["action"] = action
			out = vm(encode(data) + nginxHelper + "\n" + productionScript + "\n" + launchScript)
			var access ProductionStatus
			public := action == "open_preview" || action == "status"
			if json.Unmarshal([]byte(out), &access) != nil || access.Attested || !access.PreviewVerified || !access.CapturedMail || access.PublicPreview != public || (access.Access == "public") != public || len(access.Blockers) == 0 {
				t.Fatal(action, out)
			}
		}
		return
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
    subprocess.run(['runuser','-u','easyinvoice','--','php8.5','-r',php],cwd='/var/www/easyinvoice/easyinvoice/current',check=True,timeout=30)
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

func TestMailpitPrivatePreview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	spec := models.Plan{Kind: "Laravel PHP", Profile: ProductionProfile, Environment: "production", Domain: "billing.test", Owner: "billing", Root: "/var/www/billing/billing", Repo: "git@github.com:example/billing.git", Branch: "main", Revision: strings.Repeat("a", 40), Name: "billing", PHP: "8.5", Database: true, TLS: true, Scheduler: true, Workers: 1, Instances: 1, PackageManager: "npm"}
	captured := spec
	captured.Mailpit = true
	if !ValidSite(captured) || !MatchesPreparedSite(spec, captured) || MatchesPreparedSite(captured, spec) {
		t.Fatal("mail capture review")
	}
	changed := captured
	changed.PublicPreview = true
	if MatchesPreparedSite(spec, changed) {
		t.Fatal("private draft changed to public")
	}
	changed = captured
	changed.Revision = strings.Repeat("b", 40)
	if MatchesPreparedSite(spec, changed) {
		t.Fatal("revision change")
	}
	python(t, productionScript+`
spec = dict(name="EasyInvoice", owner="easyinvoice", domain="invoice.test", environment="production",profile="laravel-production-v1",invoiceBackup=True)
env = mailpit_defaults(spec,"a"*64)
assert 'APP_NAME="EasyInvoice"' in env and 'MAIL_FROM_ADDRESS="noreply@invoice.test"' in env
assert "INVOICE_BACKUP_PASSWORD=" in env and "INVOICE_BACKUP_MIRROR" not in env
assert "MAIL_PASSWORD" not in env and 'LOG_CHANNEL="daily"' in env
assert production_values(dict(INVOICE_BACKUP_MIRROR="/mnt/site"),True,"mirror") == 'INVOICE_BACKUP_MIRROR="/mnt/site"\n'
for patch in (dict(INVOICE_BACKUP_PASSWORD="x"*40), dict(APP_KEY="x")):
    try:
        production_values(patch,True,"mirror")
        raise AssertionError()
    except ValueError:
        pass
try:
    mailpit_defaults(spec,"")
    raise AssertionError()
except ValueError:
    pass
`)
}

func TestPreparedMailpitTransition(t *testing.T) {
	saved, err := jsonv2.Marshal(models.Plan{Profile: ProductionProfile, Revision: strings.Repeat("a", 40)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "publicPreview") {
		t.Fatal("legacy private plan serialization changed")
	}
	_, validation, ok := strings.Cut(provisionScript, "        saved = json.loads((metadata / \"plan.json\").read_text())")
	if !ok {
		t.Fatal("missing saved plan check")
	}
	validation, _, _ = strings.Cut(validation, "    reply[\"message\"]")
	python(t, `
import json, os, tempfile
from pathlib import Path
saved = json.loads('`+string(saved)+`')
def require(test, message):
    assert test, message
def validate(spec, phase="finish"):
    if True:
`+validation+`
with tempfile.TemporaryDirectory() as work:
    metadata = root = Path(work)
    site, enabled = root/"nginx",root/"enabled"
    target = dict(saved, mailpit=True)
    validate(target)
    def reject(spec):
        try:
            validate(spec)
        except AssertionError:
            return
        raise AssertionError("unsafe transition")
    reject(dict(target, revision="b"*40))
    saved.pop("mailpit",None)
    validate(target)
    (root/"current").symlink_to("missing")
    reject(target)
`)
}

func TestPublicPreviewReview(t *testing.T) {
	p := models.Project{Domain: "invoice.test"}
	state := ProductionStatus{Access: "private", Revision: strings.Repeat("a", 40), CapturedMail: true, PreviewVerified: true, Blockers: []string{"Off-site backup missing"}, Checks: []string{"Registration"}}
	if summary, err := ProductionReview(p, "open_preview", state); err != nil || !strings.Contains(summary, "Anyone") || !strings.Contains(summary, state.Blockers[0]) {
		t.Fatal(summary, err)
	}
	if _, err := ProductionReview(p, "launch", state); err == nil {
		t.Fatal("Production launch must still be blocked")
	}
	for _, change := range []func(*ProductionStatus){
		func(s *ProductionStatus) { s.PreviewVerified = false },
		func(s *ProductionStatus) { s.CapturedMail = false },
		func(s *ProductionStatus) { s.Revision = "" },
		func(s *ProductionStatus) { s.Access = "public" },
	} {
		invalid := state
		change(&invalid)
		if _, err := ProductionReview(p, "open_preview", invalid); err == nil {
			t.Fatal(invalid)
		}
	}
}
