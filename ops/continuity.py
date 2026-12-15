"""Independent systemd jobs for a prepared Ubuntu host. No Harbor API dependency."""
from concurrent.futures import ThreadPoolExecutor
import datetime
import fcntl
import hashlib
import http.client
import json
from pathlib import Path
import re
import shutil
import socket
import sqlite3
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit


def check_url(url):
    endpoint = urlsplit(url)
    if endpoint.scheme != "https" or not endpoint.hostname or endpoint.username or endpoint.fragment:
        raise ValueError("Expected HTTPS URL")
    return endpoint


def request(url, body=None):
    endpoint = check_url(url)
    conn = http.client.HTTPSConnection(endpoint.hostname, endpoint.port or 443, timeout=10)
    try:
        conn.connect()
        expiry = ssl.cert_time_to_seconds(conn.sock.getpeercert()["notAfter"])
        target = endpoint.path or "/"
        if endpoint.query:
            target += "?" + endpoint.query
        conn.request("GET" if body is None else "POST", target, body, {"Content-Type": "application/json"})
        return conn.getresponse().status, int((expiry - time.time()) / 86400)
    finally:
        conn.close()


def notify(config, message):
    status, _ = request(config["webhook"], json.dumps({"text": message}).encode())
    if not 200 <= status < 300:
        raise RuntimeError("Alert delivery failed")


STATUS = Path("/var/lib/harbor-status")


def publish(name, result):
    STATUS.mkdir(mode=0o755, exist_ok=True)
    STATUS.chmod(0o755)
    with tempfile.NamedTemporaryFile(mode="w", dir=STATUS, delete=False) as tmp:
        json.dump(result, tmp, separators=(",", ":"))
    Path(tmp.name).chmod(0o644)
    Path(tmp.name).replace(STATUS / name)


def host_checks(config, previous, failures):
    usage = shutil.disk_usage("/")
    disk = round(100 * usage.used / usage.total, 1)
    warn, critical = config.get("diskWarning",85), config.get("diskCritical",95)
    pressure = config.get("memoryWarning",95)
    if not 0 < warn < critical <= 100 or not 0 < pressure <= 100:
        raise ValueError("Invalid resource thresholds")
    if disk >= warn:
        failures.append(f"Disk critical ({critical}%)" if disk >= critical else f"Disk warning ({warn}%)")
    info = {line.split(":")[0]: int(line.split()[1]) for line in Path("/proc/meminfo").read_text().splitlines()}
    memory = round(100 * (1 - info["MemAvailable"] / info["MemTotal"]), 1)
    if memory >= pressure and len(previous) >= 2 and all(r[2] >= pressure for r in previous[-2:]):
        failures.append(f"Memory usage at least {pressure}% for three checks")
    workers = config.get("workers", [])
    if workers:
        try:
            proc = subprocess.run(["/usr/bin/supervisorctl", "status"], capture_output=True, text=True, timeout=12)
            states = {v[0]:v[1] for v in map(str.split, proc.stdout.splitlines()) if len(v) >= 2}
            for worker in workers:
                if states.get(worker) != "RUNNING":
                    failures.append("Worker unavailable: " + worker)
        except (OSError, subprocess.SubprocessError):
            failures.append("Supervisor unavailable")
    for label, path in config.get("schedulers", {}).items():
        marker = Path(path)
        try:
            if marker.is_file() and not marker.is_symlink() and 0 <= time.time()-marker.stat().st_mtime <= 300:
                continue
        except OSError:
            pass
        failures.append("Scheduler overdue: " + label)
    return disk, memory


def configuration_digest(config):
    digest = hashlib.sha256(json.dumps(config, sort_keys=True).encode())
    if config.get("observationEnabled"):
        for pattern in ("nginx/sites-available/*", "nginx/sites-enabled/*", "nginx/forge-conf/**/*.conf",
                        "supervisor/conf.d/*.conf", "crontab", "cron.d/*", "harbor/renewals.json",
                        "letsencrypt/renewal-hooks/deploy/harbor", "systemd/system/harbor-monitor.*"):
            for entry in sorted(Path("/etc").glob(pattern)):
                digest.update(str(entry).encode())
                if entry.is_symlink():
                    digest.update(str(entry.readlink()).encode())
                elif entry.is_file():
                    digest.update(entry.read_bytes())
    return digest.hexdigest()


