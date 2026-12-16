package actions

import (
	"os/exec"
	"strings"
	"testing"

	"app/models"
	"app/ops"
)

func python(t *testing.T, source string) {
	t.Helper()
	bin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python 3 unavailable")
	}
	cmd := exec.CommandContext(t.Context(), bin, "-IB", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(source)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Python check failed: %v\n%s", err, out)
	}
}

func TestRemoteSyntax(t *testing.T) {
	for name, script := range map[string]string{"nginx": nginxHelper, "manage": ownership + "\n" + management, "release": ownership + "\n" + runner, "dispatch": dispatch, "scan": scanScript, "inspect": ownership + "\n" + inspectScript, "provision": provisionScript, "delete": deleteScript} {
		t.Run(name, func(t *testing.T) {
			python(t, "import ast\nast.parse(r'''"+script+"''')")
		})
	}
}

func TestInventoryParsers(t *testing.T) {
	// Load only the collector definitions, with no system commands or SSH.
	defs, _, ok := strings.Cut(scanScript, `collect("health", health)`)
	if !ok {
		t.Fatal("missing scan entry point")
	}
	python(t, defs+`
assert safe_url("https://user:example@example.test/team/site.git?access_token=example")=="https://example.test/team/site.git"
nginx=Path.cwd()
site=nginx/"forge-conf/123/site.conf"
site.parent.mkdir(parents=True)
include="include forge-conf/123/site.conf;"
directive="fastcgi_pass unix:/var/run/php/php8.4-fpm.sock;"
site.write_text(directive)
assert php_socket_version(include,nginx)=="8.4"
assert not php_socket_version("# "+include,nginx)
assert not php_socket_version(include+"\n"+directive.replace("8.4","8.3"),nginx)
site.rename(nginx/"other")
site.symlink_to(nginx/"other")
assert not php_socket_version(include,nginx)
assert safe_url("file:///etc/passwd")==""
assert safe_url("git@example.test:demo/site.git")=="git@example.test:demo/site.git"
run=lambda *args: "# skip\nPATH=/usr/bin\n@weekly /usr/bin/true\n# harbor-disabled * * * * * php /srv/web/current/artisan schedule:run"
rows=list(crons(account="site"))
assert len(rows)==2 and rows[0]["name"].startswith("site:") and rows[0]["schedule"]=="@weekly"
assert rows[1]["state"]=="Disabled" and rows[1]["task"]=="/srv/web/current/artisan schedule:run"
table = Path("crontab")
table.write_text("PATH=/bin\n# ignored\n* * * * * site php /srv/web/current/artisan schedule:run --token=hidden\n")
directory = Path("cron.d")
directory.mkdir()
(directory/"letsencrypt-renew-site").write_text("@weekly root /usr/bin/renew\n")
(directory/"unused.bak").write_text("@monthly root ignored\n")
results["projects"] = {"items":[{"root":"/srv/web"}]}
system = list(system_crons(table, directory))
assert len(system)==2 and system[0]["task"]=="Laravel scheduler" and system[0]["owner"]=="site"
assert system[0]["directory"]=="/srv/web/" and "hidden" not in str(system)
assert system[1]["task"]=="Certificate renewal" and system[1]["schedule"]=="@weekly"
job={"source":"/etc/cron.d/letsencrypt-renew-domain-123","task":"Certificate renewal"}
cert=Path("/etc/nginx/ssl/123/server.crt")
assert renewal_job(cert,[job]).startswith("Possible cron job ")
assert renewal_job(cert,[job,job])=="Unknown"
assert renewal_job(Path("/etc/nginx/ssl/1234/server.crt"),[job])=="Unknown"
from unittest.mock import patch,MagicMock
ctx=MagicMock()
ctx.wrap_socket.return_value.__enter__.return_value.getpeercert.return_value=b"fixture"
with patch.object(socket,"create_connection") as connect:
    assert check_binding(ctx,"demo.test",hashlib.sha256(b"fixture").hexdigest(),2)=="Verified"
    connect.assert_called_once_with(("127.0.0.1",443),timeout=2)
    assert check_binding(ctx,"demo.test","wrong",2)=="Different certificate"
    connect.side_effect=TimeoutError()
    assert check_binding(ctx,"demo.test","wrong",2)=="Local TLS unavailable"
collect("blocked",lambda: (_ for _ in ()).throw(PermissionError()))
assert results["blocked"]=={"issue":"Access denied"}
`)
}

