# Executed over SSH with isolated Python. Return metadata only.
import re
import configparser
import datetime
from pathlib import Path
import socket
import ssl
import time
from urllib.parse import urlsplit

os.environ.update(PATH="/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C")

def restricted(name, fn):
    if args.get("unlocked"):
        results[name] = {"issue": "Requires sudo"}
    else:
        collect(name, fn)


def health():
    def ticks():
        values = list(map(int, Path("/proc/stat").read_text().splitlines()[0].split()[1:9]))
        return sum(values), values[3] + values[4]

    first, idle = ticks()
    ram = dict(re.findall(r"^(MemTotal|MemAvailable):\s+(\d+)", Path("/proc/meminfo").read_text(), re.M))
    fs = os.statvfs("/")
    time.sleep(0.25)
    end, rest = ticks()
    yield dict(
        name=os.uname().nodename,
        arch=os.uname().machine,
        os=re.search(r"^PRETTY_NAME=(.*)", Path("/etc/os-release").read_text(), re.M)[1].strip('"'),
        cpu=str(round(100 * (1 - (rest - idle) / max(1, end - first)))),
        ram=str(round(100 * (1 - int(ram["MemAvailable"]) / int(ram["MemTotal"])))),
        disk=str(round(100 * (1 - fs.f_bavail / fs.f_blocks))),
        load=" ".join(Path("/proc/loadavg").read_text().split()[:3]),
        uptime=str(int(float(Path("/proc/uptime").read_text().split()[0]))),
    )


def managed_go(root=Path("/opt/go1.27.5")):
    binary = root / "bin/go"
    if not binary.is_file() or not os.access(binary, os.X_OK):
        return None
    version = ""
    try:
        with (root / "VERSION").open() as f:
            line = f.readline(64).strip()
        if re.fullmatch(r"go[0-9]+\.[0-9]+(?:\.[0-9]+)?", line):
            version = line[2:]
    except (OSError, UnicodeError):
        pass
    return dict(name="go", state="Installed", path=str(binary), version=version)


def package_candidates():
    names = ["golang-go", "default-mysql-server", "postgresql", "redis-server", "composer", "nodejs", "npm"]
    names.extend("php8." + str(i) + "-fpm" for i in range(1, 7))
    try:
        text = run("apt-cache", "policy", *names)
    except (OSError, subprocess.SubprocessError):
        return {}
    return dict(re.findall(r"^([a-z0-9.+-]+):\n +Installed: .*\n +Candidate: ([0-9][^\s]*)", text, re.M))


def runtime_inventory(items):
    if Path("/opt/go1.27.5/bin/go").is_file():
        yield dict(name="go-1.27.5",state="Installed",version="1.27.5",path="/opt/go1.27.5/bin/go")
    available = package_candidates()
    packages = {"go":"golang-go","mysql":"default-mysql-server","node":"nodejs","psql":"postgresql"}
    units = {"nginx":"nginx","mysql":"mysql","psql":"postgresql","redis-server":"redis-server"}
    seen = set()
    for item in items:
        name = item["name"]
        seen.add(name)
        package = packages.get(name, name)
        if re.fullmatch(r"php8\.[0-9]", name):
            package = name + "-fpm"
            units[name] = package
            item["fpm"] = "yes" if Path("/run/php/" + package + ".sock").is_socket() else "no"
            try:
                item["unit"] = run("systemctl", "show", "-P", "LoadState", package).strip()
                for key, binary in (("extensions", "/usr/bin/"+name), ("fpmExtensions", "/usr/sbin/php-fpm"+name[3:])):
                    modules = run(binary, "-m").lower().splitlines() if Path(binary).exists() else []
                    item[key] = ",".join(sorted(set(x for x in modules if re.fullmatch("[a-z0-9_]+", x))))
                item["modulesChecked"] = "yes"
            except (OSError, subprocess.SubprocessError):
                item["modulesChecked"] = "no"
        if name in units:
            active = subprocess.run(["systemctl", "is-active", units[name]], capture_output=True, text=True, timeout=4)
            item["service"] = active.stdout.strip() or "unknown"
        item["available"] = available.get(package, "")
        if name.startswith("node-") and item.get("path"):
            header = Path(item["path"]).parent.parent / "include/node/node_version.h"
            if header.is_file() and header.stat().st_size < 65536:
                parts = re.findall(r"^#define NODE_(?:MAJOR|MINOR|PATCH)_VERSION\s+(\d+)", header.read_text(), re.M)
                if len(parts) == 3:
                    item["version"] = ".".join(parts)
        if item.get("version") == "Harbor":
            metadata = Path(item["path"]).parent.parent / "package.json"
            if metadata.is_file() and metadata.stat().st_size < 65536:
                version = json.loads(metadata.read_text()).get("version","")
                if re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+",version):
                    item["version"] = version
        yield item
    for package, version in sorted(available.items()):
        if package.startswith("php8.") and package[:-4] not in seen:
            yield dict(name=package[:-4], state="Missing", available=version, version="", path="")


def runtimes():
    yield from runtime_inventory(runtime_tools())