def healthy_since(config, state, report, now, failed):
    proof = state / "monitor-scope"
    scope = configuration_digest(config)
    changed = not proof.exists() or proof.read_text() != scope
    if changed:
        proof.write_text(scope)
    local = config.get("mode") == "local"
    if failed or (local and not config.get("observationEnabled", False)) or (
            not local and (not config.get("heartbeat") or not config.get("checkLocalBackup", True))):
        return 0
    history = report.get("history", [])
    if changed or not history or not 0 <= now-history[-1][0] <= 900:
        return now
    return report.get("since") or now


def service_checks(config, failures):
    for unit in config.get("services", []):
        if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.@-]*\.(service|timer)", unit):
            raise ValueError("Invalid unit name")
        try:
            ok = subprocess.run(["/usr/bin/systemctl", "is-active", "--quiet", unit], timeout=6).returncode == 0
        except (OSError, subprocess.SubprocessError):
            ok = False
        if not ok:
            failures.append("Inactive unit: " + unit)
    if "certbot.timer" in config.get("services", []):
        result = subprocess.run(["/usr/bin/systemctl", "show", "certbot.service", "-p", "Result", "--value"],
                                capture_output=True, timeout=6, text=True)
        if result.returncode or result.stdout.strip() != "success":
            failures.append("Certbot service failed or unavailable")
    for name in config.get("renewals", []):
        if not re.fullmatch(r"[a-z0-9][a-z0-9.-]+", name):
            raise ValueError("Invalid certificate name")
        path = STATUS / ("tls-" + name + ".json")
        try:
            proof = json.loads(path.read_text())
            with socket.create_connection(("127.0.0.1", 443), timeout=4) as raw:
                with ssl.create_default_context().wrap_socket(raw, server_hostname=name) as conn:
                    served = hashlib.sha256(conn.getpeercert(binary_form=True)).hexdigest()
            if proof.get("failure") or proof.get("fingerprint") != served:
                raise ValueError()
        except (OSError, ValueError, AttributeError):
            failures.append("Renewal verification needed: " + name)


def cpu_percent():
    def ticks():
        values = list(map(int, Path("/proc/stat").read_text().splitlines()[0].split()[1:9]))
        return sum(values), values[3] + values[4]
    first, idle = ticks()
    time.sleep(0.25)
    end, rest = ticks()
    return max(0, min(100, round(100*(1-(rest-idle)/max(1, end-first)), 1)))


def store_samples(state, now, sample, routes, changed, failures):
    conn = sqlite3.connect(state / "monitor.sqlite")
    try:
        with conn:
            conn.execute("CREATE TABLE IF NOT EXISTS samples (at INTEGER PRIMARY KEY, metrics TEXT, routes TEXT)")
            conn.execute("CREATE TABLE IF NOT EXISTS incidents (at INTEGER, failures TEXT)")
            conn.execute("INSERT OR REPLACE INTO samples VALUES(?,?,?)", (now, json.dumps(sample), json.dumps(routes)))
            if changed:
                conn.execute("INSERT INTO incidents VALUES(?,?)", (now, json.dumps(failures)))
            conn.execute("DELETE FROM samples WHERE at < ?", (now-30*86400,))
            conn.execute("DELETE FROM incidents WHERE at < ?", (now-90*86400,))
            stats = conn.execute("""SELECT j.key, count(*), sum(json_extract(j.value,'$[0]')),
                round(avg(json_extract(j.value,'$[1]'))) FROM samples, json_each(routes) j GROUP BY j.key""")
            return {name:[count, successes, latency] for name,count,successes,latency in stats}
    finally:
        conn.close()


