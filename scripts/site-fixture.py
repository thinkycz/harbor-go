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
args = dict(phase="prepare", token=token, spec=spec)
result = execute(setup, args)
assert result["ok"], result["message"]
home = Path("/home", owner)


def user(*cmd):
    return run("runuser", "-u", owner, "--", *cmd, cwd=home)


ssh = home / ".ssh"
(ssh / "authorized_keys").write_text(
    'restrict,command="git-upload-pack group/team/site.git" ' + result["publicKey"] + "\n"
)
(ssh / "known_hosts").write_text("localhost " + Path("/etc/ssh/ssh_host_ed25519_key.pub").read_text())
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
    cfg["migrate"] = ""
commit("second")
deploy()
deploy(fail=True)
deploy(first)
print("Nested SSH Git, PHP, MySQL, managed services, redeploy, failed build and rollback OK")
delete = delete.replace(
    "except Exception:\n    pass\nprint(json.dumps(reply))",
    "except Exception:\n    raise\nprint(json.dumps(reply))",
)
preview = execute(delete, dict(project=project, form=dict(action="preview")))
assert preview.get("revision"), preview["message"]
result = execute(
    delete, dict(project=project, form=dict(action="delete", confirm=owner, revision=preview["revision"]))
)
assert result["ok"], result["message"]
print("Retirement OK")
