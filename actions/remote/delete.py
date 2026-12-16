"""Remove only a dedicated site with an unchanged provisioning receipt."""

import fcntl
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import subprocess
import tempfile

p = args["project"]
form = args["form"]
root = Path(p["root"])
token = p["settings"]["provision"]
meta = Path("/var/lib/harbor/projects") / token
site = Path("/etc/nginx/sites-available") / p["domain"]
link = Path("/etc/nginx/sites-enabled") / p["domain"]
key = hashlib.sha256(str(root).encode()).hexdigest()[:16]
archive = meta / "retired"
reply = {"ok": False, "message": "Cannot verify exclusive ownership. No changes made."}


def run(*cmd):
    subprocess.run(cmd, check=True, capture_output=True, timeout=25)


def schedule_dependencies(base, owner, etc=Path("/etc"), spool=Path("/var/spool/cron/crontabs")):
    files = [(etc / "crontab", True)]
    for directory, system in [(etc / "cron.d", True), (spool, False)]:
        if directory.exists():
            files.extend((file, system) for file in directory.iterdir() if system or file.name != owner)
    for file, system in files:
        if file.is_symlink():
            raise ValueError()
        if not file.is_file():
            continue
        for line in file.read_text().splitlines():
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            if str(base) in line:
                return True
            if system:
                fields = line.split()
                index = 1 if line.startswith("@") else 5
                if len(fields) > index and fields[index] == owner:
                    return True
    return False


def digest(path):
    if path.is_symlink() or not path.is_file() or path.stat().st_uid or path.stat().st_mode & 0o022:
        raise ValueError()
    return hashlib.sha256(path.read_bytes()).hexdigest()


def read_cron():
    schedules = subprocess.run(
        ["crontab", "-u", p["owner"], "-l"], capture_output=True, text=True, timeout=10
    )
    if schedules.returncode and "no crontab for" not in schedules.stderr:
        raise ValueError()
    return schedules.stdout