def runtime_tools():
    for binary in Path("/opt/harbor").glob("node-*/bin/node"):
        yield dict(name=binary.parent.parent.name, state="Installed",path=str(binary),version=binary.parent.parent.name[5:])
    for name in ("pnpm","yarn","yarn-modern"):
        binary=Path("/opt/harbor")/name/"bin"/name.split("-")[0]
        if binary.is_file():
            yield dict(name=name,state="Installed",path=str(binary),version="Harbor")
    for name in ("mailpit","meilisearch"):
        versions=[p.name.split("-v",1)[1] for p in Path("/opt/harbor").glob(name+"-v*") if re.fullmatch(name+r"-v[0-9]+\.[0-9]+\.[0-9]+",p.name)]
        yield dict(name=name,state="Installed" if versions else "Missing",version=", ".join(sorted(versions)),path="")

    for tool in [
        "php",
        "go",
        "node",
        "npm",
        "pnpm",
        "yarn",
        "redis-server",
        *sorted(x.name for x in Path("/usr/bin").glob("php8.?") if x.is_file()),
        "composer",
        "git",
        "nginx",
        "certbot",
        "restic",
        "supervisorctl",
        "mysql",
        "psql",
        "systemctl",
        "python3",
        "crontab",
    ]:
        if tool in ("yarn","pnpm") and (Path("/opt/harbor")/tool/"bin"/tool).is_file():
            continue
        if tool == "go" and (managed := managed_go()):
            yield managed
            continue
        binary = shutil.which(tool)
        version = ""
        if binary:
            try:
                package = run("dpkg-query", "-S", str(Path(binary).resolve())).split(":", 1)[0]
                version = run("dpkg-query", "-W", "-f=${Version}", package)
            except (subprocess.CalledProcessError, FileNotFoundError):
                pass
        if binary and tool in ("npm","composer","node"):
            try:
                flags = ["--no-plugins", "--no-scripts"] if tool == "composer" else []
                match = re.search(r"\b(\d+\.\d+\.\d+)", run(binary, *flags, "--version").lstrip("v"))
                if match:
                    version = match[1]
            except (OSError, subprocess.SubprocessError):
                pass
        yield dict(name=tool, state="Installed" if binary else "Missing", path=binary or "", version=version)


def php_socket_version(config, directory=Path("/etc/nginx")):
    # Only follow the fixed Forge site include. Do not expand arbitrary nginx includes.
    config = re.sub(r"#.*", "", config)
    for name in re.findall(r"^\s*include\s+(forge-conf/[0-9]+/site\.conf)\s*;", config, re.M):
        path = directory / name
        try:
            if path.resolve() != path or not path.is_file() or path.stat().st_size > 262144:
                return ""
            config += "\n" + re.sub(r"#.*", "", path.read_text(errors="replace"))
        except OSError:
            return ""
    pools = set(re.findall(r"fastcgi_pass\s+unix:/[\w/.-]*/php(8\.[0-9])-fpm\.sock\s*;", config))
    return next(iter(pools)) if len(pools) == 1 else ""


def sites():
    available = Path("/etc/nginx/sites-available")
    snippets = Path("/etc/nginx/conf.d")
    paths = list(available.iterdir()) if available.is_dir() else []
    if snippets.is_dir():
        paths.extend(p for p in snippets.iterdir() if p.suffix == ".conf")
    for path in sorted(paths):
        if not path.is_file():
            continue
        text = re.sub(r"#.*", "", path.read_text())

        def values(key):
            return list(
                dict.fromkeys(
                    v.strip().strip('"')
                    for v in re.findall(r"(?:^|[;{}])\s*" + key + r"\s+([^;{}]+)", text, re.M)
                )
            )

        if path.parent == snippets and not values("server_name"):
            continue
        php = php_socket_version(text)
        roots = values("root")
        # A challenge location is never a second application document root.
        if len(roots)>1:
            live_roots=[r for r in roots if not r.startswith("/var/www/harbor-acme/")]
            if len(live_roots)==1:
                roots=live_roots
        domains = " ".join(values("server_name"))
        enabled = Path("/etc/nginx/sites-enabled") / path.name
        yield dict(
            name=path.name,
            php=php,
            domains=domains,
            root=roots[0] if len(roots) == 1 else "",
            state="Unverified" if path.parent == snippets else "Enabled" if enabled.resolve() == path.resolve() else "Disabled",
            tls="Yes" if values("ssl_certificate") else "No",
            certificates=" ".join(values("ssl_certificate")),
            review="Verify nginx includes this file" if path.parent == snippets else "Check roots" if len(roots) != 1 else "",
        )


def safe_url(value):
    if re.fullmatch(r"git@[\w.-]+:[\w./-]+", value):
        return value
    url = urlsplit(value)
    if url.scheme in ("ssh", "https") and url.hostname and re.fullmatch(r"/[\w./-]+", url.path):
        return url.scheme + "://" + ("git@" if url.scheme == "ssh" else "") + url.hostname + url.path
    return ""


def runtime_requirement(kind, read):
    try:
        if kind == "Laravel PHP":
            version = json.loads(read("composer.json"))["require"]["php"]
            label = "PHP"
        elif kind == "Laravel Go":
            version = re.search(r"^go\s+([0-9.]+)", read("go.mod"), re.M)[1]
            label = "Go"
        elif kind == "Next.js":
            version = json.loads(read("package.json"))["engines"]["node"]
            label = "Node"
        else:
            return ""
        if isinstance(version, str) and re.fullmatch(r"[0-9vXx.*~^<>=| ,+-]{1,80}",version):
            return label + " " + version
    except (ValueError, KeyError, TypeError):
        pass
    return "Version unspecified"


def shared_path(live, name):
    path = live / name
    if path.is_symlink():
        return str(path.resolve())
    return "Release-local" if path.exists() else "Missing"


def shared_releases(root, live, retained=False):
    # Match the actual shared objects. Never read credentials or application data.
    try:
        directory = root / "releases"
        current = live.resolve(strict=True)
        if current.parent != directory or directory.is_symlink():
            return ""
        storage = (current / "storage").resolve(strict=True)
        env = (current / ".env").resolve(strict=True)
        if (not storage.is_dir() or not env.is_file() or directory in storage.parents
                or directory in env.parents):
            return ""
        if retained:
            checkout = env.parent
            if (checkout.parent != root.parent or checkout == root or storage != checkout/"storage"
                    or env.name != ".env" or checkout.owner() != current.owner()
                    or (root/"shared/storage").resolve(strict=True) != storage
                    or (root/"shared/.env").resolve(strict=True) != env):
                return ""
        elif root not in storage.parents or root not in env.parents:
            return ""
        targets = []
        for i, old in enumerate(directory.iterdir()):
            if i >= 500:
                return ""
            if (old != current and not old.is_symlink() and old.is_dir()
                    and old.owner() == current.owner()
                    and re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,99}", old.name)
                    and (old / "storage").resolve() == storage and (old / ".env").resolve() == env):
                targets.append(old.name)
        return " ".join(sorted(targets))
    except (OSError, RuntimeError, KeyError):
        return ""


