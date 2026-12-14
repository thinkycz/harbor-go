"""Fixed administrator checks. No shell, application code or application credentials."""
import os
from pathlib import Path
import re
import subprocess
import json
import base64

os.environ.clear()
os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C", HOME="/root")


def query(*args):
    try:
        proc = subprocess.run(args, stdin=subprocess.DEVNULL, capture_output=True, timeout=12, text=True)
        if proc.returncode == 0:
            return proc.stdout.strip()
    except (OSError, subprocess.SubprocessError):
        pass
    return None


checks = []


def record(label, *parts):
    detail = " ".join(map(str, parts))
    print(label, detail)
    checks.append({"name": label, "detail": detail})


def root_schedule():
    try:
        job = subprocess.run(["/usr/bin/crontab", "-l"], capture_output=True, timeout=10, text=True)
    except (OSError, subprocess.SubprocessError):
        return None
    if job.returncode == 0:
        return job.stdout
    if job.returncode == 1 and job.stderr.strip() == "no crontab for root":
        return ""
    return None


def audit():
    if os.geteuid() != 0:
        raise SystemExit("Administrator access unavailable")
    print("Administrator identity confirmed for this command only.")
    cron = root_schedule()
    if cron is None:
        record("Root crontab", "Check failed")
    else:
        entries = [v for v in cron.splitlines() if v.strip() and not v.lstrip().startswith("#")]
        record("Root crontab", str(len(entries)) + " entries" if entries else "Empty")
        for label, command in [("Composer update", "composer self-update"), ("Package cleanup", "apt-get autoremove")]:
            record(label, sum(command in line for line in entries), "matching entries")
    mysql = query("/usr/bin/mysql", "--connect-timeout=4", "-NBe",
                  "SELECT COUNT(*) FROM information_schema.schemata")
    record("Root MySQL catalog", mysql if mysql and mysql.isdigit() else "unavailable")
    for label, statement in [
        ("MySQL accounts", "SELECT COUNT(*) FROM mysql.user"),
        ("MySQL schema grants", "SELECT COUNT(*) FROM information_schema.schema_privileges"),
        ("Non-transactional application tables", "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema NOT IN ('mysql','performance_schema','sys','information_schema') AND table_type='BASE TABLE' AND engine <> 'InnoDB'")]:
        value = query("/usr/bin/mysql", "--connect-timeout=4", "-NBe", statement)
        record(label, value if value and value.isdigit() else "unavailable")
    record("Nginx configuration", "valid" if query("/usr/sbin/nginx", "-t") is not None else "check failed")
    directory = Path("/etc/cron.d")
    jobs = list(directory.glob("letsencrypt-renew-*"))
    for job in sorted(jobs):
        if not re.fullmatch(r"letsencrypt-renew-(?:domain-)?[0-9]+", job.name):
            continue
        label = "Renewal " + job.name
        if job.is_symlink() or not job.is_file() or job.stat().st_uid or job.stat().st_mode & 0o022:
            record(label, "Unsafe schedule ownership")
            continue
        lines = [line for line in job.read_text(errors="replace").splitlines() if not line.lstrip().startswith("#")]
        matches = [m for line in lines if (m := re.search(r"\broot\s+/bin/bash\s+(/[^\s]+)(?:\s|$)", line))]
        if len(matches) != 1:
            record(label, "Review schedule")
            continue
        script = Path(matches[0][1])
        if not re.fullmatch(r"/root/\.letsencrypt-renew/[0-9]+", str(script)):
            record(label, "Untrusted script location")
            continue
        if not script.is_file() or any(p.is_symlink() or p.stat().st_uid or p.stat().st_mode & 0o022
                                       for p in (script, *script.parents)):
            record(label, "Missing or unsafe renewal script")
            continue
        with script.open("rb") as f:
            text = f.read(262144).lower()
        record(label, "Forge endpoint" if b"forge.laravel.com" in text or b"forgeapp.io" in text else "Review authority")
    print("Scheduled files alone do not prove renewal or reload.")
    for name in ("nginx.service", "redis-server.service", "php8.4-fpm.service", "supervisor.service", "cron.service", "harbor-monitor.timer", "certbot.timer"):
        record(name, query("/usr/bin/systemctl", "is-active", name) or "inactive or unavailable")
    print("\x1eHARBOR_AUDIT_V1 " + base64.b64encode(json.dumps(checks).encode()).decode())


if __name__ == "__main__":
    audit()
