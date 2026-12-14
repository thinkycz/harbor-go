"""Executed inside the mountless test-server-setup.py guest."""

import json, os, secrets, subprocess, tempfile
from pathlib import Path

if "setup" not in globals() or os.geteuid() != 0:
    raise SystemExit("Run via the disposable guest harness")
os.chdir("/")


def run(*cmd, data=None, cwd="/"):
    return subprocess.run(
        cmd, input=data, stdout=subprocess.PIPE, text=True, check=True, cwd=cwd
    ).stdout.strip()


def execute(program, args):
    return json.loads(run("python3", "-IB", "-", data="args=" + repr(args) + "\n" + program))


token = secrets.token_hex(16)
owner = "demo" + token[:6]
root = Path("/var/www", owner, "html")
php = run("php", "-r", "echo PHP_MAJOR_VERSION.'.'.PHP_MINOR_VERSION;")
node = "24" if php == "8.4" else "22"
domain = owner + ".test"
spec = dict(
    name=owner,
    owner=owner,
    root=str(root),
    domain=domain,
    kind="Laravel PHP",
    branch="main",
    repo=owner + "@localhost:group/team/site.git",
    tls=False,
    php=php,
    workers=0,
    scheduler=False,
    database=True,
    instances=1,
    static=False,
    environment="development",
    mailpit=True,
    meilisearch=True,
    node=node,
    packageManager="npm",
)
laravel = Path("/opt/larafixture/artisan").is_file()
if laravel:
    spec.update(workers=1, scheduler=True)
pin="localhost " + " ".join(Path("/etc/ssh/ssh_host_ed25519_key.pub").read_text().split()[:2])
args = dict(phase="prepare", token=token, spec=spec, gitHost=pin)
result = execute(setup, args)
assert result["ok"], result["message"]
home = Path("/home", owner)


def user(*cmd):
    return run("runuser", "-u", owner, "--", *cmd, cwd=home)


ssh = home / ".ssh"
(ssh / "authorized_keys").write_text(
    'restrict,command="git-upload-pack group/team/site.git" ' + result["publicKey"] + "\n"
)
assert (ssh / "known_hosts").read_text().strip()==pin
user("mkdir", "-p", "group/team/site.git/public")


def git(*cmd):
    return user(
        "git",
        "-C",
        "group/team/site.git",
        "-c",
        "user.name=Harbor",
        "-c",
        "user.email=test@example.invalid",
        *cmd,
    )


git("init", "-q", "-b", "main")
if laravel:
    user("cp", "-r", "/opt/larafixture/.", "group/team/site.git")


def commit(value):
    if laravel:
        user("sh", "-c", "echo " + value + " > group/team/site.git/version.txt")
        git("add", ".")
        git("commit", "-qm", value)
        return
    user("sh", "-c", "echo " + value + " > group/team/site.git/public/index.php")
    user("sh", "-c", "echo '{}' > group/team/site.git/package.json")
    git("add", ".")
    git("commit", "-qm", value)


commit("first")
args.update(phase="finish", revision=git("rev-parse", "HEAD"))
result = execute(setup, args)
assert result["ok"], result["message"]
cfg = dict(
    php=php,
    environment="development",
    node=node,
    packageManager="npm",
    health="/",
    scheme="http",
    provision=token,
    build="node -v",
)
links = {
    k: "exclusive"
    for k in (
        "nginx:" + domain,
        "mysql:" + owner,
        "managed:harbor-" + owner + "-mailpit.service",
        "managed:harbor-" + owner + "-meilisearch.service",
    )
}
if laravel:
    import hashlib

    cfg.update(
        scheduler="yes",
        health="/",
        migrate="php" + php + " artisan migrate --force",
        build="php"
        + php
        + " /usr/bin/composer install --no-dev --no-interaction --prefer-dist --optimize-autoloader\nnpm ci\nnpm run build\nphp"
        + php
        + " artisan optimize\nphp"
        + php
        + " artisan storage:link",
    )
    links["systemd:harbor-" + owner + "-worker-0.service"] = "exclusive"
    cron = "* * * * * cd " + str(root) + "/current && php" + php + " artisan schedule:run"
    links["projectCron:" + owner + ":" + hashlib.sha256(cron.encode()).hexdigest()[:16]] = "exclusive"