def file_generation(live):
    try:
        version = []
        for item in (live/".env",live/"storage",live/"bootstrap/cache/config.php"):
            if not item.exists():
                version.append(None)
            else:
                st=item.stat()
                version.append((st.st_dev,st.st_ino,st.st_mtime_ns if item.name!="storage" else 0))
        return hashlib.sha256(str(version).encode()).hexdigest()
    except OSError:
        return ""


def static_tree(live):
    # Only a self-contained release can be compared with the recovered archive.
    try:
        index = live / "index.html"
        if not index.is_file() or index.is_symlink() or not index.stat().st_size:
            return ""
        digest = hashlib.sha256()
        total = 0
        count = 0
        for folder, dirs, files in os.walk(live, onerror=lambda e: (_ for _ in ()).throw(e)):
            dirs[:] = sorted(d for d in dirs if d != ".git")
            if any((Path(folder)/d).is_symlink() or d in ("storage","node_modules") for d in dirs):
                return ""
            for name in sorted(files):
                f = Path(folder)/name
                if f.is_symlink() or not f.is_file() or name.startswith(".env") or name.endswith((".sqlite",".db",".php")):
                    return ""
                count += 1
                total += f.stat().st_size
                if count > 10000 or total > 128*1024**2:
                    return ""
                digest.update(str(f.relative_to(live)).encode()+bytes(1)+hashlib.sha256(f.read_bytes()).digest())
        return digest.hexdigest()
    except (OSError,ValueError):
        return ""


def projects(bases=None):
    if results.get("nginx", {}).get("issue"):
        raise ValueError()
    candidates = {}
    for site in results.get("nginx", {}).get("items", []):
        root = Path(site["root"])
        if not root.is_absolute():
            continue
        if "current" in root.parts:
            root = Path(*root.parts[:root.parts.index("current")+1])
        elif root.name in ("public", "out", "dist", "build"):
            root = root.parent
        if root.name == "current":
            root = root.parent
        candidates.setdefault(root.resolve(), []).append(site)
    for base in ([Path("/var/www"), Path.home()] if bases is None else bases):
        if not base.exists():
            continue
        for path in base.iterdir():
            if path.is_dir() and ((path / "current").is_symlink() or (path / ".git").is_dir()):
                candidates.setdefault(path.resolve(), [])
    if bases is None:
        for unit in results.get("systemd",{}).get("items",[]):
            owner=unit.get("owner","")
            if not re.fullmatch("[a-z][a-z0-9_]{1,25}",owner) or unit["name"]!="harbor-"+owner+"-web.service":
                continue
            root=Path("/var/www",owner,owner)
            if unit["directory"]!=str(root/"current") or not (root/"current").is_symlink():
                continue
            for site in results["nginx"]["items"]:
                if not site["root"] and site["name"] in site["domains"].split():
                    conf=Path("/etc/nginx/sites-enabled",site["name"])
                    if conf.is_file() and str(root/"current/public") in conf.read_text(errors="replace"):
                        site["root"]=str(root/"current/public")
                        site["review"]=""
                        candidates.setdefault(root,[]).append(site)
    for root, linked in sorted(candidates.items()):
        current = root / "current"
        live = current if current.is_symlink() else root
        if not live.is_dir():
            continue

        def read(name):
            path = live / name
            if path.is_symlink() or not path.is_file() or not path.resolve().is_relative_to(live.resolve()):
                return ""
            with path.open(errors="replace") as f:
                return f.read(65536)

        kind = "Unknown"
        if (live / "artisan").is_file():
            kind = "Laravel PHP"
        elif "go.laravel.com" in read("go.mod"):
            kind = "Laravel Go"
        elif '"next"' in read("package.json"):
            kind = "Next.js"
        elif (live / "index.html").is_file() or any((Path(site["root"]) / "index.html").is_file() for site in linked):
            kind = "Static site"
        remote = re.search(r'\[remote "origin"\]\s*url\s*=\s*([^\n]+)', read(".git/config"))
        branch = read(".git/HEAD").strip()
        revision = branch
        if branch.startswith("ref: refs/heads/"):
            ref = branch[5:]
            revision = ""
            if re.fullmatch(r"refs/heads/[a-zA-Z0-9._/-]+", ref) and ".." not in ref:
                revision = read(".git/" + ref).strip()
                if not revision:
                    revision = next(
                        (line.split()[0] for line in read(".git/packed-refs").splitlines()
                         if line.endswith(" " + ref)), ""
                    )
        active = [site for site in linked if site.get("state") == "Enabled"]
        yield dict(
            php=active[0].get("php", "") if len(active) == 1 and kind == "Laravel PHP" else "",
            name=active[0]["name"] if len(active) == 1 else root.name,
            root=str(root),
            current=str(live.resolve()),
            owner=live.owner(),
            type=kind,
            domains=" ".join(x["domains"] for x in active),
            sites=" ".join(x["name"] for x in active),
            repo=safe_url(remote[1].strip()) if remote else "",
            revision=revision if re.fullmatch(r"[a-f0-9]{40}|[a-f0-9]{64}", revision) else (live.resolve().name.split("-")[-1] if kind=="Laravel Go" and re.fullmatch(r"[0-9]+-[a-f0-9]{12}", live.resolve().name) else ""),
            branch=branch[16:] if branch.startswith("ref: refs/heads/") else "",
            runtime=runtime_requirement(kind,read),
            fileGeneration=file_generation(live),
            staticTree=static_tree(live) if kind=="Static site" else "",
            storagePresent="yes" if (live/"storage").is_dir() else "no",
            storage=shared_path(live,"storage"),
            sharedReleases=shared_releases(root,live),
            retainedReleases=shared_releases(root,live,retained=True),
            databaseGeneration=database_generation(live) if kind=="Laravel PHP" else "",
            environment=shared_path(live,".env"),
            releases="Yes" if current.is_symlink() else "No",
            review="Review mapping" if len(active) != 1 or kind == "Unknown" else "",
        )