func TestApplicationLogScope(t *testing.T) {
	python(t, `
import json
from pathlib import Path
base=Path.cwd()/"fixture"
logs=base/"storage/logs"
logs.mkdir(parents=True)
log=logs/"laravel.log"
log.write_text("before\n"*200+"ordinary event\nAuthorization: Bearer synthetic-value\n")
args={"source":"application","project":{"kind":"Laravel PHP","root":str(base),"settings":{"current":str(base)},"links":{}}}
`+inspectScript+`
assert "synthetic-value" not in result and "[redacted]" in result and "ordinary event" in result
assert len(result.splitlines())<=100
args["project"]["settings"]["current"]=str(base/"releases/old")
try:logs("application")
except ValueError:pass
else:raise AssertionError("stale release mapping was accepted")
args["project"]["settings"]["current"]=str(base)
log.unlink()
unrelated=base/"other"
unrelated.write_text("unrelated")
log.symlink_to(unrelated)
try:logs("application")
except ValueError:pass
else:raise AssertionError("unexpected project file accepted")
log.unlink()
other=Path.cwd()/"unrelated"
other.write_text("outside")
log.symlink_to(other)
try:logs("application")
except ValueError:pass
else:raise AssertionError("unrelated log was accepted")
p["kind"]="Static site"
try:logs("application")
except ValueError:pass
else:raise AssertionError("unsupported runtime accepted")
source = "systemd:worker.service"
p["links"][source] = "exclusive"
calls = []
def verify_worker(project, kind, unit):
    assert kind == "systemd" and unit == "worker.service"
    calls.append("verified")
def output(cmd):
    calls.append(cmd)
    if cmd[0] == "journalctl":
        raise subprocess.CalledProcessError(1, cmd)
    return "test event"
assert logs(source) == "test event"
assert calls[0] == "verified" and calls[2] == ["sudo", "-n", *calls[1]]
p["links"][source] = "shared"
try:logs(source)
except ValueError:pass
else:raise AssertionError("shared journal accepted")
assert len(calls) == 3
import hashlib
active=base/"releases"/"demo"
active.mkdir(parents=True)
live=base/"current"
live.symlink_to(active)
p["owner"]="demo"
p["kind"]="Laravel Go"
p["settings"]["current"]=str(active)
def verify_site(*args):pass
(base/"harbor").mkdir()
config=base/"harbor"/(hashlib.sha256(str(base).encode()).hexdigest()[:16]+".conf")
unit="harbor-web-"+"a"*32+"-0"
config.write_text("# "+unit+"\n")
def output(cmd):
    if cmd[0]=="systemctl":
        assert cmd[-1]==unit
        return "User="+owner+"\nWorkingDirectory="+directory
    assert cmd[-1]==unit+".service"
    return "scoped journal"
owner,directory="demo",str(active)
assert web_logs(active,base)=="scoped journal"
for owner,directory in [("other",str(active)),("demo",str(base))]:
    try:web_logs(active,base)
    except ValueError:pass
    else:raise AssertionError("unrelated journal accepted")
`)
}

func TestPlanBoundaries(t *testing.T) {
	spec := models.Plan{ServerID: 1, Name: "Example", Owner: "site", Kind: "Static site", Domain: "site.test", Repo: "git@example.test:demo/site.git", Branch: "main", Root: "/var/www/site/html", Instances: 1, Output: "dist"}
	for _, domain := range []string{"test..example", "test-.example", "foo.-bar.test", strings.Repeat("a", 64) + ".test"} {
		invalid := spec
		invalid.Domain = domain
		if validPlan(invalid) {
			t.Fatal("invalid DNS label accepted")
		}
	}
	if !validPlan(spec) {
		t.Fatal("valid static output rejected")
	}
	for _, bad := range []string{"../shared", "/tmp", "dist;", "dist/../public", "foo\nbar"} {
		spec.Output = bad
		if validPlan(spec) {
			t.Fatalf("unsafe output accepted: %q", bad)
		}
	}
	spec.Output = ""
	spec.Kind = "Laravel Go"
	spec.Scheduler = true
	spec.SQLite = true
	if !validPlan(spec) {
		t.Fatal("valid Go plan rejected")
	}
	project, settings := newProject(spec)
	if settings["health"] != "/up" || settings["migrate"] != "./app migrate --force" || len(project.Links.V) != 2 {
		t.Fatal("Go release settings missing")
	}
}

