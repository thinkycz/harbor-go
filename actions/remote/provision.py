"""Prepare and resume a project on a host that already has the requested stack."""

import base64
import fcntl
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import secrets
import shutil
import socket
from contextlib import ExitStack
import subprocess
import tempfile

spec = args["spec"]
owner = spec["owner"]
root = Path(spec["root"])
domain = spec["domain"]
kind = spec["kind"]
phase = args["phase"]
token = args["token"]
site = Path("/etc/nginx/sites-available") / domain
enabled = Path("/etc/nginx/sites-enabled") / domain
proxy = kind == "Laravel Go" or (kind == "Next.js" and not spec["static"])
site_id = hashlib.sha256(str(root).encode()).hexdigest()[:16]
metadata = Path("/var/lib/harbor/projects") / token
completed = []
reply = {"completed": completed, "ok": False, "message": "Preparation failed. Check dependencies and permissions."}
os.environ.update(PATH="/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C")


class Problem(Exception):
    pass


def require(test, reason):
    if not test:
        raise Problem(reason)


def run(*cmd, data=None, timeout=40):
    return subprocess.run(
        cmd, check=True, input=data, capture_output=True, text=True, timeout=timeout
    ).stdout.strip()


def as_user(*cmd, data=None):
    return run(
        "runuser",
        "-u",
        owner,
        "--",
        "env",
        "GIT_TERMINAL_PROMPT=0",
        "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no",
        *cmd,
        data=data
    )


def write_once(path, text):
    if path.exists():
        require(not path.is_symlink() and path.read_text() == text, "Configuration conflict: " + path.name)
        return
    with path.open("x") as file:
        file.write(text)


def check_ports():
    for port in ([80, 443] if spec["tls"] else [80]):
        listeners = run("ss", "-H", "-ltnp", "sport", "=", ":" + str(port))
        for line in listeners.splitlines():
            owners = re.findall(r'\("([^"]+)",pid=', line)
            require(owners and set(owners) == {"nginx"}, "Check the service using port " + str(port) + ".")
    if proxy:
        try:
            with ExitStack() as stack:
                for _ in range(spec["instances"]):
                    sock = stack.enter_context(socket.socket())
                    sock.bind(("127.0.0.1", 0))
        except OSError:
            raise Problem("Insufficient loopback ports for the requested instances.")