def database_generation(live):
    try:
        storage = (live/"storage").resolve()
        if re.fullmatch("storage-hbnew[a-f0-9]{16}",storage.name) and storage.parent==live.parent:
            st = storage.stat()
            cache = (live/"bootstrap/cache/config.php").stat()
            return hashlib.sha256(str(([str(storage),st.st_dev,st.st_ino],cache.st_ino,cache.st_mtime_ns)).encode()).hexdigest()
        stats = [p.stat() for p in (live/".env",live/"bootstrap/cache/config.php")]
        return hashlib.sha256(str([(s.st_ino,s.st_mtime_ns) for s in stats]).encode()).hexdigest()
    except OSError:
        return ""


def systemd():
    installed = {}
    for line in run("systemctl","list-unit-files","--type=service","--no-legend","--no-pager").splitlines():
        parts = line.split()
        if len(parts)>=2 and re.fullmatch(r"[\w@.-]+\.service",parts[0]):
            installed[parts[0]]=parts[1]
    text = run(
        "systemctl",
        "show",
        "--type=service",
        "--all",
        "--property=Id,ActiveState,UnitFileState,WorkingDirectory,User,ActiveEnterTimestamp,NRestarts,Result,ExecMainExitTimestamp",
    )
    for section in text.split("\n\n"):
        fields = dict(line.split("=", 1) for line in section.splitlines() if "=" in line)
        name = fields.get("Id", "")
        if not re.fullmatch(r"[\w@.-]+\.service", name):
            continue
        yield dict(
            name=name,
            state=fields["ActiveState"],
            enabled=installed.pop(name,fields.get("UnitFileState", "")),
            loaded="yes",
            directory=fields.get("WorkingDirectory", ""),
            owner=fields.get("User") or "root",
            changed=fields.get("ActiveEnterTimestamp", ""),
            restarts=fields.get("NRestarts", ""),
            result=fields.get("Result", ""),
            lastExit=fields.get("ExecMainExitTimestamp", ""),
        )
    for name, enabled in sorted(installed.items()):
        yield dict(name=name,enabled=enabled,state="Installed · unloaded",loaded="no")


def supervisor():
    cmd = ["supervisorctl", "status"]
    if not shutil.which(cmd[0]):
        raise FileNotFoundError()
    try:
        out = run("sudo", "-n", *cmd)
    except subprocess.CalledProcessError as e:
        if e.returncode != 3:
            raise
        out = e.stdout
    for line in out.splitlines():
        name, state, *_ = line.split()
        if not re.fullmatch(r"[\w:.-]+", name):
            raise ValueError()
        cfg = configparser.RawConfigParser()
        program = name.split(":")[0]
        if re.fullmatch(r"[\w.-]+", program):
            cfg.read("/etc/supervisor/conf.d/" + program + ".conf")
        info = cfg["program:" + program] if cfg.has_section("program:" + program) else {}
        yield dict(name=name, state=state, autostart=info.get("autostart", "true").lower(), directory=info.get("directory", ""), owner=info.get("user", ""))


def other_crons():
    if results.get("projects", {}).get("issue"):
        raise ValueError()
    owners = {item["owner"] for item in results.get("projects", {}).get("items", [])}
    for owner in sorted(owners - {"root", pwd.getpwuid(os.getuid()).pw_name}):
        if re.fullmatch(r"[a-z_][a-z0-9_-]*", owner):
            yield from crons(account=owner)


def system_crons(table=Path("/etc/crontab"), directory=Path("/etc/cron.d")):
    files = [table] if table.exists() else []
    if directory.exists():
        files.extend(sorted(f for f in directory.iterdir() if re.fullmatch(r"[a-zA-Z0-9_-]+", f.name)))
    for path in files:
        if path.is_symlink() or not path.is_file():
            continue
        for line in path.read_text(errors="replace").splitlines():
            line = line.strip()
            if not line or line.startswith("#") or re.match(r"^\w+\s*=", line):
                continue
            fields = 1 if line.startswith("@") else 5
            parts = line.split(None, fields + 1)
            if len(parts) != fields + 2:
                continue
            owner, command = parts[-2:]
            task = "Custom task"
            if "schedule:run" in command:
                task = "Laravel scheduler"
            elif path.name.startswith("letsencrypt-renew-"):
                task = "Certificate renewal"
            elif "composer" in command:
                task = "Composer"
            elif "apt" in command and "autoremove" in command:
                task = "Package cleanup"
            if task=="Custom task":
                for interval in ("hourly","daily","weekly","monthly"):
                    if "/etc/cron."+interval in command:
                        task=interval.capitalize()+" system maintenance"
                        break
                else:
                    if path.name!="crontab":
                        task=path.name.replace("_"," ").replace("-"," ")
            review = ""
            if task == "Certificate renewal" and owner == "root" and not re.fullmatch(
                    r"/bin/bash\s+/root/\.letsencrypt-renew/[0-9]+", command):
                review = "Review root renewal script location and ownership"
            roots = [r["root"] for r in results.get("projects", {}).get("items", [])
                     if r["root"] + "/" in command]
            yield dict(
                directory=roots[0] + "/" if len(roots) == 1 else "",
                name=path.name + ":" + hashlib.sha256(line.encode()).hexdigest()[:16],
                source=str(path), review=review, schedule=" ".join(parts[:fields]), owner=owner, task=task,
                state="Configured",
            )


