"""Install a local monitor from the packaged, operator-approved Harbor CLI."""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

def run(*args, check=True):
    return subprocess.run(args, check=check, timeout=280, stdin=subprocess.DEVNULL)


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
    # Directory lock survives atomic replacement of the configuration file.
    fd = os.open("/etc", os.O_DIRECTORY | os.O_RDONLY)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        install_locked(bundle)
    finally:
        os.close(fd)


def install_locked(bundle):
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
    if previous:
        run("systemctl", "stop", timer)
    try:
        if not run("systemctl", "is-active", "--quiet", service, check=False).returncode:
            raise RuntimeError("Monitor is busy")
        check_revision(config, bundle["expected"])
        for path, (data, mode) in files.items():
            write_file(path, data, mode)
        run("systemd-analyze", "verify", str(units/service), str(units/timer))
        run("systemctl", "daemon-reload")
        run("systemctl", "start", service)
        run("systemctl", "enable", "--now", timer)
        run("systemctl", "is-active", timer)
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