def runtime(spec):
    owner = p["owner"]
    kind = spec["kind"]
    expected = {"nginx:" + p["domain"]}
    if spec["tls"]:
        certificate = "certificates:" + p["domain"]
        if p["links"].get(certificate) != "exclusive" or not (meta / "tls").is_file():
            reply["message"] = "Cannot verify exclusive certificate renewal ownership."
            raise ValueError()
        expected.add(certificate)
    if spec["database"]:
        expected.add("mysql:" + owner)
    cron = read_cron()
    entry = ""
    if spec["scheduler"]:
        command = "php" + spec["php"] + " artisan" if kind == "Laravel PHP" else "./app"
        entry = "* * * * * cd " + str(root / "current") + " && " + command + " schedule:run"
        if spec.get("schedulerScript"):
            entry = "* * * * * cd " + str(root / "current") + " && PATH=/opt/harbor/sites/"+owner+"/bin:/usr/bin:/bin /bin/bash provision/crontab/scheduler.sh"
        expected.add("projectCron:" + owner + ":" + hashlib.sha256(entry.encode()).hexdigest()[:16])
    if cron != (entry + "\n" if entry else "") or schedule_dependencies(root, owner):
        reply["message"] = "Scheduled jobs changed or another job references this path. Review before retiring."
        raise ValueError()

    units = {}
    files = {}
    pool_service = ""
    for i in range(spec["workers"]):
        unit = "harbor-" + owner + "-worker-" + str(i) + ".service"
        expected.add("systemd:" + unit)
        units[unit] = (meta / (unit + ".sha256")).read_text()
    managed={}
    for addon in ("mailpit","meilisearch"):
        if spec.get(addon):
            unit="harbor-"+owner+"-"+addon+".service"
            managed[unit]="harbor-"+hashlib.sha256(unit.encode()).hexdigest()[:16]
            expected.add("managed:"+unit)
            units[unit]=(meta/(unit+".sha256")).read_text()
    if spec.get("profile") == "laravel-production-v1":
        unit = "harbor-" + owner + "-redis.service"
        expected.add("managed:" + unit)
        units[unit] = (meta / (unit + ".sha256")).read_text()
        managed[unit] = unit.removesuffix(".service")
    if p["links"] != {link: "exclusive" for link in expected}:
        raise ValueError()
    if kind == "Laravel PHP":
        pool_service = "php" + spec["php"] + "-fpm"
        pool = Path("/etc/php") / spec["php"] / "fpm/pool.d" / ("harbor-" + owner + ".conf")
        files[pool] = (meta / "pool.sha256").read_text()
    if kind == "Laravel Go" or (kind == "Next.js" and not spec["static"]):
        upstream = Path("/etc/nginx/harbor") / (key + ".conf")
        match = re.match(r"^# harbor-web-([0-9a-f]{32})-0\n", upstream.read_text())
        if not match:
            raise ValueError()
        job = Path("/var/lib/harbor/jobs") / match[1]
        outcome = json.loads((job / "result.json").read_text())
        if outcome["status"] != "success" or outcome["candidate"] != p["settings"]["current"]:
            raise ValueError()
        receipt = json.loads((job / "proxy.json").read_text())
        files[upstream] = receipt.pop("upstream")
        if not receipt or not all(re.fullmatch("harbor-web-" + match[1] + r"-[0-7]\.service", u) for u in receipt):
            raise ValueError()
        units.update(receipt)
    services = subprocess.check_output(
        ["systemctl", "show", "--all", "*.service", "-p", "Id,User,WorkingDirectory,ActiveState,UnitFileState,DropInPaths"],
        text=True, timeout=15,
    )
    seen = set()
    for block in services.split("\n\n"):
        info = dict(line.split("=", 1) for line in block.splitlines() if "=" in line)
        unit = info.get("Id", "")
        if unit not in units:
            if info.get("User") == owner or str(root) in info.get("WorkingDirectory", ""):
                raise ValueError()
            continue
        directory = p["settings"]["current"] if unit.startswith("harbor-web-") else str(root / "current")
        if unit in managed:
            directory = "" if unit.endswith("-redis.service") else "/var/lib/" + managed[unit]
        if (info["User"] != managed.get(unit,owner) or info["WorkingDirectory"] != directory or info.get("DropInPaths")
                or info["ActiveState"] != "active" or info["UnitFileState"] != "enabled"):
            raise ValueError()
        seen.add(unit)
        files[Path("/etc/systemd/system") / unit] = units[unit]
    if not services.strip() or seen != set(units) or any(digest(path) != expected_hash for path, expected_hash in files.items()):
        raise ValueError()
    return files, list(units), cron, pool_service


def review_registries(spec, files, units):
    domain = p["domain"]
    changes = {}
    if spec["tls"]:
        reply["message"] = "Cannot verify a dedicated single-name renewal. Review the certificate separately."
        lineage = Path("/etc/letsencrypt/live") / domain
        renewal = Path("/etc/letsencrypt/renewal") / (domain + ".conf")
        registry = Path("/etc/harbor/renewals.json")
        if not re.fullmatch(r"[a-z0-9][a-z0-9.-]+", domain) or lineage.resolve() != lineage:
            raise ValueError()
        files[renewal] = digest(renewal)
        if "cert = " + str(lineage / "cert.pem") not in renewal.read_text().splitlines():
            raise ValueError()
        names = subprocess.check_output(["openssl", "x509", "-in", str(lineage/"cert.pem"), "-noout",
                                         "-ext", "subjectAltName"], text=True, timeout=10).splitlines()
        if len(names) != 2 or names[1].strip() != "DNS:" + domain:
            raise ValueError()
        revision = digest(registry)
        entries = json.loads(registry.read_bytes())
        if entries.pop(domain, None) != [domain] or any(domain in names for names in entries.values()):
            raise ValueError()
        changes[registry] = (revision, entries)
        for name in ("tls-" + domain + ".json", "leaf-" + domain + ".pem"):
            path = Path("/var/lib/harbor-status") / name
            files[path] = digest(path)
    config = Path("/etc/harbor/continuity.json")
    if config.exists():
        revision = digest(config)
        original = json.loads(config.read_bytes())
        if original.get("mode") == "local":
            updated = dict(original)
            updated["services"] = [u for u in original["services"] if u not in units]
            updated["renewals"] = [d for d in original["renewals"] if d != domain]
            updated["routes"] = {url: code for url, code in original["routes"].items()
                                 if not url.startswith("https://" + domain + "/")}
            if original != updated:
                if updated.get("observationEnabled") and not updated["renewals"]:
                    reply["message"] = "Review the last observed renewal before retiring this website."
                    raise ValueError()
                changes[config] = (revision, updated)
    return changes