func TestProjectDiscoveryAndSiteVerification(t *testing.T) {
	defs, _, ok := strings.Cut(scanScript, `collect("health", health)`)
	if !ok {
		t.Fatal("missing scan entry point")
	}
	python(t, defs+"\n"+ownership+`
base=Path.cwd().resolve()
root=base/"project"
release=root/"releases/001"
release.mkdir(parents=True)
(root/"current").symlink_to(release)
(release/"artisan").touch()
(release/"composer.json").write_text('{"require":{"php":"^8.4"}}')
shared=root/"shared/storage"
shared.mkdir(parents=True)
(release/"storage").symlink_to(shared)
web=root/"current/public"
sites=[dict(name="site",domains="demo.test alias.test",root=str(web),state="Enabled")]
results["nginx"]={"items":sites}
row,=projects([])
assert row["root"]==str(root) and row["current"]==str(release)
assert row["storage"]==str(shared) and row["runtime"]=="PHP ^8.4"
assert row["domains"]=="demo.test alias.test"
sites.insert(0,dict(name="old",domains="retired.test",root=str(web),state="Disabled"))
row,=projects([])
assert row["domains"]=="demo.test alias.test" and row["sites"]=="site" and row["name"]=="site"
sites[1]["state"]="Disabled"
row,=projects([])
assert not row["domains"] and not row["sites"] and row["review"]
sites.pop(0)
sites[0]["state"]="Enabled"
git=release/".git"
(git/"refs/heads").mkdir(parents=True)
(git/"HEAD").write_text("ref: refs/heads/main\n")
(git/"packed-refs").write_text("a"*40+" refs/heads/main\n")
assert next(projects([]))["revision"]=="a"*40
(git/"refs/heads/main").write_text("b"*40)
assert next(projects([]))["revision"]=="b"*40
(git/"HEAD").write_text("c"*40)
assert next(projects([]))["revision"]=="c"*40
(git/"HEAD").write_text("ref: refs/heads/../../unrelated")
assert not next(projects([]))["revision"]
sites.append(dict(name="second",domains="second.test",root=str(web),state="Enabled"))
row,=projects([])
assert row["review"]=="Review mapping"
(release/"artisan").unlink()
(release/"go.mod").write_text("module sample\ngo 1.26.0\nrequire go.laravel.com v0.2.0")
row,=projects([])
assert row["type"]=="Laravel Go" and row["runtime"]=="Go 1.26.0"
(release/"go.mod").unlink()
row,=projects([])
assert row["type"]=="Unknown" and row["review"]
(release/"build/nested").mkdir(parents=True)
(release/"build/nested/index.html").touch()
sites[0]["root"]=str(root/"current/build/nested")
row,=projects([])
assert row["root"]==str(root) and row["type"]=="Static site"
for folder in ["sites-available","sites-enabled"]:(base/folder).mkdir()
path=base/"sites-available/site"
path.write_text("server {server_name demo.test alias.test; root "+str(web)+";}")
enabled=base/"sites-enabled/site"
enabled.symlink_to(path)
project=dict(root=str(root),domain="alias.test",links={"nginx:site":"exclusive"})
assert verify_site(project,False,base)
for change in ["shared","unrelated","disabled"]:
    project["links"]["nginx:site"]="shared" if change=="shared" else "exclusive"
    project["domain"]="other.test" if change=="unrelated" else "alias.test"
    if change=="disabled":enabled.unlink()
    try:verify_site(project,False,base)
    except ValueError:pass
    else:raise AssertionError(change)
`)
}

func TestNoFileEditor(t *testing.T) {
	if allowed["environment"] != "" || strings.Contains(management, "def environment(") {
		t.Fatal("unrestricted environment editing enabled")
	}
}

func TestCandidateListenerOwnership(t *testing.T) {
	_, body, found := strings.Cut(runner, "def verify_listener")
	body, _, end := strings.Cut(body, "def verify_candidates")
	if !found || !end {
		t.Fatal("missing candidate listener check")
	}
	python(t, `
import re, subprocess
from pathlib import Path
from unittest.mock import patch
control = lambda *args: None

def verify_listener`+body+`
def accepts(output):
    with patch.object(Path, "read_text", return_value="42\n43\n"), patch.object(
        subprocess, "check_output", side_effect=["/system.slice/web.service", output]
    ):
        try:
            verify_listener("web", 9000)
            return True
        except RuntimeError:
            return False

local = 'LISTEN 0 128 127.0.0.1:9000 0.0.0.0:* users:(("web",pid=43,fd=5))'
assert accepts(local)
assert not accepts("")
assert not accepts(local.replace("127.0.0.1", "0.0.0.0"))
assert not accepts(local.split(" users:")[0])
assert not accepts(local + "\n" + local.replace("pid=43", "pid=45"))
`)
}