project = dict(spec, settings=cfg, links=links)


def deploy(rollback="", fail=False):
    with tempfile.TemporaryDirectory() as job:
        folder = Path(job)
        (folder / "input.json").write_text(
            json.dumps(
                dict(
                    token=secrets.token_hex(16),
                    project=project,
                    settings=dict(cfg, build="exit 9" if fail else cfg["build"]),
                    rollback=rollback,
                )
            )
        )
        run("python3", "-IB", "-", cwd=job, data=runner)
        res = json.loads((folder / "result.json").read_text())
        assert res["status"] == ("failed" if fail else "success"), res["summary"]
        if not fail:
            cfg["current"] = res["candidate"]
        assert str((root / "current").resolve()) == cfg["current"]


deploy()
first = cfg["current"]
if laravel:
    user(
        "sh",
        "-c",
        "cd "
        + first
        + " && php -r "
        + """'require "vendor/autoload.php"; $app=require "bootstrap/app.php"; $app->make(Illuminate\\Contracts\\Console\\Kernel::class)->bootstrap(); if(!app()->environment("development") || config("app.debug")) exit(1); Illuminate\\Support\\Facades\\Mail::raw("Testing",fn($m)=>$m->to("test@example.invalid")->subject("Smoke"));'""",
    )
    print("Laravel deployment and email delivery OK")
    import time

    run("mysql", owner, "-e", "INSERT INTO users(name,email,password) VALUES ('Fixture', 'test@example.invalid', 'disabled')")
    helpers = {}
    exec(addons, helpers)
    def service(name, action):
        return helpers["service_action"](dict(name=name, action=action, token=token, owner=owner, domain=domain,
                                            model=r"App\Models\User", current=cfg["current"]))

    assert service("mailpit", "status")["count"] == 1
    service("meilisearch", "reindex")
    meta = Path("/var/lib/harbor/projects", token)
    info = json.loads((meta / "meilisearch.json").read_text())
    info["app"] = (meta / "application.key").read_text()
    def verify_index():
        for _ in range(40):
            if service("meilisearch", "status")["count"]:
                found = helpers["api"](info, "/indexes/users/search", "POST", {"q":"Fixture"}, app=True)
                if found["hits"]:
                    assert found["hits"][0]["name"] == "Fixture"
                    return
            time.sleep(0.25)
        raise AssertionError("Search index did not receive the fixture")
    verify_index()
    print("Laravel Scout import and authenticated search OK")
    cfg["migrate"] = ""
commit("second")
deploy()
deploy(fail=True)
deploy(first)
if laravel:
    verify_index()
    assert service("mailpit","status")["count"] == 1
    assert service("mailpit","clear")["count"] == 0
    print("Search and captured email survived rollback")
print("Nested SSH Git, PHP, MySQL, managed services, redeploy, failed build and rollback OK")
delete = delete.replace(
    "except Exception:\n    pass\nprint(json.dumps(reply))",
    "except Exception:\n    raise\nprint(json.dumps(reply))",
)


def retire():
    preview = execute(delete, dict(project=project, form=dict(action="preview")))
    assert preview.get("revision"), preview["message"]
    result = execute(
        delete, dict(project=project, form=dict(action="delete", confirm=owner, revision=preview["revision"]))
    )
    assert result["ok"], result["message"]
    print("Retirement OK")


def check_isolation(other):
    assert owner != other["owner"] and token != other["token"]
    assert root != other["root"] and info["port"] != other["info"]["port"]
    assert info["app"] != other["info"]["app"]
    query = r"""require "vendor/autoload.php";
    $app = require "bootstrap/app.php";
    $app->make(Illuminate\Contracts\Console\Kernel::class)->bootstrap();
    $db = $app->make("db")->connection();
    if ($db->getDatabaseName() !== $argv[1] || count($db->select("select id from users")) !== 1) exit(1);
    try { $db->select("select id from " . $argv[2] . ".users"); }
    catch (Illuminate\Database\QueryException $e) { exit(in_array($e->errorInfo[1], [1044, 1142]) ? 0 : 1); }
    exit(2);"""
    run("runuser", "-u", owner, "--", "php"+php, "-r", query, owner, other["owner"], cwd=first)


if not globals().get("paired"):
    retire()
