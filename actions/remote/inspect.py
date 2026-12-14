import os
import re
import shutil
import stat
import subprocess
from pathlib import Path

p = args["project"]
root = Path(p["root"])
live = root / "current" if (root / "current").is_symlink() else root
os.environ.update(
    PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
    GIT_TERMINAL_PROMPT="0",
    GIT_SSH_COMMAND="ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no",
)


def output(cmd):
    return subprocess.run(cmd, cwd="/", check=True, capture_output=True, timeout=12, text=True).stdout


def journal_logs(units):
    journal = ["journalctl", "--no-pager", "-n", "100"]
    for unit in units:
        journal.extend(["-u", unit])
    try:
        return output(journal)
    except subprocess.CalledProcessError:
        return output(["sudo", "-n", *journal])


def web_logs(active, directory=Path("/etc/nginx")):
    import hashlib

    if active.parent != root / "releases" or not live.is_symlink() or p["owner"] == "root":
        raise ValueError()
    verify_site(p, True, directory)
    site_id = hashlib.sha256(str(root).encode()).hexdigest()[:16]
    config = (directory / "harbor" / (site_id + ".conf")).read_text()
    units = re.findall(r"^# (harbor-web-[a-f0-9]{32}-[0-7])$", config, re.M)
    if not 1 <= len(units) <= 8 or len(set(units)) != len(units):
        raise ValueError()
    for unit in units:
        info = output(["systemctl", "show", "-p", "User,WorkingDirectory", unit])
        fields = dict(line.split("=", 1) for line in info.splitlines() if "=" in line)
        if fields.get("User") != p["owner"] or fields.get("WorkingDirectory") != str(active):
            raise ValueError()
    return journal_logs([unit + ".service" for unit in units])


def logs(source):
    if source == "application":
        active = live.resolve(strict=True)
        if root.resolve() != root or str(active) != p["settings"].get("current"):
            raise ValueError()
        if active != root and active.parent != root / "releases":
            raise ValueError()
        if p["kind"] == "Laravel Go" or (p["kind"] == "Next.js" and p["settings"].get("static") != "yes"):
            text = web_logs(active)
        elif p["kind"] == "Laravel PHP":
            storage = (active / "storage").resolve(strict=True)
            if storage not in (root / "storage", root / "shared/storage", active / "storage"):
                raise ValueError()
            path = storage / "logs/laravel.log"
            if path.resolve(strict=True) != path:
                raise ValueError()
            with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK), "rb") as f:
                info = os.fstat(f.fileno())
                if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
                    raise ValueError()
                f.seek(max(0, info.st_size - 32768))
                text = f.read(32768).decode(errors="replace")
        else:
            raise ValueError()
    else:
        if p["links"].get(source) != "exclusive":
            raise ValueError()
        kind, unit = source.split(":", 1)
        verify_worker(p, kind, unit)
        if kind == "systemd":
            text = journal_logs([unit])
        elif kind == "supervisor":
            text = output(["sudo", "-n", "supervisorctl", "tail", unit])
        else:
            raise ValueError()
    secret = r'(?i)password|passwd|secret|authorization|cookie|token|key[":= _-]|://[^/ ]+@|bearer |credential|private key|^[A-Z_]+=|^[A-Za-z0-9+/=]{32,}$'
    return "\n".join(
        "[redacted]" if re.search(secret, line) else line[:1000] for line in text.splitlines()[-100:]
    )[-16384:]


def release_inventory():
    directory = root / "releases"
    if (not root.is_absolute() or directory.resolve(strict=True) != directory
            or not live.is_symlink() or root.owner() != p["owner"]):
        raise ValueError()
    current = live.resolve(strict=True)
    if current.parent != directory or str(current) != p["settings"].get("current"):
        raise ValueError()
    rows = []
    for entry in directory.iterdir():
        if len(rows) >= 500:
            raise ValueError()
        if (entry.is_symlink() or not entry.is_dir() or entry.owner() != p["owner"]
                or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}", entry.name)):
            continue
        label = "Live" if entry == current else "Retained"
        rows.append((entry == current, entry.stat().st_mtime_ns, label + " · " + entry.name))
    if not any(row[0] for row in rows):
        raise ValueError()
    return "\n".join(row[2] for row in sorted(rows, reverse=True))


def revision():
    import pwd
    if not p["repo"] or not p["branch"] or p["owner"] == "root":
        raise ValueError()
    prefix = []
    if pwd.getpwuid(os.getuid()).pw_name != p["owner"]:
        prefix = ["runuser","-u",p["owner"],"--"] if os.getuid()==0 else ["sudo", "-n", "-H", "-u", p["owner"], "--"]
    env = {"GIT_TERMINAL_PROMPT": "0", "GIT_SSH_COMMAND": os.environ["GIT_SSH_COMMAND"]}
    env.update(git_environment(p))
    result = output(prefix + ["env", *(k + "=" + v for k, v in env.items()),
                             "git", "-c", "credential.helper=", "ls-remote", "--exit-code", "--heads",
                             "--", p["repo"], "refs/heads/" + p["branch"]]).strip().split()
    if len(result) != 2 or not re.fullmatch(r"[a-f0-9]{40}|[a-f0-9]{64}", result[0]) or result[1] != "refs/heads/" + p["branch"]:
        raise ValueError()
    return result[0]