def validate():
    require(os.geteuid() == 0, "Provisioning requires administrative access.")
    required = ["ss", "git", "ssh-keygen", "systemd-run", "nginx", "curl", "setpriv"]
    if proxy:
        require(Path("/sys/fs/cgroup/cgroup.controllers").is_file(), "Proxy deployments require cgroup v2.")
    if kind == "Laravel PHP":
        required += ["php" + spec["php"], "composer", "unzip"]
        require(shutil.which("php" + spec["php"]), "Selected PHP version unavailable.")
        extensions = set(run("php" + spec["php"], "-m").splitlines())
        require(
            {"mbstring", "dom", "xml", "pdo_mysql" if spec["database"] else "pdo_sqlite"} <= extensions,
            "Check PHP XML, mbstring and the database driver.",
        )
        require(
            Path("/run/php/php" + spec["php"] + "-fpm.sock").is_socket(), "Selected PHP-FPM socket missing."
        )
    if spec.get("profile"):
        required += ["redis-server", "openssl"]
        needed = {"gd", "mbstring", "dom", "pdo_mysql", "zip", "redis"}
        require(needed | {"pcntl"} <= extensions, "Check PHP CLI modules including PCNTL, GD, ZIP and Redis.")
        fpm = run("/usr/sbin/php-fpm" + spec["php"], "-m").splitlines()
        require(needed <= set(fpm), "Check the selected PHP-FPM extensions.")
        require(run("systemctl", "is-active", "php"+spec["php"]+"-fpm") == "active", "Start PHP-FPM.")
        require(re.match(r"^8\.", run("mysql", "-NBe", "SELECT VERSION()")), "MySQL 8 is required.")
        require("Composer version 2." in run("php"+spec["php"], shutil.which("composer"), "--no-plugins", "--no-scripts", "--version"), "Install Composer 2.")
    if kind == "Laravel Go":
        if spec.get("goVersion")=="1.27.5":
            require(Path("/opt/go1.27.5/bin/go").is_file(),"Install Go 1.27.5 in Software.")
        else:
            required += ["go"]
    if kind == "Next.js" or spec.get("node") or spec.get("packageManager"):
        node=spec.get("node","")
        if node:
            require(re.fullmatch("[1-9][0-9]",node),"Check Node.js major version.")
            os.environ["PATH"]="/opt/harbor/node-"+node+"/bin:"+os.environ["PATH"]
            require(shutil.which("node") and run("node","-v").startswith("v"+node+"."),"Install Node.js "+node+" in Software.")
        manager=spec.get("packageManager") or "npm"
        if manager in ("pnpm","yarn"):
            folder="yarn-modern" if spec.get("modernYarn") else manager
            os.environ["PATH"]="/opt/harbor/"+folder+"/bin:"+os.environ["PATH"]
        required += ["node",manager]
        if spec.get("profile"):
            require(tuple(map(int, run("node","-v").lstrip("v").split("."))) >= (22,12,0), "Node 22.12 or later required.")
    if spec["tls"]:
        required += ["certbot"]
        require(
            not (Path("/etc/letsencrypt/live") / domain).exists() or (metadata / "tls").exists(),
            "Existing certificate needs review.",
        )
        run("getent", "hosts", domain)
        require(
            run("systemctl", "is-active", "certbot.timer") == "active", "Check automatic certificate renewal."
        )
    if spec["scheduler"]:
        required += ["crontab"]
    if spec["database"]:
        required += ["mysql" if shutil.which("mysql") else "mariadb"]
    missing = [tool for tool in required if not shutil.which(tool)]
    require(not missing, "Missing tools: " + ", ".join(missing))
    check_ports()
    require(
        root.resolve() == root
        and root.is_relative_to(Path("/var/www") / owner)
        and root != Path("/var/www") / owner,
        "Choose a path under /var/www/" + owner + "/",
    )
    require(Path("/etc/nginx/sites-enabled").is_dir(), "nginx sites directory missing.")
    if not metadata.exists():
        try:
            pwd.getpwnam(owner)
        except KeyError:
            pass
        else:
            raise Problem("Linux account already exists.")
        require(
            not any(
                os.path.lexists(x)
                for x in [root, Path("/var/www") / owner, Path("/home") / owner, site, enabled]
            ),
            "Path, home or site already exists.",
        )
        config = run("nginx", "-T")
        require(
            not any(domain in names.split() for names in re.findall(r"server_name\s+([^;]+);", config)),
            "Domain already configured.",
        )
        if spec["database"]:
            require(
                not run(
                    required[-1],
                    "-NBe",
                    "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='" + owner + "'",
                ),
                "Database already exists.",
            )
    else:
        saved = json.loads((metadata / "plan.json").read_text())
        if saved != spec:
            require(phase == "finish" and spec.get("profile") == "laravel-production-v1"
                    and spec.get("mailpit") is True and saved.get("mailpit", False) is False
                    and dict(saved, mailpit=True) == spec
                    and not any(os.path.lexists(x) for x in (metadata / "environment", metadata / "preview.curl",
                                                            root / "shared/.env", root / "current", site, enabled)),
                    "The original plan changed.")
    reply["message"] = "Dependencies and paths checked."


