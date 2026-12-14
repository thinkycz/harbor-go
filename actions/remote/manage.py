"""One reviewed resource operation. Never echo commands or error streams."""

import base64
import configparser
import fcntl
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import secrets
import shutil
import stat
import subprocess
import tempfile
import time

form = args["form"]
kind = form["kind"]
action = form["action"]
name = form["name"]
p = args.get("project")
user = args["user"]
os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C")
failure = "Operation failed. Inspect the resource before retrying."
result = {"ok": False, "message": failure}


class Problem(Exception):
    pass


def require(test, reason):
    if not test:
        raise Problem(reason)


def run(*cmd, data=None, timeout=30):
    return subprocess.run(cmd, input=data, check=True, timeout=timeout, text=True, capture_output=True).stdout


def revision(data):
    return hashlib.sha256(data).hexdigest()


def validate_revision(data):
    require(form["revision"] == revision(data), "Configuration changed. Review it again.")


def atomic(path, data, mode=0o600, group=None):
    fd, temp = tempfile.mkstemp(dir=path.parent)
    try:
        with os.fdopen(fd, "wb") as f:
            if group is not None:
                os.fchown(fd, -1, group)
            os.fchmod(fd, mode)
            f.write(data)
            f.flush()
            os.fsync(fd)
        os.replace(temp, path)
    finally:
        Path(temp).unlink(missing_ok=True)


def protect(text):
    return "\n".join(
        (
            "[redacted]"
            if re.search(
                r"password|token|key\s|authorization|cookie|secret|://[^/ ]+@|bearer |credential|private key|^[A-Z_]+=|^[A-Za-z0-9+/=]{32,}$",
                s,
                re.I,
            )
            else s[:1500]
        )
        for s in text.splitlines()
    )[-32768:]


def nginx():
    site = Path("/etc/nginx/sites-available") / name
    link = Path("/etc/nginx/sites-enabled") / name
    require(site.is_file() and not site.is_symlink(), "Site definition unavailable.")

    def snapshot():
        destination = os.readlink(link) if link.is_symlink() else ""
        return destination.encode() + b"\0" + site.read_bytes()

    original = snapshot()
    if action == "view":
        result["revision"] = revision(original)
        result["text"] = protect(site.read_text())
        return
    if action == "test":
        run("nginx", "-t")
        return
    validate_revision(original)
    if p:
        require(
            p["domain"]
            in [
                d for names in re.findall(r"server_name\s+([^;]+);", site.read_text()) for d in names.split()
            ],
            "Domain mapping changed.",
        )
    enabled = link.is_symlink() and link.resolve() == site
    require(enabled or not os.path.lexists(link), "Conflicting site link.")
    require(action != "reload" or enabled, "Enable the site before reloading it.")
    old = os.readlink(link) if enabled else ""
    backup = Path("/var/lib/harbor/nginx-backups")
    backup.mkdir(mode=0o700, parents=True, exist_ok=True)
    atomic(backup / (name + "-" + secrets.token_hex(8)), original)
    validate_revision(snapshot())
    desired = action != "disable"
    destination = (old or str(site)) if desired else ""
    staged = destination.encode() + b"\0" + original.split(b"\0", 1)[1]

    def reload_checked(expected, serving):
        run("nginx", "-t")
        require(snapshot() == expected, "Site changed during validation.")
        reload_nginx(run)
        run("systemctl", "is-active", "--quiet", "nginx")
        if p and serving:
            scheme = p["settings"].get("scheme", "https")
            domain = p["domain"]
            endpoint = scheme + "://" + domain + p["settings"].get("health", "/")
            port = "443" if scheme == "https" else "80"
            code = run(
                "curl",
                "-qsS",
                "--max-time",
                "5",
                "--noproxy",
                "*",
                "--resolve",
                domain + ":" + port + ":127.0.0.1",
                "--output",
                "/dev/null",
                "-w",
                "%{http_code}",
                endpoint,
            )
            if not code.startswith("2"):
                raise ValueError()
        require(snapshot() == expected, "Site changed while reloading.")

    if desired and not enabled:
        link.symlink_to(site)
    if not desired and enabled:
        link.unlink()
    try:
        reload_checked(staged, desired)
    except Exception:
        try:
            if snapshot() != staged:
                raise Problem("Site changed externally. Inspect the active configuration and backup.")
            if enabled and not desired:
                link.symlink_to(old)
            if not enabled and desired:
                link.unlink()
            reload_checked(original, enabled)
        except Problem:
            raise
        except Exception:
            raise Problem("nginx recovery could not be verified. Inspect routing and the backup immediately.")
        raise Problem("nginx change failed. Prior links restored and verified.")