def monitor(config, state):
    failures = []
    local = config.get("mode") == "local"
    routes = {}
    checks = {}
    reviews = []
    if not config["routes"] and not config.get("services"):
        raise ValueError("Specify monitored routes")
    # Bound probe concurrency so one slow host cannot stall the whole timer.
    def probe(url):
        start = time.monotonic()
        try:
            status, days = request(url)
            return status, days, round((time.monotonic()-start)*1000)
        except Exception:
            return None

    with ThreadPoolExecutor(max_workers=4) as pool:
        results = pool.map(probe, config["routes"])
    for (url, expected), result in zip(config["routes"].items(), results):
        name = check_url(url).hostname
        if result is None:
            routes[url] = [0, None]
            failures.append(f"{name} unavailable or TLS verification failed")
            continue
        status, days, elapsed = result
        routes[url] = [int(status == expected), elapsed]
        checks[url] = [status, expected]
        if status != expected:
            if (local or config.get("hostChecks")) and status in (301, 302, 303, 307, 308):
                reviews.append(url)
            else:
                failures.append(f"{name} HTTP {status}, expected {expected}")
        if days <= 30:
            severity = "critical" if days <= 7 else "urgent" if days <= 14 else "warning"
            failures.append(f"{name} TLS {severity}, expires in {days} days")
    last = state / "backup-ok"
    if not local and config.get("checkLocalBackup", True) and (not last.is_file() or time.time()-last.stat().st_mtime > 36*3600):
        failures.append("No verified backup in 36 hours")
    if local or config.get("hostChecks"):
        path = STATUS / "monitor.json"
        report = json.loads(path.read_text()) if path.exists() else {}
        history = report.get("history", [])[-287:]
        disk, memory = host_checks(config, history, failures)
        service_checks(config, failures)
        heartbeat = None if local else config.get("heartbeat")
        if heartbeat:
            try:
                if not 200 <= request(heartbeat)[0] < 300:
                    raise RuntimeError()
            except Exception:
                failures.append("External heartbeat failed")
        now = int(time.time())
        since = healthy_since(config, state, report, now, bool(failures or reviews))
        sample = [now, disk, memory, len(failures), cpu_percent(), float(Path("/proc/loadavg").read_text().split()[0])]
        changed = failures != report.get("failures", [])
        stats = store_samples(state, now, sample, routes, changed, failures)
        history.append(sample)
        incidents = report.get("incidents", [])
        if changed:
            incidents.append([now, len(failures)])
        publish("monitor.json", dict(checks=checks, reviews=reviews, history=history, since=since, incidents=incidents[-30:], failures=failures[:50],
                mode="local" if local else "external", observing=bool(config.get("observationEnabled", False)) if local else True,
                heartbeat=bool(heartbeat), workers=len(config.get("workers", [])), services=len(config.get("services", [])),
                renewalHosts=config.get("renewals", []), timerCovered="certbot.timer" in config.get("services", []),
                workerNames=config.get("workers", []), schedulerNames=list(config.get("schedulers", {})),
                serviceNames=config.get("services", []),
                schedulers=len(config.get("schedulers", {})), routes=len(routes),
                routeStats={url:stats[url] for url in routes if url in stats},
                thresholds=[config.get("diskWarning",85),config.get("diskCritical",95),config.get("memoryWarning",95)]))
    if local:
        # Keep the timer operational while incidents are tracked in the status record.
        return
    record = state / "monitor"
    previous = record.read_text() if record.exists() else ""
    current = "\n".join(failures)
    if previous != current or current and time.time() - record.stat().st_mtime > 86400:
        notify(config, current or ("Review configured redirects in Harbor" if reviews else "Harbor checks recovered"))
        record.write_text(current)
    if failures:
        raise RuntimeError("Unresolved monitoring incident")


def snapshot_metadata(snapshot):
    meta = dict(id=snapshot["id"], time=snapshot["time"])
    summary = snapshot.get("summary") or {}
    if "total_bytes_processed" in summary:
        meta["bytes"] = int(summary["total_bytes_processed"])
    if summary.get("backup_start") and summary.get("backup_end"):
        start, end = [datetime.datetime.fromisoformat(summary[k].replace("Z", "+00:00"))
                      for k in ("backup_start", "backup_end")]
        meta["seconds"] = round((end-start).total_seconds(), 1)
    return meta