def prepare():
    if not metadata.exists():
        metadata.mkdir(mode=0o700, parents=True)
        write_once(metadata / "plan.json", json.dumps(spec))
    if not (metadata / "account").exists():
        marker = "Harbor-" + token
        try:
            created = pwd.getpwnam(owner)
        except KeyError:
            require(not os.path.lexists(Path("/home") / owner), "Review existing home directory.")
            # Site accounts never need subordinate ID ranges for rootless containers.
            run("useradd", "--system", "--user-group","--create-home", "--comment", marker, "--shell", "/bin/bash", owner)
            created = pwd.getpwnam(owner)
        require(
            created.pw_gecos == marker and created.pw_dir == "/home/" + owner
            and Path(created.pw_dir).owner() == owner and not Path(created.pw_dir).is_symlink(),
            "Account creation interrupted. Verify identity before resuming.",
        )
        write_once(metadata / "account", str(created.pw_uid))
    account = pwd.getpwnam(owner)
    require(
        account.pw_uid > 0 and str(account.pw_uid) == (metadata / "account").read_text(),
        "Account identity changed.",
    )
    completed.append("Linux account verified")
    if not root.exists():
        root.mkdir(parents=True)
        os.chown(root, account.pw_uid, account.pw_gid)
    require(root.owner() == owner, "Review path ownership.")
    completed.append("Project directory verified")
    home = Path(account.pw_dir)
    key = home / ".ssh/id_ed25519"
    as_user("mkdir", "-p", "-m", "700", str(key.parent))
    pin = args.get("gitHost")
    if pin:
        host = spec["repo"].split("@", 1)[1].split(":", 1)[0]
        require(re.fullmatch(r"[a-z0-9.-]+", host) and
                re.fullmatch(re.escape(host) + r" ssh-ed25519 [A-Za-z0-9+/]{68}", pin),
                "Check the reviewed Git host key.")
        known = key.parent / "known_hosts"
        try:
            as_user("python3", "-IB", "-c",
                    "import sys; f=open(sys.argv[1],'x'); f.write(sys.stdin.read()); f.close()",
                    str(known), data=pin+"\n")
        except subprocess.CalledProcessError:
            require(as_user("cat", str(known)) == pin, "Existing Git host key differs. Review it before continuing.")
        completed.append("Git host key verified")
    if not key.exists():
        require(not (metadata / "key").exists(), "Restore the original key before continuing.")
        as_user("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "harbor-" + owner, "-f", str(key))
    public = as_user("cat", str(key) + ".pub")
    require(re.fullmatch(r"ssh-ed25519 [A-Za-z0-9+/=]+ harbor-[a-z0-9_]+", public), "Invalid public key.")
    write_once(metadata / "key", public)
    completed.append("Deploy key verified")
    reply.update(
        publicKey=public, message="Register this deploy key with read access, then verify the branch."
    )


def setup():
    require((metadata / "key").is_file(), "Prepare the deploy key first.")
    account = pwd.getpwnam(owner)
    require(
        account.pw_uid > 0
        and str(account.pw_uid) == (metadata / "account").read_text()
        and root.owner() == owner,
        "Account identity changed.",
    )
    public = as_user("cat", str(Path(account.pw_dir) / ".ssh/id_ed25519.pub"))
    require(public == (metadata / "key").read_text(), "Deploy key changed. Review access before resuming.")
    try:
        published=as_user("git", "ls-remote", "--heads", "--exit-code", spec["repo"], "refs/heads/" + spec["branch"])
        require(not args.get("revision") or published.split()[0]==args["revision"],"Branch changed. Review the current commit.")
    except subprocess.SubprocessError:
        raise Problem("Check repository access, branch and the verified Git host key for this user.")
    completed.append("Repository and branch verified")
    as_user("mkdir", "-p", str(root / "releases"), str(root / "shared"))
    completed.append("Release and shared directories ready")
    service_env=""
    preview = ""
    if spec.get("profile"):
        if spec.get("mailpit"):
            extra = mailpit_defaults(spec, args.get("backup", ""))
            plan = metadata / "plan.json"
            if json.loads(plan.read_text()) != spec:
                write_once(metadata / "plan.before-mailpit.json", plan.read_text())
                with tempfile.NamedTemporaryFile("w", dir=metadata, delete=False) as updated:
                    json.dump(spec, updated)
                os.replace(updated.name, plan)
        else:
            extra = production_values(args["values"], spec.get("invoiceBackup"))
        if (metadata / "preview.curl").exists():
            require(json.loads((metadata / "preview.curl").read_text().split("=",1)[1]) == "preview:"+args["preview"],
                    "Resume with the original preview password.")
        preview = setup_preview(metadata, owner, args["preview"], run, write_once)
        service_env = dedicated_redis(metadata, owner, run, write_once)
        redis_unit = "harbor-" + owner + "-redis.service"
        write_once(metadata / (redis_unit + ".sha256"), hashlib.sha256((Path("/etc/systemd/system") / redis_unit).read_bytes()).hexdigest())
        service_env += ("MAIL_DRIVER=smtp\nMAIL_MAILER=smtp\nQUEUE_DRIVER=redis\nQUEUE_CONNECTION=redis\n"
                        "CACHE_STORE=redis\nSESSION_DRIVER=redis\nREDIS_QUEUE_RETRY_AFTER=360\nDB_PORT=3306\n" + extra)
        bindir = Path("/opt/harbor/sites") / owner / "bin"
        bindir.mkdir(parents=True, exist_ok=True)
        for directory in (bindir, *bindir.parents):
            require(not directory.is_symlink() and directory.stat().st_uid == 0 and not directory.stat().st_mode & 0o022,
                    "Check ownership of the PHP runtime directory.")
        php = bindir / "php"
        if not php.is_symlink():
            php.symlink_to("/usr/bin/php"+spec["php"])
        require(php.resolve() == Path("/usr/bin/php"+spec["php"]), "PHP binding changed.")
        completed.append("Private preview and dedicated persistent Redis prepared")
    if spec.get("mailpit") or spec.get("meilisearch"):
        install_lock=open("/run/harbor-install.lock","a")
        fcntl.flock(install_lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    for name in ("mailpit","meilisearch"):
        if spec.get(name):
            require(kind == "Laravel PHP" and (spec.get("environment") in ("development", "staging") or
                    (name == "mailpit" and preview and spec.get("profile") == "laravel-production-v1")), "Check site environment.")
            addon_env = install_service(metadata,owner,name)
            if name == "mailpit" and preview:
                addon_env = addon_env.removeprefix("MAIL_MAILER=smtp\n")
            service_env += addon_env
            completed.append(name+" verified")
    if kind.startswith("Laravel"):
        for sub in ["app/public", "framework/cache/data", "framework/sessions", "framework/views", "logs"]:
            as_user("mkdir", "-p", str(root / "shared/storage" / sub))
        if not (metadata / "environment").exists():
            require(not os.path.lexists(root / "shared/.env"), "Existing environment requires manual review.")
            env = (
                "APP_ENV=" + (spec.get("environment") or "production") + "\nAPP_DEBUG=false\nAPP_KEY=base64:"
                + base64.b64encode(secrets.token_bytes(32)).decode()
                + "\nAPP_URL="
                + ("https" if spec["tls"] else "http")
                + "://"
                + domain
                + "\n"
            )
            env += service_env
            if spec.get("sqlite"):
                env += "DATABASE_URL=sqlite:storage/database.sqlite\n"
            if kind == "Laravel PHP" and not spec["database"]:
                db = root / "shared/storage/database.sqlite"
                as_user("touch", str(db))
                env += "DB_CONNECTION=sqlite\nDB_DATABASE=" + str(db) + "\n"
            if spec["database"]:
                client = shutil.which("mysql") or "mariadb"
                scope = mysql_scope(owner, lambda query: run(client, "-NBe", query))
                secret = secrets.token_hex(24)
                sql = (
                    "CREATE USER '"
                    + owner
                    + "'@'localhost' IDENTIFIED BY '"
                    + secret
                    + "'; CREATE DATABASE `"
                    + owner
                    + "`; GRANT ALL PRIVILEGES ON "
                    + scope
                    + ".* TO '"
                    + owner
                    + "'@'localhost';"
                )
                run(client, data=sql)
                completed.append("MySQL database and user created")
                env += (
                    "DB_CONNECTION=mysql\nDB_HOST=localhost\nDB_DATABASE="
                    + owner
                    + "\nDB_USERNAME="
                    + owner
                    + "\nDB_PASSWORD="
                    + secret
                    + "\n"
                )
            as_user("sh", "-c", 'umask 077; set -C; cat > "$1"', "sh", str(root / "shared/.env"), data=env)
            write_once(metadata / "environment", "ready")
        elif spec.get("profile"):
            saved = as_user("cat", str(root / "shared/.env"))
            require(all(line in saved.splitlines() for line in service_env.splitlines()), "Resume with the original private configuration.")
        completed.append("Shared environment ready")
    settings = ""
    if proxy:
        upstream = Path("/etc/nginx/harbor") / (site_id + ".conf")
        upstream.parent.mkdir(exist_ok=True)
        write_once(upstream, "server 127.0.0.1:1 down;\n")
        settings = "upstream harbor_" + site_id + " { include " + str(upstream) + "; }\n"
        location = (
            "location / { proxy_pass http://harbor_"
            + site_id
            + "; proxy_set_header Host $host; proxy_set_header X-Forwarded-Proto $scheme; }"
        )
    elif kind == "Laravel PHP":
        location = (
            "location / { try_files $uri $uri/ /index.php?$query_string; }\nlocation ~ ^/index\\.php$ { include fastcgi_params; fastcgi_param SCRIPT_FILENAME $realpath_root/index.php; fastcgi_pass unix:/run/php/harbor-"
            + owner
            + ".sock; }\nlocation ~ \\.php$ { return 404; }"
        )
        pool = Path("/etc/php") / spec["php"] / "fpm/pool.d" / ("harbor-" + owner + ".conf")
        write_once(
            pool,
            "[harbor-"
            + owner
            + "]\nuser="
            + owner
            + "\ngroup="
            + owner
            + "\nlisten=/run/php/harbor-"
            + owner
            + ".sock\nlisten.owner=www-data\nlisten.group=www-data\npm=ondemand\npm.max_children=5\n",
        )
        write_once(metadata / "pool.sha256", hashlib.sha256(pool.read_bytes()).hexdigest())
        run("systemctl", "reload", "php" + spec["php"] + "-fpm")
        completed.append("PHP-FPM pool reloaded")
    else:
        location = "location / { try_files $uri $uri/ /index.html; }"
    suffix = "/public" if kind == "Laravel PHP" else "/out" if kind == "Next.js" and spec["static"] else ""
    if kind == "Static site" and spec.get("output"):
        suffix = "/" + spec["output"]
    config = (
        settings
        + "server {\nlisten 80;\nserver_name "
        + domain
        + ";\nroot "
        + str(root / "current")
        + suffix
        + ";\nindex index.html index.php;\nlocation ~ /\\.(?!well-known) { deny all; }\n"
        + preview
        + location
        + "\n}\n"
    )
    if not (metadata / "nginx").exists():
        write_once(site, config)
        if not enabled.is_symlink():
            enabled.symlink_to(site)
        require(enabled.resolve() == site, "Unexpected nginx link.")
        try:
            run("nginx", "-t")
            reload_nginx(run)
        except Exception:
            enabled.unlink()
            raise Problem("nginx test or reload failed. New site disabled.")
        write_once(metadata / "site.sha256", hashlib.sha256(config.encode()).hexdigest())
        write_once(metadata / "nginx", "ready")
    completed.append("nginx site staged")
    if spec["tls"] and not (metadata / "tls").exists():
        try:
            run("systemctl", "is-enabled", "certbot.timer")
            run(
                "certbot",
                "--nginx",
                "--non-interactive",
                *(["--redirect"] if spec.get("profile") else []),
                "--preferred-challenges",
                "http",
                "--keep-until-expiring",
                "-d",
                domain,
                timeout=75,
            )
        except subprocess.SubprocessError:
            raise Problem(
                "TLS setup incomplete. The nginx site is staged. Check DNS, Certbot and any issued "
                "certificate before resuming this plan."
            )
        if spec.get("profile"):
            require(preview in site.read_text(), "Review nginx preview protection.")
        (metadata / "site.sha256").write_text(hashlib.sha256(site.read_bytes()).hexdigest())
        write_once(metadata / "tls", "ready")
    if spec["tls"]:
        try:
            enroll_certificate(domain, renewal_hook)
        except Exception:
            raise Problem("TLS issued. Review Certbot enrollment and the served certificate before resuming.")
        completed.append("TLS setup recorded")
        completed.append("Certificate enrolled and verified")
    if spec["workers"]:
        binary = (
            "/usr/bin/php" + spec["php"] + " artisan queue:work"
            if kind == "Laravel PHP"
            else str(root / "current/app") + " queue:work"
        )
        if spec.get("profile"):
            binary += " redis --timeout=300 --tries=3 --sleep=3 --max-time=3600"
            if spec.get("workerScript"):
                binary = "/bin/bash provision/supervisor/default.sh redis 3 3 128 300"
            binary += "\nEnvironment=PATH=/opt/harbor/sites/"+owner+"/bin:/usr/bin:/bin\nTimeoutStopSec=330"
        for i in range(spec["workers"]):
            unit = "harbor-" + owner + "-worker-" + str(i) + ".service"
            write_once(
                Path("/etc/systemd/system") / unit,
                "[Service]\nWorkingDirectory="
                + str(root / "current")
                + "\nUser="
                + owner
                + "\nExecStart="
                + binary
                + "\nRestart=always\nNoNewPrivileges=yes\n[Install]\nWantedBy=multi-user.target\n",
            )
            definition = Path("/etc/systemd/system") / unit
            write_once(metadata / (unit + ".sha256"), hashlib.sha256(definition.read_bytes()).hexdigest())
            run("systemctl", "enable", unit)
        run("systemctl", "daemon-reload")
        completed.append("Worker definitions enabled")
    reply["message"] = "Repository verified. Ready for first deployment."


try:
    if phase != "check":
        Path("/var/lib/harbor/jobs").mkdir(parents=True, exist_ok=True)
        lock = open("/var/lib/harbor/jobs/nginx.lock", "a")
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    validate()
    if phase == "prepare":
        prepare()
    if phase == "finish":
        setup()
    reply["ok"] = True
except Problem as error:
    reply["message"] = str(error)
except Exception:
    reply["message"] = "Preparation incomplete. Check server permissions and resources before resuming."
print(json.dumps(reply))
