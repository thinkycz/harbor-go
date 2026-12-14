"""Fixed inventory reads shared by the SSH scanner and unlocked sudo session."""
import datetime
from pathlib import Path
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


def security_check(name, read):
    try:
        return dict(name=name, state=read())
    except (OSError, ValueError, KeyError, TypeError, AttributeError, ImportError,
            RuntimeError, SystemError, subprocess.SubprocessError):
        return dict(name=name, state="Unknown", review="Check tool availability and read permissions.")


def input_policy():
    entries = json.loads(run("/usr/sbin/nft", "-j", "list", "ruleset"))["nftables"]
    chains = [row["chain"] for row in entries if row.get("chain", {}).get("hook") == "input"
              and row["chain"].get("family") in ("inet", "ip", "ip6")]
    if not chains:
        return "No IP input base chains"
    return f"{len(chains)} input chains, {sum(c.get('policy') == 'drop' for c in chains)} default drop"


def apparmor_profiles():
    profiles = json.loads(run("/usr/sbin/aa-status", "--json"))["profiles"]
    modes = list(profiles.values())
    return f"{len(modes)} profiles, {modes.count('enforce')} enforcing, {modes.count('complain')} complain"


def upgrade_history():
    path = "/var/log/unattended-upgrades/unattended-upgrades.log"
    with open(path, "rb", opener=lambda p, flags: os.open(p, flags | os.O_NOFOLLOW | os.O_NONBLOCK)) as log:
        log.seek(max(0, os.fstat(log.fileno()).st_size - 131072))
        lines = log.read(131072).decode(errors="replace").splitlines()
    for line in reversed(lines):
        stamp = re.match(r"^(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)", line)
        if not stamp:
            continue
        if "All upgrades installed" in line:
            return "Installed updates · " + stamp[1]
        if "No packages found that can be upgraded unattended" in line:
            return "No eligible updates · " + stamp[1]
        if " ERROR " in line:
            return "Error · " + stamp[1]
    return "Unknown"


def pending_security(cache, compare):
    pending = []
    for package in cache:
        if not package.is_installed:
            continue
        if any(compare(version.version, package.installed.version) > 0
               and any(origin.trusted and origin.origin in ("Ubuntu", "UbuntuESM", "UbuntuESMApps")
                       and (origin.archive or "").endswith("-security") for origin in version.origins)
               for version in package.versions):
            pending.append(package)
    return pending


def security_updates(cache, compare):
    return f"{len(pending_security(cache, compare))} installed packages with newer security versions in local lists"


def cached_security_versions():
    import apt
    import apt_pkg
    with apt.Cache(memonly=True) as cache:
        indexes = [f for f in cache._cache.file_list
                   if (f.archive or "").endswith("-security") and f.origin == "Ubuntu"]
        if not indexes:
            return "Unknown"
        newest = max(Path(f.filename).stat().st_mtime for f in indexes)
        stamp = datetime.datetime.fromtimestamp(newest, datetime.timezone.utc)
        return security_updates(cache, apt_pkg.version_compare) + stamp.strftime(" · newest index dated %Y-%m-%d %H:%M UTC")


def security_source_status():
    import apt_pkg
    apt_pkg.init()
    sources = apt_pkg.SourceList()
    sources.read_main_list()
    release = re.search(r'^VERSION_CODENAME=["\x27]?([a-z0-9]+)', Path("/etc/os-release").read_text(), re.M)
    if not release:
        return "Unknown"
    suite = release[1] + "-security"
    configured = any(entry.dist == suite for entry in sources.list)
    lists = Path(apt_pkg.config.find_dir("Dir::State::lists"))
    cached = any("_dists_" + suite + "_" in path.name and "_Packages" in path.name for path in lists.iterdir())
    return f"{suite} source {'found' if configured else 'not found'}, package index {'present' if cached else 'not found'}"


def skipped_updates(skipped):
    if not skipped:
        return ""
    holds = set(run("/usr/bin/apt-mark", "showhold").splitlines())
    reasons = []
    for package in skipped[:10]:
        name = package.name
        if name in holds:
            reason = "held"
        elif not package.is_upgradable:
            reason = "no newer policy candidate"
        else:
            try:
                preview = run("/usr/bin/apt-get", "-s", "install", "--only-upgrade", name)
                additions = re.findall(r"^Inst ([a-z0-9+.:_-]+) \(", preview, re.M)
                if re.search(r"^Remv ", preview, re.M):
                    reason = "resolver proposes removals"
                elif additions:
                    reason = "requires new packages " + ", ".join(additions[:4])
                else:
                    reason = "explicit upgrade simulation needs review"
            except subprocess.SubprocessError:
                reason = "explicit upgrade simulation failed"
        reasons.append(name + " · " + reason)
    return ". Not selected · " + " / ".join(reasons)


def simulated_security():
    import apt
    import apt_pkg
    simulation = run("/usr/bin/apt-get", "-s", "--no-remove", "upgrade")
    selected = set(re.findall(r"^Inst ([a-z0-9+.-]+)(?::[a-z0-9-]+)? ", simulation, re.M))
    with apt.Cache(memonly=True) as cache:
        if not any((f.archive or "").endswith("-security") and f.origin == "Ubuntu" for f in cache._cache.file_list):
            return "Unknown"
        packages = pending_security(cache, apt_pkg.version_compare)
        planned = [p for p in packages if p.name in selected and p.candidate and
                   apt_pkg.version_compare(p.candidate.version, p.installed.version) > 0]
        groups = {
            "kernel": ("linux-",),
            "crypto": ("openssl", "libssl", "libgnutls", "ca-certificates"),
            "system": ("libc6", "systemd", "libsystemd", "apt", "sudo"),
            "web and database": ("nginx", "mysql", "postgresql", "php", "redis"),
            "SSH": ("openssh-",),
        }
        summary = ", ".join(f"{label} {sum(p.name.startswith(prefixes) for p in planned)}"
                            for label, prefixes in groups.items())
        skipped = [p for p in packages if p not in planned]
        return f"{len(planned)} of {len(packages)} security-related packages selected by simulated upgrade. Selected groups · {summary}" + skipped_updates(skipped)


def protected_security():
    policy = security_check("nftables input policy", input_policy)
    if policy["state"] != "Unknown":
        policy["review"] = "Default policies alone cannot establish effective filtering or legacy iptables coverage."
    yield policy
    yield security_check("AppArmor profiles", apparmor_profiles)
    yield security_check("Recent unattended upgrade result", upgrade_history)

    yield security_check("Release security source", security_source_status)
    yield security_check("Ubuntu security upgrades", cached_security_versions)
    yield security_check("Security upgrade simulation", simulated_security)