def replace_config(path, data):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        tmp.write(data)
    os.replace(tmp.name, path)


def review():
    spec = json.loads((meta / "plan.json").read_text())
    if any(p[k] != spec[k] for k in ("owner", "domain", "root", "kind")):
        raise ValueError()
    if (
        root.resolve() != root
        or root.owner() != p["owner"]
        or root.parent.stat().st_uid != 0
        or root.parent.stat().st_mode & 0o022
    ):
        raise ValueError()
    if str(pwd.getpwnam(p["owner"]).pw_uid) != (meta / "account").read_text():
        raise ValueError()
    files, units, cron, pool_service = runtime(spec)
    for definition in Path("/etc/supervisor/conf.d").glob("*.conf"):
        if str(root) in definition.read_text():
            raise ValueError()
    if archive.exists() or not link.is_symlink() or link.resolve() != site or site.is_symlink():
        raise ValueError()
    site_digest = digest(site)
    if site_digest != (meta / "site.sha256").read_text():
        raise ValueError()
    for folder in ("sites-available", "sites-enabled", "conf.d"):
        for other in (Path("/etc/nginx") / folder).iterdir():
            if other in [link, site] or not other.is_file():
                continue
            references = [str(root), "harbor_" + key, "harbor-" + p["owner"] + ".sock"]
            if spec["tls"]:
                references.append("/etc/letsencrypt/live/" + p["domain"] + "/")
            if any(ref in other.read_text() for ref in references) or other.resolve() == site:
                raise ValueError()
    current = root / "current"
    if not current.is_symlink() or str(current.resolve(strict=True)) != p["settings"]["current"]:
        raise ValueError()
    if current.resolve().parent != root / "releases" or not re.fullmatch(
        "harbor-[a-f0-9]{32}", current.resolve().name
    ):
        raise ValueError()
    if root.stat().st_dev != meta.stat().st_dev:
        raise ValueError()
    run("nginx", "-t")
    plan = (
        "Remove "
        + str(link)
        + " and "
        + str(site)
        + " and reload nginx.\nMove "
        + str(root)
        + " including all releases to "
        + str(archive)
        + "/files for recovery.\nKeep the Linux account, SSH key, databases and certificates."
    )
    if cron:
        plan += "\nRemove and archive the " + p["owner"] + " schedule " + cron.strip()
    if units:
        plan += "\nStop and disable " + ", ".join(sorted(units))
    if spec.get("mailpit") or spec.get("meilisearch"):
        plan+="\nRetain private service data in systemd StateDirectory storage. Shared binaries remain installed."
    if pool_service:
        plan += "\nReload " + pool_service + " after retiring the dedicated pool."
    changes = review_registries(spec, files, units)
    if spec["tls"]:
        plan += "\nDisable this site’s dedicated renewal. Retain certificate and key material for recovery."
    if changes:
        plan += "\nRemove this website’s checks from " + ", ".join(map(str, changes))
    for path in sorted(files):
        if path.stat().st_dev != meta.stat().st_dev:
            raise ValueError()
        plan += "\nArchive " + str(path)
    evidence = [
        token,
        site_digest,
        {str(path): value for path, value in changes.items()},
        {str(path): checksum for path, checksum in files.items()},
        plan,
        p["settings"]["current"],
        root.stat().st_ino,
        current.lstat().st_ctime_ns,
        current.resolve().stat().st_ino,
        link.lstat().st_ctime_ns,
        site.stat().st_ctime_ns,
    ]
    return plan, hashlib.sha256(json.dumps(evidence, sort_keys=True).encode()).hexdigest(), files, units, cron, pool_service, changes