def report(config, restored=None):
    selectors = ["--host", socket.gethostname(), "--tag", "harbor"]
    def read(*args):
        return json.loads(subprocess.check_output(["restic", *args, *selectors, "--json"]))

    snapshots = sorted(read("snapshots"), key=lambda s: s["time"], reverse=True)
    if not snapshots:
        raise RuntimeError("No matching snapshots")
    usage = read("stats", "--mode", "raw-data")
    path = STATUS / "backup.json"
    previous = json.loads(path.read_text()) if path.exists() else {}
    now = datetime.datetime.now(datetime.timezone.utc).isoformat()
    result = dict(checked=now if not restored else previous.get("checked", ""),
                  bytes=usage["total_size"],
                  snapshots=[snapshot_metadata(s) for s in snapshots[:50]],
                  retention="7 daily · 4 weekly · 6 monthly" if config.get("retention") is True else "Retention managed separately",
                  restored=restored or previous.get("restored", ""),
                  verified=now if restored else previous.get("verified", ""))
    publish("backup.json", result)


def verify(config, state, snapshot):
    if not re.fullmatch("[0-9a-f]{64}", snapshot):
        raise ValueError("Supply the full snapshot ID")
    matches = json.loads(subprocess.check_output(["restic", "snapshots", "--json", "--host",
                        socket.gethostname(), "--tag", "harbor"]))
    if not any(s["id"] == snapshot for s in matches):
        raise ValueError("Unrecognized Harbor snapshot")
    stats = json.loads(subprocess.check_output(["restic", "stats", "--json", "--mode", "restore-size", snapshot]))
    usage = shutil.disk_usage(state)
    if usage.free - int(stats["total_size"]) < max(1024**3, usage.total // 10):
        raise RuntimeError("Insufficient space for verification")
    with tempfile.TemporaryDirectory(dir=state) as target:
        subprocess.run(["restic", "restore", snapshot, "--target", target, "--verify"], check=True)
        for db in config["mysql"]:
            dumps = list(Path(target).rglob(db + ".sql"))
            if not any(p.is_file() and not p.is_symlink() and p.stat().st_size for p in dumps):
                raise RuntimeError("Database dump missing")
        for path in config["paths"]:
            if not (Path(target) / Path(path).relative_to("/")).exists():
                raise RuntimeError("Backup source missing")
    report(config, snapshot)


def retain():
    subprocess.run(["restic", "forget", "--host", socket.gethostname(), "--tag", "harbor",
                    "--group-by", "host", "--keep-daily", "7", "--keep-weekly", "4",
                    "--keep-monthly", "6", "--prune"], check=True)


def backup(config, state):
    paths = [Path(p) for p in config["paths"]]
    if not paths or any(not p.is_absolute() or not p.exists() or p.is_symlink() for p in paths):
        raise ValueError("Missing or unsafe backup path")
    databases = config["mysql"]
    if not all(re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_-]*", db) for db in databases):
        raise ValueError("Invalid database name")
    with tempfile.TemporaryDirectory(dir=state) as folder:
        sources = list(paths)
        for db in databases:
            target = Path(folder) / (db + ".sql")
            with target.open("xb") as stream:
                subprocess.run(["mysqldump", "--single-transaction", "--quick", "--routines",
                                "--set-gtid-purged=OFF", "--events", "--triggers", "--no-tablespaces", db], stdout=stream, check=True)
            if not target.stat().st_size:
                raise RuntimeError("Empty database dump")
            sources.append(target)
        subprocess.run(["restic", "backup", "--quiet", "--tag", "harbor", "--", *sources], check=True)
        subprocess.run(["restic", "check", "--quiet"], check=True)
    if config.get("retention") is True:
        retain()
    report(config)
    (state / "backup-ok").write_text(datetime.datetime.now(datetime.timezone.utc).isoformat())


def main(job):
    state = Path("/var/lib/harbor-continuity")
    if job in ("backup", "verify"):
        with (state / "repository.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            return run_job(job, state)
    return run_job(job, state)


def run_job(job, state):
    config = json.loads(Path("/etc/harbor/continuity.json").read_text())
    if job == "backup":
        try:
            backup(config, state)
        except Exception:
            notify(config, "Harbor backup failed. Review the systemd job.")
            raise
    elif job == "verify":
        verify(config, state, sys.argv[2])
    elif job == "monitor":
        monitor(config, state)
    else:
        raise ValueError("Unknown job")


if __name__ == "__main__":
    try:
        main(sys.argv[1])
    except Exception as error:
        sys.exit("Continuity check failed (" + type(error).__name__ + "). Review the job and alert channel.")