func TestDatabaseGrantScope(t *testing.T) {
	_, body, found := strings.Cut(management, "def database():")
	body, _, end := strings.Cut(body, "\ntry:\n")
	if !found || !end {
		t.Fatal("missing database action")
	}
	python(t, mysqlHelper+"\n"+`
import re, secrets, shutil
kind, name, form = "mysql", "test_db", {"account":"worker"}
result = {}
def require(condition, message):
    assert condition, message
def run(*cmd, data):
    statements.append(data)
    if data.startswith("SHOW VARIABLES"):
        return setting
    if data.startswith("SHOW GRANTS"):
        assert "--raw" in cmd
        return statements[-2]
    return ""

def database():`+body+`
for setting, expected in [("", r"test\_db"), ("partial_revokes\tOFF", r"test\_db"), ("partial_revokes\tON", "test_db")]:
    for action in ("create", "grant", "revoke"):
        statements = []
        database()
        grant, = [s for s in statements if s.startswith(("GRANT ", "REVOKE "))]
        assert " ON "+chr(96)+expected+chr(96)+".* " in grant
        if action == "create":
            assert any(s.startswith("CREATE DATABASE "+chr(96)+name+chr(96)) for s in statements)
kind="postgresql"
def run(*cmd,data):
    statements.append(data)
    if data.startswith("SELECT has_database_privilege"):
        return rights
    return ""
for action,rights,warning in [("create","t|t|t",False),("grant","t|t|t",False),("revoke","f|f|f",False),("revoke","t|f|f",True)]:
    result,statements={},[]
    database()
    assert result.get("warning",False)==warning
    assert any("FROM PUBLIC" in sql for sql in statements)==(action=="create")
    assert ("value" in result)==(action=="create")

`)
}

func TestNginxReloadRecovery(t *testing.T) {
	defs, _, found := strings.Cut(management, "def cron():")
	if !found {
		t.Fatal("missing nginx action")
	}
	defs = strings.ReplaceAll(defs, `Path("/etc/nginx/`, `Path.cwd() / Path("nginx/`)
	defs = strings.ReplaceAll(defs, "/var/lib/harbor/nginx-backups", "backups")
	python(t, `
args={"form":{"kind":"nginx","action":"view","name":"demo"},"user":"fixture",
      "project":{"domain":"demo.test","settings":{"scheme":"http"}}}
`+defs+`
def reload_nginx(run):run("systemctl","reload","nginx")
site=Path("nginx/sites-available/demo")
link=Path("nginx/sites-enabled/demo")
site.parent.mkdir(parents=True)
link.parent.mkdir()
site.write_text("server_name demo.test;")
link.symlink_to("../sites-available/demo")
calls=[]
def run(*cmd):
    calls.append(cmd)
    if cmd[0]=="curl":
        return next(health)
    if cmd[0]=="nginx" and conflict:
        link.unlink()
        link.symlink_to("../sites-available/other")
    return ""
nginx()
form["revision"]=result["revision"]
action="reload"
for health,conflict,expected in [
    (iter(["500","200"]),False,"restored and verified"),
    (iter(["500","500"]),False,"recovery could not be verified"),
    (iter([]),True,"changed externally"),
]:
    calls.clear()
    try:nginx()
    except Problem as ex:assert expected in str(ex),str(ex)
    else:raise AssertionError("nginx failure ignored")
    if conflict:
        assert os.readlink(link)=="../sites-available/other" and len(calls)==1
    else:
        assert calls.count(("systemctl","reload","nginx"))==2
        assert link.resolve()==site.resolve()
assert len(list(Path("backups").iterdir()))==3
`)
}