def check_binding(context, domain, fingerprint, timeout):
    try:
        with socket.create_connection(("127.0.0.1", 443), timeout=timeout) as sock:
            with context.wrap_socket(sock, server_hostname=domain) as tls:
                served = hashlib.sha256(tls.getpeercert(binary_form=True)).hexdigest()
                return "Verified" if served == fingerprint else "Different certificate"
    except ssl.SSLCertVerificationError as error:
        return "Trust check failed (" + error.verify_message + ")"
    except (OSError, ValueError):
        return "Local TLS unavailable"


def weekly_check(schedule, now):
    match = re.fullmatch(r"(\d{1,2}) (\d{1,2}) \* \* ([0-7])", schedule)
    if not match:
        return ""
    minute, hour, day = map(int, match.groups())
    if minute > 59 or hour > 23:
        return ""
    today = now.replace(hour=hour, minute=minute, second=0, microsecond=0)
    candidate = today + datetime.timedelta(days=(day - now.isoweekday()) % 7)
    if candidate <= now:
        candidate += datetime.timedelta(days=7)
    return candidate.astimezone(datetime.timezone.utc).isoformat()


def evidence(name, default):
    path = Path("/var/lib/harbor-status") / name
    if not path.exists():
        return default
    for part in (path.parent, path):
        st = part.stat()
        if part.is_symlink() or st.st_uid or st.st_mode & 0o022:
            raise PermissionError()
    if not path.is_file() or st.st_size > 65536:
        raise ValueError()
    return json.loads(path.read_text())


def maintenance():
    yield dict(name="System restart", state="Requested" if Path("/run/reboot-required").exists() else "No restart marker")
    for timer in ("apt-daily.timer", "apt-daily-upgrade.timer", "certbot.timer", "harbor-monitor.timer"):
        details = dict(v.split("=", 1) for v in run("systemctl", "show", timer,
                       "-p", "LoadState,ActiveState,NextElapseUSecRealtime").splitlines() if "=" in v)
        yield dict(name=timer, state=details.get("ActiveState") if details.get("LoadState")=="loaded" else "Unavailable",
                   schedule=details.get("NextElapseUSecRealtime", ""))
    if shutil.which("apt"):
        lines = run("apt", "list", "--upgradable").splitlines()
        yield dict(name="Package upgrades", state=str(sum(" [upgradable from:" in l for l in lines))+" in local apt index",
                   review="Ordinary account view only. Check Security with administrator access for Ubuntu patch coverage.")


def apt_security():
    result = security_check("Security versions", cached_security_versions)["state"]
    if result != "Unknown":
        return result
    try:
        check = subprocess.run(["/usr/lib/update-notifier/apt-check"], capture_output=True,
                               timeout=15, check=True, text=True)
        counts = re.fullmatch(r"(\d+);(\d+)", check.stderr.strip())
        if counts:
            return f"{counts[2]} security upgrades among {counts[1]} upgrades reported by apt-check"
    except (OSError, subprocess.SubprocessError):
        pass
    policy = run("apt-cache", "policy")
    if not re.search(r"\ba=[\w.-]+-security(?:,|$)", policy, re.M):
        return "No security suite identified in APT policy"
    upgrades = run("apt", "list", "--upgradable").splitlines()
    candidates = [line.split(" ", 1)[0].split("/", 1)[1] for line in upgrades
                  if " [upgradable from:" in line and "/" in line]
    matches = sum(any(s.endswith("-security") for s in suites.split(",")) for suites in candidates)
    if not matches:
        return "Unknown · no explicit security candidates in apt list"
    return f"{matches} direct security candidates in apt list · superseded fixes uncounted"


def allowed_origins():
    import apt_pkg
    apt_pkg.init()
    rules = apt_pkg.config.value_list("Unattended-Upgrade::Allowed-Origins")
    patterns = apt_pkg.config.value_list("Unattended-Upgrade::Origins-Pattern")
    if not rules and not patterns:
        return "Unknown"
    explicit = sum("-security" in rule for rule in rules + patterns)
    return f"{len(rules) + len(patterns)} origin rules, {explicit} explicitly reference -security"


def update_policy():
    import apt_pkg
    apt_pkg.init()
    config = apt_pkg.config
    if config.find("APT::Periodic::Enable", "1") == "0":
        return "Periodic updates disabled"
    interval = config.find("APT::Periodic::Unattended-Upgrade")
    if interval == "0":
        return "Disabled"
    if interval == "always":
        return "Every timer run"
    if re.fullmatch(r"[1-9][0-9]{0,4}", interval):
        return f"Every {interval} day(s)"
    return "Unknown"


def last_apt_run(unit):
    fields = dict(s.split("=", 1) for s in run("systemctl", "show", unit,
                  "-p", "Result,ExecMainExitTimestamp").splitlines() if "=" in s)
    stamp = fields.get("ExecMainExitTimestamp", "")
    if not stamp or stamp == "n/a":
        return "Unknown"
    return ("Success" if fields["Result"] == "success" else "Unsuccessful") + " · " + stamp


def ubuntu_security():
    locked = not args.get("unlocked")
    if locked:
        source = security_check("Release security source", security_source_status)
        source["review"] = "Limited account view. Unlock and scan before drawing conclusions about missing repositories."
        yield source
    else:
        yield dict(name="Release security source", state="Requires sudo")
    yield security_check("Automatic installation", update_policy)
    yield security_check("Unattended upgrade origins", allowed_origins)
    yield security_check("Last APT list job", lambda: last_apt_run("apt-daily.service"))
    yield security_check("Last APT upgrade job", lambda: last_apt_run("apt-daily-upgrade.service"))
    updates = security_check("Ubuntu security upgrades", apt_security) if locked else dict(name="Ubuntu security upgrades", state="Requires sudo")
    updates["review"] = "Uses cached Ubuntu lists. Excludes third-party fixes. A successful timer job can skip updates."
    yield updates
    for name in ("Security upgrade simulation", "nftables input policy", "AppArmor profiles", "Recent unattended upgrade result"):
        yield dict(name=name, state="Requires sudo", review="Unlock Harbor administrator access and scan again.")