def retire(plan, files, units, cron, pool_service, changes):
    archive.mkdir(mode=0o700)
    reply["message"] = "Incomplete retirement. Inspect " + str(archive)
    (archive / "plan.txt").write_text(plan)
    if cron:
        (archive / "schedule").write_text(cron)
    old_link = os.readlink(link)
    moved = []
    replaced = []
    schedule_removed = False
    disabled = False
    detached = False
    try:
        if cron:
            if read_cron() != cron:
                raise ValueError()
            run("crontab", "-u", p["owner"], "-r")
            schedule_removed = True
        link.unlink()
        detached = True
        run("nginx", "-t")
        reload_nginx(run)
        if units:
            disabled = True
            run("systemctl", "disable", "--now", *units)
            for unit in units:
                state = subprocess.check_output(["systemctl", "show", "-P", "ActiveState", unit], text=True, timeout=5)
                if state.strip() != "inactive":
                    raise ValueError()
        for path, checksum in files.items():
            if digest(path) != checksum:
                raise ValueError()
            path.rename(archive / path.name)
            moved.append(path)
        if pool_service:
            run("systemctl", "reload", pool_service)
        if units:
            run("systemctl", "daemon-reload")
        if read_cron() or (root / "current").resolve(strict=True) != Path(p["settings"]["current"]):
            raise ValueError()
        for path, (revision, updated) in changes.items():
            if digest(path) != revision:
                raise ValueError()
            previous = path.read_bytes()
            (archive / path.name).write_bytes(previous)
            replaced.append((path, previous))
            replace_config(path, json.dumps(updated).encode())
        site.rename(archive / "site.conf")
        root.rename(archive / "files")
    except Exception:
        for path, previous in reversed(replaced):
            replace_config(path, previous)
            (archive / path.name).unlink()
        if (archive / "site.conf").exists() and not os.path.lexists(site):
            (archive / "site.conf").rename(site)
        for path in reversed(moved):
            if os.path.lexists(path):
                raise ValueError()
            (archive / path.name).rename(path)
        if pool_service and moved:
            run("systemctl", "reload", pool_service)
        if disabled:
            run("systemctl", "daemon-reload")
            run("systemctl", "enable", "--now", *units)
        if detached:
            link.symlink_to(old_link)
            run("nginx", "-t")
            reload_nginx(run)
        if schedule_removed:
            if read_cron():
                raise ValueError()
            run("crontab", "-u", p["owner"], str(archive / "schedule"))
        if read_cron() != cron:
            raise ValueError()
        (archive / "schedule").unlink(missing_ok=True)
        (archive / "plan.txt").unlink()
        archive.rmdir()
        reply["message"] = "Retirement failed. Previous configuration restored. Check application health."
        raise
    reply.update(ok=True, message="Site retired. Recovery files in " + str(archive))


try:
    if form["action"] == "delete":
        directory = os.open("/etc", os.O_DIRECTORY | os.O_RDONLY)
        fcntl.flock(directory, fcntl.LOCK_EX | fcntl.LOCK_NB)
        locks = []
        for name in (key, "nginx", "resource"):
            locks.append(open("/var/lib/harbor/jobs/" + name + ".lock", "a"))
            fcntl.flock(locks[-1], fcntl.LOCK_EX | fcntl.LOCK_NB)
    plan, revision, files, units, cron, pool_service, changes = review()
    if form["action"] == "preview":
        reply.update(ok=True, text=plan, revision=revision, message="Review these changes.")
    elif revision != form["revision"] or form["confirm"] != p["name"]:
        reply["message"] = "Plan changed. Preview again."
    else:
        retire(plan, files, units, cron, pool_service, changes)
except Exception:
    pass
print(json.dumps(reply))