func TestRetirementChecksSchedulesOutsideProjectAccount(t *testing.T) {
	_, body, found := strings.Cut(deleteScript, "def schedule_dependencies")
	body, _, end := strings.Cut(body, "def review():")
	if !found || !end {
		t.Fatal("missing retirement checks")
	}
	python(t, `
from pathlib import Path
def schedule_dependencies`+body+`
base=Path("/var/www/demo/html")
etc=Path("etc")
spool=Path("spool")
spool.mkdir()
(etc/"cron.d").mkdir(parents=True)
def blocked():
    return schedule_dependencies(base,"demo",etc,spool)
(etc/"crontab").write_text("# * * * * * demo ignored\\n* * * * * other /usr/bin/test")
assert not blocked()
job=etc/"cron.d/worker"
job.write_text("@daily demo /usr/bin/test")
assert blocked()
job.write_text("0 1 * * * root cd /var/www/demo/html/current && run")
assert blocked()
job.unlink()
(spool/"other").write_text("@weekly cd /var/www/demo/html && run")
assert blocked()
`)
}

func TestNginxWaitsForOldWorkersToDrain(t *testing.T) {
	python(t, nginxHelper+`
from unittest.mock import patch
from pathlib import Path
generations = iter(["10 11", "10 11 12", "10 11 12", "12"])
calls=[]
def title(path):
    if path.parts[-2] in ("10","11") and len(calls)>1:
        return b"nginx: worker process is shutting down"
    return b"nginx: worker process"
with patch("subprocess.check_output",return_value="1"),patch.object(Path,"read_text",side_effect=generations),patch.object(Path,"read_bytes",title),patch("time.sleep",side_effect=lambda n:calls.append(n)):
    reloads=[]
    reload_nginx(lambda *cmd:reloads.append(cmd))
    assert len(calls)==2 and reloads==[("systemctl","reload","nginx")]
`)
}

func TestRetirementRequiresUnchangedRuntime(t *testing.T) {
	_, body, found := strings.Cut(deleteScript, "def runtime(spec):")
	body, _, end := strings.Cut(body, "def review():")
	if !found || !end {
		t.Fatal("missing retirement runtime")
	}
	python(t, `
import subprocess
from pathlib import Path
from unittest.mock import patch
def runtime(spec):`+body+`
root=Path("/srv/demo")
meta=Path(".")
reply={}
p=dict(owner="demo", domain="demo.test", links={"nginx:demo.test":"exclusive"})
spec=dict(kind="Laravel PHP", tls=False, database=False, scheduler=False, workers=0, php="8.4")
(meta/"pool.sha256").write_text("expected")
cron=""
pool="expected"
def digest(path):
    assert path==Path("/etc/php/8.4/fpm/pool.d/harbor-demo.conf")
    return pool
def read_cron(): return cron
def schedule_dependencies(*args): return False
def refused():
    try: runtime(spec)
    except ValueError: return
    raise AssertionError("unsafe retirement allowed")
with patch("subprocess.check_output", return_value="") as show:
    refused()
    assert "*.service" in show.call_args.args[0]
    show.return_value="Id=nginx.service\nUser=root\nActiveState=active"
    assert runtime(spec)[3]=="php8.4-fpm"
    pool="edited"
    refused()
    pool="expected"
    cron="@daily echo changed\n"
    refused()
    cron=""
    p["links"]["nginx:demo.test"]="shared"
    refused()
    p["links"]["nginx:demo.test"]="exclusive"
    spec["tls"]=True
    refused()
    assert "renewal" in reply["message"]
`)
}

func TestCertificateIssueRequiresClearHTTPBinding(t *testing.T) {
	_, body, found := strings.Cut(management, "def plain_http_site")
	body, _, end := strings.Cut(body, "def cert():")
	if !found || !end {
		t.Fatal("missing certificate binding checks")
	}
	python(t, `
import re
def plain_http_site`+body+`
site="# configuration file /etc/nginx/sites-enabled/test:\nserver { listen 80; server_name first.test second.test; }\n"
tls="# configuration file /etc/nginx/sites-enabled/secure:\nserver { listen 443 ssl; server_name secure.test; ssl_certificate /custom.pem; }\n"
assert plain_http_site(site+tls,"second.test")
assert not plain_http_site(site+tls,"secure.test")
assert not plain_http_site(site+site,"first.test")
assert not plain_http_site(site.replace("listen 80;", "include other.conf;"),"first.test")
assert not plain_http_site(site+"# server_name missing.test;", "missing.test")
assert not plain_http_site(site+tls.replace("secure.test","first.test"),"first.test")
`)
}