def cron():
    who = "root" if kind == "rootCron" else user
    prefix = ""
    if kind == "projectCron":
        who = name.partition(":")[0] if name else p["owner"]
        require(
            re.fullmatch(r"[a-z_][a-z0-9_-]*", who) and pwd.getpwnam(who).pw_uid > 0, "Invalid project user."
        )
        if p:
            require(who == p["owner"], "Review scheduler ownership.")
        prefix = who + ":"
    cmd = ["crontab", "-u", who]

    def read():
        try:
            return run(*cmd, "-l")
        except subprocess.CalledProcessError as e:
            if "no crontab for" in e.stderr:
                return ""
            raise

    before = read()
    lines = before.splitlines()
    marker = "# harbor-disabled "
    found = [i for i, line in enumerate(lines) if prefix + revision(line.strip().encode())[:16] == name]
    if name:
        require(len(found) == 1, "Entry changed or duplicated. Scan again.")
    if action == "view":
        result.update(
            text="Existing entry " + name, revision=revision(before.encode())
        )
        return
    validate_revision(before.encode())
    require(name and action in ("enable", "disable", "delete"), "Use a reviewed project schedule.")
    if action == "delete":
        lines.pop(found[0])
    elif action == "disable":
        lines[found[0]] = marker + lines[found[0]].removeprefix(marker)
    elif action == "enable":
        lines[found[0]] = lines[found[0]].removeprefix(marker)
    require(before == read(), "Crontab changed during review.")
    updated = "\n".join(lines) + "\n" if lines else ""
    run(*cmd, "-", data=updated)
    require(read() == updated, "Crontab changed after saving. Inspect the current entries.")
    if action != "delete":
        entry = lines[found[0]] if name else lines[-1]
        result["entry"] = prefix + revision(entry.strip().encode())[:16]


def process():
    try:
        verify_worker(p, kind, name)
    except Exception:
        raise Problem("Verify the service account and project working directory.")
    if action in ("preview", "convert"):
        return convert()
    if kind == "systemd":
        require(name.endswith(".service"), "Only service units are supported.")
        run("systemctl", action, name)
        if action == "stop":
            require(
                run("systemctl", "show", "-P", "ActiveState", name).strip() == "inactive",
                "Unit still active.",
            )
        else:
            run("systemctl", "is-active", "--quiet", name)
    else:
        run("supervisorctl", action, name)
        if action != "stop":
            require("RUNNING" in run("supervisorctl", "status", name), "Process failed to start.")


def convert():
    program = name.split(":")[0]
    source = Path("/etc/supervisor/conf.d") / (program + ".conf")
    require(
        source.is_file() and not source.is_symlink(),
        "Only dedicated Supervisor configuration files can be converted.",
    )
    data = source.read_bytes()
    parser = configparser.RawConfigParser()
    parser.read_string(data.decode())
    key = "program:" + program
    require(parser.sections() == [key], "Shared Supervisor definition. Convert separately.")
    cfg = parser[key]
    directory = cfg.get("directory", "")
    account = cfg.get("user", "")
    command = cfg["command"]
    count = int(cfg.get("numprocs", "1"))
    require(
        account == p["owner"]
        and account != "root"
        and directory.startswith(p["root"] + "/")
        and 1 <= count <= 32,
        "Review owner, instance count and working directory.",
    )
    require(
        not cfg.get("environment") and not re.search(r"[\r\n%$]|password|secret|token", command, re.I),
        "Manual conversion required for this command.",
    )
    unit = "harbor-" + program + "@"
    target = Path("/etc/systemd/system") / (unit + ".service")
    require(not os.path.lexists(target), "Unit already exists.")
    require(
        cfg.getboolean("autostart", fallback=True)
        and cfg.get("autorestart", "unexpected") in ("true", "unexpected"),
        "Review nonstandard startup settings before conversion.",
    )
    restart = "always" if cfg.get("autorestart") == "true" else "on-failure"
    text = "\n".join(
        [
            "[Unit]",
            "Description=" + program + " worker %i",
            "After=network.target",
            "[Service]",
            "User=" + account,
            "WorkingDirectory=" + directory,
            "ExecStart=" + command,
            "Restart=" + restart,
            "NoNewPrivileges=yes",
            "[Install]",
            "WantedBy=multi-user.target",
            "",
        ]
    )
    if action == "preview":
        result.update(text=str(count) + " instance(s)\n" + text, revision=revision(data))
        return
    validate_revision(data)
    backup = source.with_suffix(".conf.harbor-disabled")
    require(not backup.exists(), "Backup already exists.")
    units = [unit + str(i) + ".service" for i in range(count)]
    running = run("supervisorctl", "status", program + ":*")
    require(running.count("RUNNING") == count, "Check current worker state.")
    atomic(target, text.encode(), 0o644)
    try:
        run("systemctl", "daemon-reload")
        run("supervisorctl", "stop", program + ":*")
        source.rename(backup)
        run("supervisorctl", "reread")
        run("supervisorctl", "update", program)
        run("systemctl", "enable", "--now", *units)
        time.sleep(2)
        for instance in units:
            run("systemctl", "is-active", "--quiet", instance)
        result["units"] = units
    except Exception:
        subprocess.run(["systemctl", "disable", "--now", *units], capture_output=True, timeout=30)
        for instance in units:
            require(
                run("systemctl", "show", "-P", "ActiveState", instance).strip() in ["inactive", "failed"],
                "Check replacement workers before restarting Supervisor.",
            )
        target.unlink()
        run("systemctl", "daemon-reload")
        if backup.exists():
            backup.rename(source)
        run("supervisorctl", "reread")
        run("supervisorctl", "update", program)
        status = subprocess.run(
            ["supervisorctl", "status", program + ":*"], text=True, capture_output=True, timeout=20
        )
        if "STOPPED" in status.stdout:
            run("supervisorctl", "start", program + ":*")
        time.sleep(2)
        require(
            run("supervisorctl", "status", program + ":*").count("RUNNING") == count,
            "Check Supervisor recovery manually.",
        )
        raise Problem("Conversion failed. Supervisor definition restored.")


