"""Fixed inventory reads shared by the SSH scanner and unlocked sudo session."""
import hashlib
import json
import os
import pwd
import re
import shutil
import subprocess

results = {}


def run(*cmd):
    return subprocess.run(cmd, capture_output=True, timeout=6, check=True, text=True).stdout.strip()


def requires_password(message):
    return any(text in message.lower() for text in (
        "password is required", "interactive authentication is required", "a terminal is required"
    ))


def collect(name, fn):
    try:
        items = list(fn())
        results[name] = {"items": items}
    except PermissionError:
        results[name] = {"issue": "Access denied"}
    except FileNotFoundError:
        results[name] = {"issue": "Tool or directory missing"}
    except subprocess.TimeoutExpired:
        results[name] = {"issue": "Check timed out"}
    except subprocess.CalledProcessError as e:
        msg = (e.stderr or "").lower()
        if requires_password(msg):
            results[name] = {"issue": "Requires sudo"}
            return
        if "access denied" in msg or "authentication failed" in msg:
            results[name] = {"issue": "Database authentication denied"}
            return
        results[name] = {"issue": "Command unavailable or access denied"}
    except Exception:
        results[name] = {"issue": "Could not read configuration"}


def crons(root=False, account="", elevated=False):
    try:
        cmd = (
            ["sudo", "-n", "crontab", "-u", account]
            if account
            else (["sudo", "-n", "crontab"] if root else ["crontab"])
        )
        if elevated:
            cmd = ["/usr/bin/crontab"] + (["-u", account] if account else [])
        lines = run(*cmd, "-l").splitlines()
    except subprocess.CalledProcessError as e:
        if "no crontab for" in e.stderr:
            return
        raise
    for line in lines:
        line = line.strip()
        disabled = line.startswith("# harbor-disabled ")
        entry = line.removeprefix("# harbor-disabled ")
        if not entry or entry.startswith("#") or re.match(r"^\w+\s*=", line):
            continue
        parts = entry.split(None, 1 if entry.startswith("@") else 5)
        if len(parts) not in (2, 6):
            continue
        command = parts[-1]
        match = re.search(r"(/[\w./-]+/artisan)\s+schedule:run", command)
        yield dict(
            name=(account + ":" if account else "") + hashlib.sha256(line.encode()).hexdigest()[:16],
            identity=(account + ":" if account else "") + hashlib.sha256(entry.encode()).hexdigest()[:16],
            schedule=" ".join(parts[:-1]),
            state="Disabled" if disabled else "Enabled",
            task=(
                match[1] + " schedule:run"
                if match
                else ("Laravel scheduler" if "schedule:run" in command else "Custom task")
            ),
            owner=account or ("root" if root else pwd.getpwuid(os.getuid()).pw_name),
        )


def databases(engine, elevated=False):
    if engine == "mysql":
        cmd = [shutil.which("mysql") or "mariadb", "--connect-timeout=3", "-NBe", "SHOW DATABASES"]
        if not elevated:
            cmd = ["sudo", "-n", *cmd]
    else:
        prefix = ["/usr/sbin/runuser", "-u", "postgres", "--"] if elevated else ["sudo", "-n", "-u", "postgres"]
        cmd = [*prefix, "/usr/bin/psql", "-XAtw", "-d", "postgres", "-c",
               "SELECT datname FROM pg_database WHERE NOT datistemplate"]
    for name in run(*cmd).splitlines():
        yield dict(name=name)