func TestOwnerRelease(t *testing.T) {
	s := models.Server{RemoteUser: "demo"}
	p := models.Project{Owner: "demo", Kind: "Static site"}
	p.Settings.V = models.Resource{"current": "/srv/demo/releases/1", "workflow": "static-release"}
	if !ownerRelease(p, s) {
		t.Fatal("owner static release unavailable")
	}
	p.Kind = "Laravel PHP"
	if ownerRelease(p, s) {
		t.Fatal("workflow mismatch")
	}
	p.Settings.V["workflow"] = "php-assets-last"
	if !ownerRelease(p, s) {
		t.Fatal("owner PHP release unavailable")
	}
	p.Links.V = map[string]string{"supervisor:worker": "exclusive"}
	if ownerRelease(p, s) {
		t.Fatal("worker requires administrator")
	}
	p.Links.V = map[string]string{"supervisor:demo:demo_00": "exclusive"}
	if !ownerRelease(p, s) {
		t.Fatal("exclusive Supervisor process unavailable")
	}
	p.Links.V["supervisor:demo:demo_00"] = "shared"
	if ownerRelease(p, s) {
		t.Fatal("shared process accepted")
	}
	p.Links.V = nil
	s.RemoteUser = "other"
	if ownerRelease(p, s) {
		t.Fatal("unrelated account accepted")
	}
}

func TestWeeklyRenewalSchedule(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
now = datetime.datetime(2026,12,13,4,25,tzinfo=datetime.timezone.utc)
assert weekly_check("25 4 * * 0",now).startswith("2026-12-20T04:25")
assert weekly_check("31 4 * * 7",now).startswith("2026-12-13T04:31")
assert not weekly_check("61 4 * * 0",now)
assert not weekly_check("@weekly",now)
evidence=lambda *args: {"checked":"today","password":"private","snapshots":[{"id":"a"*64,"time":"today","paths":["private"]}]}
rows=list(backups())
assert len(rows)==2 and "private" not in str(rows)
`)
}

func TestIndependentMonitorEvidence(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
now=int(time.time())
data=dict(history=[[now,30,20,0]],since=now-168*3600,heartbeat=True,workers=3,schedulers=2,routes=9,incidents=[],failures=[],webhook="private")
evidence=lambda *args: data
rows=list(monitoring())
assert rows[0]["healthyHours"]=="168" and rows[0]["state"]=="Healthy" and "private" not in str(rows)
data["history"][0][3]=1
data["failures"]=["Worker unavailable"]
rows=list(monitoring())
assert rows[0]["state"]=="Degraded" and rows[0]["healthyHours"]=="0" and rows[1]["detail"]=="Worker unavailable"
data["history"][0][0]=now-1000
assert list(monitoring())[0]["state"]=="Stale"
data["history"][0][0]="invalid"
collect("monitoring",monitoring)
assert results["monitoring"]["issue"]
`)
}

func TestProjectGitIdentity(t *testing.T) {
	python(t, ownership+`
import os, pwd
from types import SimpleNamespace
from pathlib import Path
home = Path.cwd().resolve()
pwd.getpwnam = lambda owner: SimpleNamespace(pw_dir=str(home), pw_uid=os.getuid())
p = {"repo":"git@github.com:org/demo.git","owner":"example","settings":{}}
assert git_environment(p) == {}
key = home/".ssh/harbor-demo"
key.parent.mkdir()
key.touch(mode=0o600)
p["settings"]["deployKey"] = key.name
if os.getuid():
    env = git_environment(p)
    for value in (str(key), "IdentityAgent=none", "IdentitiesOnly=yes", "ControlPath=none", "StrictHostKeyChecking=yes"):
        assert value in env["GIT_SSH_COMMAND"]
    assert env["GIT_CONFIG_GLOBAL"] == "/dev/null"
def rejected():
    try: git_environment(p)
    except (ValueError, OSError): return
    raise AssertionError()
for name in ("../id_rsa","harbor-demo;echo","harbor-missing"):
    p["settings"]["deployKey"] = name
    rejected()
p["settings"]["deployKey"] = key.name
key.chmod(0o644)
rejected()
key.rename(home/"actual")
key.symlink_to(home/"actual")
rejected()
`)
}