def plain_http_site(config, domain):
    # nginx -T prints included files separately. Only accept self-contained HTTP sites.
    matches = []
    for section in re.split(r"^# configuration file .*:$", config, flags=re.M):
        text = re.sub(r"#.*", "", section).lower()
        for names in re.findall(r"\bserver_name\s+([^;]+);", text):
            if domain in names.split():
                matches.append(text)
    if len(matches) != 1:
        return False
    site = matches[0]
    return len(re.findall(r"\bserver\s*\{", site)) == 1 and not re.search(
        r"\b(?:ssl_certificate|include)\s|\blisten\s+[^;]*(?:\b443\b|\bssl\b)", site
    )


def cert():
    cmd = ["certbot", "--non-interactive"]
    if action == "issue":
        domains = list(dict.fromkeys(form["value"].lower().split()))
        require(domains and len(domains) <= 50, "Provide domain names.")
        active = run("nginx", "-T")
        for domain in domains:
            require(re.fullmatch(r"[a-z0-9][a-z0-9.-]*\.[a-z]{2,}", domain), "Use standard DNS names.")
            require(
                not (Path("/etc/letsencrypt/live") / domain).exists(),
                "Existing certificate. Review renewal ownership.",
            )
            run("getent", "hosts", domain)
            require(
                plain_http_site(active, domain),
                "Review nginx bindings. Issuance requires one self-contained HTTP site per domain without TLS.",
            )
            code = run(
                "curl",
                "-qsS",
                "--noproxy",
                "*",
                "--max-time",
                "5",
                "--output",
                "/dev/null",
                "-w",
                "%{http_code}",
                "http://" + domain + "/.well-known/acme-challenge/harbor-check",
            )
            require(code in ["200", "301", "302", "404"], "Check HTTP challenge reachability.")
            cmd.extend(["-d", domain])
        require(
            run("systemctl", "is-enabled", "certbot.timer").strip() == "enabled",
            "Set up automatic renewal first.",
        )
        run("nginx", "-t")
        run(*cmd, "--nginx", "--preferred-challenges", "http", "--keep-until-expiring", timeout=75)
    elif action == "renew":
        require((Path("/etc/letsencrypt/renewal") / (name + ".conf")).is_file(), "Renewal owner unknown.")
        certificate = Path("/etc/letsencrypt/live") / name / "cert.pem"
        before = revision(certificate.read_bytes())
        run(*cmd, "renew", "--cert-name", name, "--deploy-hook", "systemctl reload nginx", timeout=75)
        result["message"] = (
            "Certificate renewed."
            if revision(certificate.read_bytes()) != before
            else "Certbot made no change. Check the renewal window."
        )
    elif action == "delete":
        require((Path("/etc/letsencrypt/renewal") / (name + ".conf")).is_file(), "Renewal owner unknown.")
        require(
            ("/live/" + name + "/") not in run("nginx", "-T"), "Certificate is still referenced by nginx."
        )
        for path in Path("/etc/nginx/sites-available").iterdir():
            if path.is_file():
                require("/live/" + name + "/" not in path.read_text(), "Certificate is referenced by a site.")
        run(*cmd, "delete", "--cert-name", name)
    run("nginx", "-t")