def security():
    yield from ubuntu_security()
    keys = Path.home()/".ssh/authorized_keys"
    if keys.exists():
        if keys.is_symlink() or not keys.is_file() or keys.stat().st_size > 262144:
            raise ValueError()
        if keys.read_text(errors="replace").strip():
            for i, line in enumerate(run("ssh-keygen", "-lf", str(keys), "-E", "sha256").splitlines()):
                fields = line.split()
                if len(fields) >= 2 and re.fullmatch(r"SHA256:[a-zA-Z0-9+/]+", fields[1]):
                    yield dict(name="Authorized key "+str(i+1), fingerprint=fields[1], owner=pwd.getpwuid(os.getuid()).pw_name)
    state = "Not installed"
    if shutil.which("ufw"):
        try:
            state = {"Status: active":"Active", "Status: inactive":"Inactive"}.get(
                run("sudo", "-n", "ufw", "status").splitlines()[0], "Unknown")
        except subprocess.CalledProcessError:
            state = "Requires administrator verification"
    yield dict(name="UFW", state=state, review="Provider firewall rules require a separate console review.")


def monitoring():
    summary = evidence("monitor.json", {})
    if not summary:
        return
    history = summary["history"][-288:]
    stamp, disk, memory, count = history[-1][:4]
    if any(len(r) not in (4, 6) or not all(type(v) in (int, float) for v in r) or
           not 0 < r[0] < 1e11 or not 0 <= r[1] <= 100 or not 0 <= r[2] <= 100 or r[3] < 0 for r in history):
        raise ValueError()
    incidents = summary["incidents"][-30:]
    if any(len(r) != 2 or not all(type(v) is int for v in r) or not 0 < r[0] < 1e11 or r[1] < 0 for r in incidents):
        raise ValueError()
    stale = not 0 <= time.time()-stamp <= 900
    checks = summary.get("checks", {})
    reviews = set(summary.get("reviews", []))
    failures = []
    ambiguous = []
    # Older agents report only the hostname. Never guess which path to edit.
    for message in summary["failures"]:
        match = re.fullmatch(r"([^ ]+) HTTP (301|302|303|307|308), expected ([23][0-9]{2})", str(message))
        if match:
            candidates = [u for u in summary.get("routeStats", {}) if urlsplit(u).hostname == match[1]]
            if len(candidates) == 1:
                reviews.add(candidates[0])
                checks[candidates[0]] = [int(match[2]), int(match[3])]
            else:
                ambiguous.append((match[1], match[2], match[3]))
            count = max(0, count - 1)
            continue
        failures.append(message)
    since = summary.get("since", 0)
    hours = int((stamp-since)//3600) if not stale and not count and not reviews and not ambiguous and 0 < since <= stamp else 0
    yield dict(name="Monitor", checked=str(stamp), disk=str(disk), memory=str(memory),
               state="Stale" if stale else "Degraded" if count else "Needs confirmation" if reviews or ambiguous else "Healthy",
               alerts=str(count),
               history=json.dumps(history), incidents=json.dumps(incidents), healthyHours=str(hours), healthySince=str(since),
               routeHosts=" ".join(sorted(urlsplit(url).hostname for url in summary.get("routeStats", {}))),
               renewalHosts=" ".join(summary.get("renewalHosts", [])), timerCovered="yes" if summary.get("timerCovered") else "no",
               workerNames=" ".join(summary.get("workerNames", [])), schedulerNames=" ".join(summary.get("schedulerNames", [])),
               serviceNames=" ".join(summary.get("serviceNames", [])),
               mode=summary.get("mode", "external"), observing="yes" if summary.get("observing", True) else "no",
               services=str(summary.get("services", 0)), thresholds=json.dumps(summary.get("thresholds", [])),
               heartbeat="Configured" if summary["heartbeat"] else "Missing",
               workers=str(summary["workers"]), schedulers=str(summary["schedulers"]),
               routes=str(summary["routes"]))
    for url, stats in summary.get("routeStats", {}).items():
        target = urlsplit(url)
        if target.scheme != "https" or not target.hostname or target.username or target.query:
            continue
        total, good, latency = stats
        if not 0 <= good <= total or not total:
            raise ValueError()
        actual, expected = checks.get(url, ("", ""))
        yield dict(name=target.hostname+target.path, host=target.hostname, samples=str(total),
                   url=url, observedStatus=str(actual), expectedStatus=str(expected),
                   review="redirect" if url in reviews else "",
                   uptime=str(round(100*good/total, 2)), latency=str(latency) if latency is not None else "")
    for index, (host, status, expected) in enumerate(ambiguous):
        yield dict(name="Redirect "+str(index+1), review="redirect_paths", observedStatus=status,
                   expectedStatus=expected, detail=f"{host} redirects visitors (HTTP {status}). Review the configured paths before changing HTTP {expected}.")
    for index, message in enumerate(failures[:50]):
        critical = re.search(r" HTTP 5[0-9]{2},| TLS critical|unavailable or TLS verification failed|^Inactive unit:", str(message))
        yield dict(name="Incident "+str(index+1), detail=str(message)[:240],
                   severity="critical" if critical else "warning")


def backups():
    summary = evidence("backup.json", {})
    if not summary:
        return
    yield dict(name="Repository", **{k: str(summary.get(k, "")) for k in
                ("checked", "bytes", "retention", "verified", "restored")})
    for snapshot in summary["snapshots"][:50]:
        if not re.fullmatch("[0-9a-f]{64}", snapshot["id"]):
            raise ValueError()
        yield dict(name=snapshot["id"], created=snapshot["time"], bytes=str(snapshot.get("bytes", "")),
                   seconds=str(snapshot.get("seconds", "")))


def renewal_job(cert, jobs):
    ids = set(cert.parts)
    matches = []
    for job in jobs:
        match = re.fullmatch(r"letsencrypt-renew-(?:domain-)?([0-9]+)", Path(job["source"]).name)
        if match and match[1] in ids and job["task"] == "Certificate renewal":
            matches.append(job["source"])
    return "Possible cron job " + matches[0] if len(matches) == 1 else "Unknown"


def certificates():
    directory = Path("/etc/letsencrypt/live")
    if results.get("nginx", {}).get("issue"):
        raise ValueError()
    paths = {}
    if Path("/etc/letsencrypt").exists():
        try:
            folders = run(
                "sudo", "-n", "find", "/etc/letsencrypt", "-mindepth", "2",
                "-maxdepth", "2", "-type", "d", "-path", "/etc/letsencrypt/live/*", "-print",
            )
        except subprocess.CalledProcessError:
            # nginx may still use readable certificates outside Certbot's private directory.
            folders = ""
        for folder in folders.splitlines():
            path = Path(folder)
            paths[path.name] = path / "cert.pem"
    for site in results.get("nginx", {}).get("items", []):
        for raw in site.get("certificates", "").split():
            path = Path(raw)
            if path.parent.parent == directory and path.parent.name in paths:
                continue
            if path.is_absolute():
                paths[raw] = path
    context = ssl.create_default_context()
    budget = 10.0
    for name, cert in paths.items():
        source = cert
        if cert.parent.parent == directory and not os.access(cert, os.R_OK):
            leaf = Path("/var/lib/harbor-status") / ("leaf-" + cert.parent.name + ".pem")
            if leaf.is_file() and all(not p.is_symlink() and p.stat().st_uid == 0
                                      and not p.stat().st_mode & 0o022 for p in (leaf, leaf.parent)):
                source = leaf
        prefix = [] if os.access(source, os.R_OK) else ["sudo", "-n"]
        details = run(
            *prefix,
            "openssl",
            "x509",
            "-noout",
            "-startdate",
            "-enddate",
            "-issuer",
            "-ext",
            "subjectAltName",
            "-in",
            str(source),
        )
        end = re.search(r"notAfter=(.+)", details)[1]
        expires = datetime.datetime.strptime(end, "%b %d %H:%M:%S %Y %Z").replace(
            tzinfo=datetime.timezone.utc
        )
        now = datetime.datetime.now(datetime.timezone.utc)
        issuer = re.search(r"issuer=(.+)", details)
        # OpenSSL 4 can return a different digest when -ext is specified.
        digest = run(*prefix, "openssl", "x509", "-noout", "-sha256", "-fingerprint", "-in", str(source))
        fingerprint = re.search(r"Fingerprint=([0-9A-F:]+)", digest, re.I)[1].replace(":", "").lower()
        bindings = {}
        for site in results.get("nginx", {}).get("items", []):
            if site["state"] != "Enabled":
                continue
            if not any(raw == str(cert) or ("/" not in name and Path(raw).parent == cert.parent)
                       for raw in site.get("certificates", "").split()):
                continue
            for domain in site["domains"].split():
                if domain in bindings or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*\.[a-zA-Z]{2,}", domain):
                    continue
                started = time.monotonic()
                bindings[domain] = (
                    check_binding(context, domain, fingerprint, min(2, budget))
                    if budget > 0 else "Check timed out"
                )
                budget -= time.monotonic() - started
        renewal = renewal_job(cert, results.get("systemCron", {}).get("items", []))
        if "/" not in name:
            try:
                run("sudo", "-n", "test", "-f", "/etc/letsencrypt/renewal/" + name + ".conf")
                renewal = "Certbot config"
                if run("systemctl", "is-active", "certbot.timer") == "active":
                    renewal = "Certbot timer active"
            except subprocess.CalledProcessError:
                pass
        schedule = next((j["schedule"] for j in results.get("systemCron", {}).get("items", [])
                         if renewal == "Possible cron job " + j["source"]), "")
        upcoming = weekly_check(schedule, datetime.datetime.now())
        last, switched, failure, history = "", "", "", []
        if issuer and "cloudflare origin" in issuer[1].lower():
            renewal = "Cloudflare Origin CA"
        names = re.findall(r"DNS:([^,\s]+)", details)
        scheduled, previous, simulation = "", "", ""
        if cert.parent.parent == directory and names and bindings:
            renewal = "Certbot deploy hook"
            upcoming = ""
            try:
                if run("systemctl", "is-active", "certbot.timer") == "active" and run("systemctl", "is-enabled", "certbot.timer") == "enabled":
                    upcoming = run("systemctl", "show", "certbot.timer", "-p", "NextElapseUSecRealtime", "--value")
                    if upcoming not in ("", "n/a"):
                        scheduled = "Enabled"
            except subprocess.CalledProcessError:
                pass
            proofs = []
            for domain in names:
                if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*\.[a-z]{2,}", domain):
                    failure = "Review unsupported certificate name"
                    continue
                if domain not in bindings:
                    started = time.monotonic()
                    bindings[domain] = check_binding(context, domain, fingerprint, min(2, budget)) if budget > 0 else "Check timed out"
                    budget -= time.monotonic() - started
                record = evidence("tls-" + domain + ".json", {})
                if record.get("failure") or record.get("fingerprint") != fingerprint or bindings[domain] != "Verified":
                    failure = domain + " · " + (record.get("failure") or "Missing or mismatched origin evidence")
                proofs.append(record)
            if proofs:
                history = proofs[0].get("history", [])[-12:]
                switched = proofs[0].get("switched", "")
                simulation = min(r.get("simulation", "") for r in proofs)
                events = [r.get("scheduled", {}) for r in proofs]
                if not failure and lineage_proven(proofs, time.time()):
                    last = max(e["at"] for e in events)
                    previous = events[0]["previous"]
                if not scheduled:
                    failure = failure or "Certbot timer unavailable"
                if (expires - now).days <= 14:
                    failure = failure or "Renewal overdue"
        yield dict(
            name=name,
            issued=datetime.datetime.strptime(re.search(r"notBefore=(.+)", details)[1], "%b %d %H:%M:%S %Y %Z").date().isoformat(),
            fingerprint=fingerprint, previousFingerprint=previous, timer=scheduled, simulation=simulation,
            lastRenewal=last, switched=switched, nextCheck=upcoming, renewalFailure=failure, renewalHistory="\n".join(" · ".join(event) for event in reversed(history)),
            expires=expires.date().isoformat(),
            days=str((expires - now).days),
            domains=" ".join(re.findall(r"DNS:([^,\s]+)", details)),
            issuer=issuer[1] if issuer else "",
            renewal=renewal,
            localTLS=" · ".join(domain + " " + state for domain, state in bindings.items()) or "No named binding",
            review="Check local TLS" if any(state != "Verified" for state in bindings.values()) else "",
        )


def database_state(engine):
    postgres = engine == "postgresql"
    client = shutil.which("psql") if postgres else shutil.which("mysql") or shutil.which("mariadb")
    daemon = (list(Path("/usr/lib/postgresql").glob("*/bin/postgres")) if postgres
              else shutil.which("mysqld") or shutil.which("mariadbd"))
    unit = subprocess.run(["systemctl", "show", engine, "-p", "LoadState", "--value"],
                          timeout=5, capture_output=True, text=True)
    if not daemon and unit.stdout.strip() == "not-found":
        return "Unused"
    return "Installed" if client else "Missing client"


def background_helper():
    try:
        probe = subprocess.run(["sudo", "-n", "/usr/bin/python3", "-IB", "-"], input="",
                               capture_output=True, timeout=5, text=True)
        if probe.returncode == 0:
            return dict(name="Management helper", state="Healthy", detail="Background access available")
        if requires_password(probe.stderr):
            return dict(name="Management helper", state="Interactive only",
                        detail="Background scans cannot use the administrator session.")
    except (OSError, subprocess.TimeoutExpired):
        pass
    return dict(name="Management helper", state="Inaccessible",
                detail="The background access check failed.",
                remedy="Check the sudo policy and Python installation.")


def diagnostics():
    yield background_helper()
    for job in ("monitor",):
        timer = "harbor-" + job
        status = subprocess.run(["systemctl", "show", timer + ".timer", "--property=ActiveState,UnitFileState"],
                                capture_output=True, timeout=5, text=True).stdout.splitlines()
        service = subprocess.run(["systemctl", "show", timer + ".service", "--property=Result,ExecMainExitTimestamp"],
                                 capture_output=True, timeout=5, text=True).stdout.splitlines()
        last = next((v.split("=",1)[1] for v in service if v.startswith("ExecMainExitTimestamp=")), "")
        enabled = "ActiveState=active" in status and "UnitFileState=enabled" in status
        healthy = enabled and last and "Result=success" in service
        disabled = not enabled and "UnitFileState=enabled" not in status and "ActiveState=active" not in status
        state = ("Disabled" if disabled else "Waiting for first check" if enabled and not last
                 else "Healthy" if healthy else "Degraded")
        yield dict(name="Harbor " + job, state=state,
                   detail="Monitoring is off" if disabled else "Last job exit " + last if last else "No check recorded this boot",
                   remedy="Verify the monitoring service and timer." if state == "Degraded" else "")
    for engine in ("mysql", "postgresql"):
        state = database_state(engine)
        if state == "Unused":
            results[engine] = {"items": []}
        elif state == "Missing client":
            results[engine] = {"issue": "Database client missing"}
        else:
            restricted(engine, lambda: databases(engine))
        issue = results[engine].get("issue")
        yield dict(name=engine, state="Requires sudo" if issue == "Requires sudo" else "Inaccessible" if issue else "Unused" if state=="Unused" else "Healthy",
                   detail=issue or ("No local server binary or unit detected" if state=="Unused" else "Catalog readable"),
                   remedy="Unlock sudo and select Scan server." if issue == "Requires sudo" else "Verify the local client, database account and sudo policy." if issue else "")
    for key, label, remedy in [
        ("rootCron","Root crontab","Unlock sudo and select Scan server."),
        ("systemCron","System schedules","Check /etc/crontab and /etc/cron.d read permissions."),
        ("nginx","nginx inventory","Review enabled site configuration access."),
        ("supervisor","Supervisor","Check supervisorctl access and configuration."),
        ("certificates","Origin certificates","Check public certificate file permissions."),
    ]:
        issue = results[key].get("issue")
        yield dict(name=label,state="Requires sudo" if issue == "Requires sudo" else "Inaccessible" if issue else "Healthy",detail=issue or "Inventory readable",
                   remedy=remedy if issue else "")


collect("health", health)
if not args.get("healthOnly"):
    for name, fn in [
        ("runtimes", runtimes),
        ("nginx", sites),
        ("systemd", systemd),
        ("projects", projects),
        ("supervisor", supervisor),
        ("cron", crons),
        ("projectCron", other_crons),
        ("systemCron", system_crons),
        ("certificates", certificates),
        ("backups", backups),
        ("monitoring", monitoring),
        ("maintenance", maintenance),
        ("security", security),
    ]:
        collect(name, fn)
    restricted("rootCron", lambda: crons(True))
    collect("diagnostics", diagnostics)
print(json.dumps(results))