def check():
    checks = {}
    checks["Release link"] = (
        live.is_symlink()
        and live.resolve().parent == root / "releases"
        and str(live.resolve()) == p["settings"].get("current")
    )
    checks["Ownership"] = live.is_dir() and live.owner() == p["owner"] and p["owner"] != "root"
    checks["Shared environment"] = (
        (root / ".env").is_file()
        or (root / "shared/.env").is_file()
        or p["kind"] not in ["Laravel PHP", "Laravel Go"]
    )
    checks["Shared storage"] = (
        (root / "storage").is_dir() or (root / "shared/storage").is_dir() or p["kind"] != "Laravel PHP"
    )
    php = "php" + p["settings"].get("php", "")
    node=p["settings"].get("node","")
    if re.fullmatch("[1-9][0-9]",node):
        os.environ["PATH"]="/opt/harbor/node-"+node+"/bin:"+os.environ["PATH"]
    manager=p["settings"].get("packageManager")
    if manager in ("pnpm","yarn"):
        folder="yarn-modern" if p["settings"].get("modernYarn")=="yes" else manager
        os.environ["PATH"]="/opt/harbor/"+folder+"/bin:"+os.environ["PATH"]
    tools = {"Laravel PHP": [php, "composer"], "Laravel Go": ["go"], "Next.js": ["node", "npm"]}
    required = tools.get(p["kind"], [])
    if (live / "package.json").is_file() and "npm" not in required:
        required += ["node", "npm"]
    required=[p["settings"].get("packageManager","npm") if item=="npm" else item for item in required]
    checks["Runtime"] = p["kind"] != "Unknown" and all(shutil.which(x) for x in required)
    scripts = "\n".join(p["settings"].get(key, "") for key in ("build", "migrate", "post"))
    if scripts.strip():
        checks["No Forge macros in saved commands"] = not re.search(
            r"\$\{?(FORGE_|CREATE_RELEASE|ACTIVATE_RELEASE|RESTART_QUEUES)", scripts
        )
        if p["kind"] == "Laravel PHP":
            checks["Saved commands use " + php] = php + " artisan" in scripts
    trigger = p["settings"].get("trigger") or "unknown"
    checks["External deployments (operator review) · " + trigger] = trigger in ("paused", "none")
    checks["Git branch"] = False
    try:
        checks["Git branch"] = bool(revision())
    except (OSError, ValueError, subprocess.SubprocessError):
        pass
    proxy = p["kind"] == "Laravel Go" or (p["kind"] == "Next.js" and p["settings"].get("static") != "yes")
    try:
        verify_site(p, proxy)
        checks["Enabled nginx mapping"] = True
    except Exception:
        checks["Enabled nginx mapping"] = False
    for target in [root, root / "releases"]:
        label = "Write access as " + p["owner"] + " · " + str(target)
        checks[label] = subprocess.run(
            ["sudo", "-n", "-u", p["owner"], "--", "test", "-w", str(target)],
            cwd="/", capture_output=True, timeout=5
        ).returncode == 0
    for tool in required:
        try:
            path = shutil.which(tool)
            if path and path.startswith("/opt/harbor/"):
                checks[tool+" · Node.js "+node]=True
                continue
            package = output(["dpkg-query", "-S", str(Path(path).resolve())]).split(":", 1)[0]
            version = output(["dpkg-query", "-W", "-f=${Version}", package]).strip()
            checks[tool + " · installed " + version] = bool(version)
        except Exception:
            checks[tool + " · verify version manually"] = False
    for key, scope in p["links"].items():
        if key.startswith(("systemd:", "supervisor:")):
            try:
                verify_worker(p, *key.split(":", 1))
                checks[key] = scope == "exclusive"
            except Exception:
                checks[key] = False
    try:
        scheme = p["settings"].get("scheme", "https")
        url = (
            scheme
            + "://"
            + p["domain"]
            + p["settings"].get("health", "/up" if p["kind"] == "Laravel Go" else "/")
        )
        port = "443" if scheme == "https" else "80"
        checks["Live health " + url] = output(
            [
                "curl",
                "-qsS",
                "--noproxy",
                "*",
                "--max-time",
                "5",
                "--resolve",
                p["domain"] + ":" + port + ":127.0.0.1",
                "-o",
                "/dev/null",
                "-w",
                "%{http_code}",
                url,
            ]
        ).startswith("2")
    except Exception:
        checks["Live health"] = False
    checks["Confirm independent Git credentials before cutover"] = False
    if p["kind"].startswith("Laravel"):
        checks["Review migration compatibility and backups before executing changes"] = False
    return "\n".join(("OK   " if state else "Review   ") + name for name, state in checks.items())


try:
    readers = {"revision": revision, "readiness": check, "releases": release_inventory}
    source = args["source"]
    result = readers[source]() if source in readers else logs(source)
    print(json.dumps({"text": result or "No recent entries."}))
except Exception:
    print(json.dumps({"text": "Unavailable. Check resource access and project paths."}))