func TestCatalogPermissionReasons(t *testing.T) {
	python(t, catalogReaders+`
def check(reason, expected):
    def deny():
        raise subprocess.CalledProcessError(1, ["sudo"], stderr=reason)
    collect("mysql", deny)
    assert results["mysql"]["issue"] == expected
check("sudo: a password is required", "Requires sudo")
check("sudo: interactive authentication is required", "Requires sudo")
check("user is not allowed to execute", "Command unavailable or access denied")
check("Access denied for user", "Database authentication denied")
def empty(*args):
    raise subprocess.CalledProcessError(1, args, stderr="no crontab for root")
run=empty
collect("rootCron",lambda: crons(root=True,elevated=True))
assert results["rootCron"] == {"items":[]}
`)
}

func TestCatalogMergeIsScoped(t *testing.T) {
	data := map[string]report{
		"mysql": {Issue: requiresSudo}, "postgresql": {Items: []models.Resource{}},
		"rootCron": {Issue: requiresSudo}, "health": {Issue: "Old"},
		"diagnostics": {Items: []models.Resource{{"name": "mysql", "state": "Requires sudo"}, {"name": "postgresql", "state": "Unused"}, {"name": "Root crontab", "state": "Requires sudo"}}},
	}
	mergeCatalogs(data, map[string]report{"health": {}, "mysql": {Issue: "Database authentication denied"}, "postgresql": {Issue: "wrong"}, "rootCron": {Items: []models.Resource{}}})
	rows := data["diagnostics"].Items
	if data["health"].Issue != "Old" || rows[0]["state"] != "Inaccessible" || rows[1]["state"] != "Unused" || rows[2]["state"] != "Healthy" || data["postgresql"].Issue != "" {
		t.Fatal(data)
	}
	data["mysql"] = report{Issue: requiresSudo}
	mergeCatalogs(data, nil)
	if data["mysql"].Issue == "" {
		t.Fatal("missing response overwrote verified inventory")
	}
}

