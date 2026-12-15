"""Install a local monitor from the packaged, operator-approved Harbor CLI."""
import contextlib
import fcntl
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

def run(*args, check=True):
    return subprocess.run(args, check=check, timeout=280, stdin=subprocess.DEVNULL, capture_output=True)


def secure(directory):
    for path in [*reversed(directory.parents), directory]:
        if not path.exists():
            path.mkdir(mode=0o755)
            path.chmod(0o755)
        if path.is_symlink() or not path.is_dir() or path.stat().st_uid or path.stat().st_mode & 0o022:
            raise RuntimeError("Unsafe destination")


def write_file(path, data, mode):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(data)
    Path(f.name).chmod(mode)
    Path(f.name).replace(path)


def check_revision(config, expected):
    actual = hashlib.sha256(config.read_bytes()).hexdigest() if config.exists() else "absent"
    if actual != expected:
        raise RuntimeError("Monitoring changed. Reload live monitoring and review again.")


def install(bundle):
    os.environ.clear()
    os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C", HOME="/root")
    os.umask(0o077)
    with open_directory_lock():
        install_locked(bundle)


@contextlib.contextmanager
def open_directory_lock():
    # Directory lock survives atomic replacement of the configuration file.
    fd = os.open("/etc", os.O_DIRECTORY | os.O_RDONLY)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield
    finally:
        os.close(fd)


def install_locked(bundle, additive=False):
    if os.geteuid():
        raise PermissionError()
    library = Path("/usr/local/lib/harbor")
    config = Path("/etc/harbor/continuity.json")
    units = Path("/etc/systemd/system")
    timer = "harbor-monitor.timer"
    service = "harbor-monitor.service"
    status = Path("/var/lib/harbor-status")
    for directory in [library, config.parent, units, status]:
        secure(directory)
    check_revision(config, bundle["expected"])
    marker = library / ".local-monitor-v1"
    files = {library / key: (bundle[key].encode(), 0o700) for key in ["control.py", "continuity.py"]}
    for unit in [timer, service]:
        files[units/unit] = (bundle[unit].encode(), 0o644)
    files[config] = (json.dumps(bundle["config"]).encode(), 0o600)
    files[marker] = (b"1", 0o600)
    previous = {}
    for path in files:
        if path.is_symlink() or (path.exists() and (not path.is_file() or path.stat().st_uid or path.stat().st_mode & 0o022)):
            raise RuntimeError("Unsafe installed file")
        if path.exists():
            previous[path] = (path.read_bytes(), path.stat().st_mode & 0o777)
    if previous and (marker not in previous or len(previous) != len(files)):
        raise RuntimeError("Existing unmanaged installation. Review manually.")
    if previous and json.loads(config.read_text()).get("mode") != "local":
        raise RuntimeError("Refusing to overwrite an external configuration")
    if not previous and any((units/u).exists() or Path("/usr/lib/systemd/system",u).exists() for u in [timer, service]):
        raise RuntimeError("Unexpected existing units")
    if previous and (run("systemctl", "is-enabled", "--quiet", timer, check=False).returncode or
                     run("systemctl", "is-active", "--quiet", timer, check=False).returncode):
        raise RuntimeError("Existing timer is disabled. Review manually.")
    if additive and previous:
        if json.loads(previous[config][0]) == bundle["config"]:
            run("systemctl", "start", service)
            return
        files = {config: files[config]}
    if previous:
        run("systemctl", "stop", timer)
    try:
        if not run("systemctl", "is-active", "--quiet", service, check=False).returncode:
            raise RuntimeError("Monitor is busy")
        check_revision(config, bundle["expected"])
        for path, (data, mode) in files.items():
            write_file(path, data, mode)
        if not additive or not previous:
            run("systemd-analyze", "verify", str(units/service), str(units/timer))
            run("systemctl", "daemon-reload")
        run("systemctl", "start", service)
        if additive and previous:
            run("systemctl", "start", timer)
        else:
            run("systemctl", "enable", "--now", timer)
        run("systemctl", "is-active", timer)
        if not additive:
            print("Local monitoring installed. Open Monitoring and scan to review incidents.")
    except Exception:
        if not previous:
            run("systemctl", "disable", "--now", timer, check=False)
        for path in files:
            if path == config and (not path.exists() or path.read_bytes() != files[path][0]):
                continue
            if path in previous:
                write_file(path, *previous[path])
            else:
                path.unlink(missing_ok=True)
        run("systemctl", "daemon-reload")
        if previous:
            run("systemctl", "start", timer)
        raise