def database():
    postgres = kind == "postgresql"
    database = name
    account = form["account"]

    def identifier(value):
        require(
            re.fullmatch("[a-z][a-z0-9_]{0,30}", value)
            and value
            not in [
                "information_schema",
                "performance_schema",
                "postgres",
                "mysql",
                "root",
                "sys",
                "template0",
                "template1",
                "public",
            ]
            and not value.startswith("pg_"),
            "Use a non-system lowercase database or user name.",
        )

    identifier(database)

    def sql(statement):
        cmd = (
            ["runuser", "-u", "postgres", "--", "psql", "-XAtw", "-v", "ON_ERROR_STOP=1", "-d", "postgres"]
            if postgres
            else [shutil.which("mysql") or "mariadb", "--batch", "--raw", "--skip-column-names"]
        )
        return run(*cmd, data=statement + ";\n")

    dbname = '"' + database + '"' if postgres else "`" + database + "`"
    if action == "delete":
        sql("DROP DATABASE " + dbname)
        return
    identifier(account)
    scope = dbname if postgres else mysql_scope(database, sql)
    role = '"' + account + '"' if postgres else "'" + account + "'@'localhost'"
    def verify_access(granted):
        if postgres:
            rights = sql(
                "SELECT has_database_privilege('" + account + "','" + database + "','CONNECT'),"
                "has_database_privilege('" + account + "','" + database + "','CREATE'),"
                "has_database_privilege('" + account + "','" + database + "','TEMPORARY')"
            ).strip()
            if granted:
                require(rights == "t|t|t", "Check effective PostgreSQL database privileges.")
            elif rights != "f|f|f":
                result["warning"] = True
                result["message"] = (
                    "Direct grant revoked. Database privileges remain. Review PUBLIC, ownership and inherited roles."
                )
            return
        grants = sql("SHOW GRANTS FOR " + role).splitlines()
        direct = [line for line in grants if " ON " + scope + ".* TO " in line]
        if granted:
            require(any("ALL PRIVILEGES" in line for line in direct), "Check direct MySQL database privileges.")
        else:
            require(not direct, "Direct database privileges remain. Inspect grants.")
            if any(not line.startswith("GRANT USAGE ON *.* TO ") for line in grants):
                result["message"] = "Direct grant revoked. Other grants remain. Check role and global access."

    if action == "create":
        password = secrets.token_hex(24)
        exists = sql(
            "SELECT datname FROM pg_database WHERE datname='" + database + "'"
            if postgres
            else "SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='" + database + "'"
        )
        require(not exists.strip(), "Database already exists.")
        sql("CREATE USER " + role + (" WITH PASSWORD '" if postgres else " IDENTIFIED BY '") + password + "'")
        try:
            sql("CREATE DATABASE " + dbname + (" OWNER " + role if postgres else ""))
            if not postgres:
                sql("GRANT ALL PRIVILEGES ON " + scope + ".* TO " + role)
            else:
                sql("REVOKE ALL PRIVILEGES ON DATABASE " + dbname + " FROM PUBLIC")
            verify_access(True)
        except Exception:
            raise Problem(
                "Database creation incomplete. Inspect the created user and grants before retrying."
            )
        result["value"] = password
    else:
        statement = "GRANT ALL PRIVILEGES ON " if action == "grant" else "REVOKE ALL PRIVILEGES ON "
        sql(
            statement
            + ("DATABASE " + dbname if postgres else scope + ".*")
            + (" TO " if action == "grant" else " FROM ")
            + role
        )
        try:
            verify_access(action == "grant")
        except Exception:
            raise Problem("Privilege change applied. Verification failed. Inspect grants before retrying.")


try:
    require(
        not name or re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.:@-]*", name),
        "Unsupported resource name.",
    )
    if action not in ["view", "preview", "test"]:
        Path("/var/lib/harbor/jobs").mkdir(parents=True, exist_ok=True)
        lock = open(
            (
                "/var/lib/harbor/jobs/nginx.lock"
                if kind in ["nginx", "certificates"]
                else "/var/lib/harbor/jobs/resource.lock"
            ),
            "a",
        )
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    {
        "systemd": process,
        "supervisor": process,
        "cron": cron,
        "rootCron": cron,
        "projectCron": cron,
        "nginx": nginx,
        "certificates": cert,

        "mysql": database,
        "postgresql": database,
    }[kind]()
    result["ok"] = True
    if result["message"] == failure:
        result["message"] = "Completed"
except Problem as e:
    result["message"] = str(e)
except BlockingIOError:
    result["message"] = "Another operation is in progress."
except Exception:
    pass
print(json.dumps(result))