func TestBackgroundHelperDiagnostics(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
from unittest.mock import patch
for code, stderr, state in [
    (0, "", "Healthy"),
    (1, "sudo: a password is required", "Interactive only"),
    (1, "sudo: interactive authentication is required", "Interactive only"),
    (1, "not allowed to run python", "Inaccessible"),
]:
    with patch.object(subprocess, "run", return_value=subprocess.CompletedProcess([],code,"",stderr)) as probe:
        row=background_helper()
        assert row["state"] == state
        assert probe.call_args.args[0][:2]==["sudo","-n"]
        assert bool(row.get("remedy")) == (state=="Inaccessible")
with patch.object(subprocess, "run", side_effect=subprocess.TimeoutExpired("sudo",5)):
    assert background_helper()["state"]=="Inaccessible"
`)
}

func TestRetainedSharedReleaseInventory(t *testing.T) {
	defs, _, _ := strings.Cut(scanScript, `collect("health", health)`)
	python(t, defs+`
root=Path.cwd()/"harbor"
legacy=Path.cwd()/"legacy"
(legacy/"storage").mkdir(parents=True)
(legacy/".env").touch()
(root/"shared").mkdir(parents=True)
for name in ("storage",".env"):
    (root/"shared"/name).symlink_to(legacy/name)
for name in ("live","prior"):
    release=root/"releases"/name
    release.mkdir(parents=True)
    for link in ("storage",".env"):
        (release/link).symlink_to(root/"shared"/link)
live=root/"current"
live.symlink_to(root/"releases/live")
assert shared_releases(root,live)==""
assert shared_releases(root,live,retained=True)=="prior"
(root/"releases/prior/.env").unlink()
(root/"releases/prior/.env").touch()
assert shared_releases(root,live,retained=True)==""
`)
}

func TestCertificateEnrollment(t *testing.T) {
	for _, script := range []string{runner, provisionScript} {
		if !strings.Contains(script, "enroll_certificate(domain, renewal_hook)") {
			t.Fatal("TLS path missing enrollment")
		}
	}
	script := strings.NewReplacer("/etc/", "etc/", "/var/lib/", "var/lib/", "path.resolve() != path", "path.resolve() != path.absolute()", "path.stat().st_uid != 0", "path.stat().st_uid != os.getuid()").Replace(ops.Enrollment)
	python(t, script+`
from pathlib import Path
import json, hashlib, subprocess
from unittest.mock import patch
name = "invoice.test"
cert = Path("etc/letsencrypt/live") / name
cert.mkdir(parents=True)
(cert/"cert.pem").write_text("-----BEGIN CERTIFICATE-----\nYQ==\n-----END CERTIFICATE-----\n")
registry = Path("etc/harbor/renewals.json")
registry.parent.mkdir()
conf = Path("etc/letsencrypt/renewal/invoice.test.conf")
conf.parent.mkdir()
conf.touch()
other = {"other.test":["other.test"]}
registry.write_text(json.dumps(other))
status = Path("var/lib/harbor-status")
def hook(cmd, env=None, **kw):
    if cmd[0] == "certbot":
        assert "--dry-run" in cmd and "--no-directory-hooks" in cmd and cmd[3] == name
        return
    assert env["RENEWED_DOMAINS"] == name and env["RENEWED_LINEAGE"] == str(cert)
    assert json.loads(registry.read_text()) == dict(other, **{name:[name]})
    (status/"tls-invoice.test.json").write_text(json.dumps({"fingerprint":hashlib.sha256(b"a").hexdigest()}))
    (status/"leaf-invoice.test.pem").write_bytes((cert/"cert.pem").read_bytes())
def rejected():
    before = registry.read_bytes()
    try:
        enroll_certificate(name, "hook")
    except (ValueError, subprocess.CalledProcessError):
        assert registry.read_bytes() == before
        return
    raise AssertionError("unexpected enrollment")
with patch("subprocess.check_output", return_value="SAN\n DNS:invoice.test") as names, patch("subprocess.run") as run:
    run.side_effect = subprocess.CalledProcessError(1, ["hook"])
    rejected()
    assert run.call_count == 1
    run.side_effect = hook
    enroll_certificate(name)
    enroll_certificate(name)
    assert run.call_count == 3
    assert json.loads((status/"tls-invoice.test.json").read_text())["simulation"]
    names.return_value += ", DNS:other.test"
    rejected()
    names.return_value = "SAN\n DNS:invoice.test"
    registry.write_text(json.dumps({name:[name, "alias.test"]}))
    rejected()
    registry.unlink()
    other.clear()
    enroll_certificate(name)
    assert run.call_count == 5
    enroll_certificate(name, retest=True)
    assert run.call_count == 6
    registry.rename("real")
    registry.symlink_to(Path("real").absolute())
    rejected()
`)
}

func TestRetirementKeepsOtherCertificatesAndMonitoring(t *testing.T) {
	_, body, found := strings.Cut(deleteScript, "def review_registries")
	body, _, end := strings.Cut(body, "def replace_config")
	if !found || !end {
		t.Fatal("missing registry review")
	}
	python(t, `
import json, re, subprocess
from pathlib import Path
from unittest.mock import patch
def review_registries`+body+`
domain = "app.test"
p = {"domain":domain}
spec = {"tls":True}
reply = {}
unit = "harbor-app-worker-0.service"
def digest(path): return "pinned"
def raw(path):
    if path.name == "renewals.json":
        return json.dumps(registry).encode()
    return json.dumps(config).encode()
config = dict(mode="local", services=[unit,"nginx.service"], renewals=[domain,"other.test"],
              routes={"https://app.test/":200, "https://app.test.other.test/":302})
registry = {domain:[domain],"other.test":["other.test"]}
with patch.object(Path,"exists",return_value=True), patch.object(Path,"resolve",lambda self:self), \
     patch.object(Path,"read_bytes",raw), patch.object(Path,"read_text",return_value="cert = /etc/letsencrypt/live/app.test/cert.pem"), \
     patch.object(subprocess,"check_output",return_value="names\nDNS:app.test") as names:
    files = {}
    updates = review_registries(spec,files,[unit])
    assert updates[Path("/etc/harbor/renewals.json")] == ("pinned",{"other.test":["other.test"]})
    assert updates[Path("/etc/harbor/continuity.json")][1] == dict(mode="local",services=["nginx.service"],
        renewals=["other.test"],routes={"https://app.test.other.test/":302})
    assert Path("/etc/letsencrypt/renewal/app.test.conf") in files
    def blocked():
        try: review_registries(spec,{},[unit])
        except ValueError: return
        raise AssertionError("unsafe retirement")
    registry["other.test"].append(domain)
    blocked()
    registry["other.test"].pop()
    names.return_value = "names\nDNS:app.test, DNS:other.test"
    blocked()
    names.return_value = "names\nDNS:app.test"
    config.update(observationEnabled=True,renewals=[domain])
    blocked()
`)
}