def site_config(current, domain, route, units, tls):
    import re
    if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*\.[a-z]{2,}", domain):
        raise ValueError("Invalid site")
    cfg = dict(mode="local", routes={}, services=[], workers=[], schedulers={}, renewals=[],
               diskWarning=80, diskCritical=90, memoryWarning=90, observationEnabled=False)
    if current is not None:
        if (set(current) != set(cfg) or current["mode"] != "local"
                or any(type(current[k]) != type(v) for k, v in cfg.items())):
            raise ValueError("Review unmanaged monitoring")
        cfg = json.loads(json.dumps(current))
    if route is not None:
        path, code = route
        if not tls or not re.fullmatch(r"/[A-Za-z0-9_./-]*", path) or not 200 <= code < 300:
            raise ValueError("Expected a healthy HTTPS path")
        url = "https://" + domain + path
        # A conflicting expectation stays visible in the verification result.
        cfg["routes"].setdefault(url, code)
    if tls and domain not in cfg["renewals"]:
        cfg["renewals"].append(domain)
    checks = ["nginx.service", *units] + (["certbot.timer"] if tls else [])
    for unit in checks:
        if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.@-]*\.(service|timer)", unit):
            raise ValueError("Invalid service")
        if unit not in cfg["services"]:
            cfg["services"].append(unit)
    if len(cfg["routes"]) > 64 or len(json.dumps(cfg).encode()) > 16384:
        raise ValueError("Monitoring capacity exceeded")
    return cfg


def monitor_site(bundle, domain, route, units, tls):
    config = Path("/etc/harbor/continuity.json")
    report = Path("/var/lib/harbor-status/monitor.json")
    with open_directory_lock():
        secure(config.parent)
        raw = None
        if os.path.lexists(config):
            if (config.is_symlink() or not config.is_file() or config.stat().st_uid
                    or config.stat().st_mode & 0o022 or config.stat().st_size > 16384):
                raise ValueError("Unsafe monitor configuration")
            raw = config.read_bytes()
        previous = json.loads(raw) if raw is not None else None
        cfg = site_config(previous, domain, route, units, tls)
        bundle.update(config=cfg, expected=hashlib.sha256(raw).hexdigest() if raw is not None else "absent")
        secure(report.parent)
        if os.path.lexists(report) and (report.is_symlink() or not report.is_file() or report.stat().st_uid):
            raise ValueError("Unsafe monitor report")
        before = report.stat().st_mtime_ns if report.is_file() else None
        install_locked(bundle, additive=True)
        if (json.loads(config.read_bytes()) != cfg or report.is_symlink() or not report.is_file()
                or report.stat().st_uid or report.stat().st_mode & 0o022 or report.stat().st_mtime_ns == before):
            raise RuntimeError("Missing new monitoring evidence")
        status = json.loads(report.read_bytes())
        if route is not None:
            path, code = route
            if status["checks"].get("https://" + domain + path) != [code, code]:
                raise RuntimeError("Health route not verified")
        if not set(cfg["services"]).issubset(status["serviceNames"]):
            raise RuntimeError("Service checks missing")
        if tls and (not status["timerCovered"] or domain not in status["renewalHosts"]):
            raise RuntimeError("Certificate checks missing")
        if status["failures"] or status["reviews"]:
            raise RuntimeError("Review active monitoring incidents")
