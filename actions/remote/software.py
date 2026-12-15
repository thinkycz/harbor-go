import base64, fcntl, hashlib, json, os, re, shutil, subprocess
from pathlib import Path

os.environ.clear()
os.environ.update(
    PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C", DEBIAN_FRONTEND="noninteractive", HOME="/root"
)
base = "python3 sudo git curl unzip rsync nginx certbot python3-certbot-nginx cron logrotate unattended-upgrades ufw ca-certificates iproute2 xz-utils".split()
packages = {
    "mysql": ["default-mysql-server"],
    "postgresql": ["postgresql"],
    "redis": ["redis-server"],
    "go": ["golang-go"],
    "node": ["nodejs", "npm"],
    "composer": ["composer"],
}
nodes = {
    "22": (
        "22.24.0",
        "2c80687029b236cb3db838be270e061391b6cee0bf32ac9aa303a3f15c405152",
        "d97f6cf3dcda8aac8401ffc168b0e6b6debb387a10816752e40e4bc88de33fa2",
    ),
    "24": (
        "24.24.0",
        "1d72b6c0f94bed300f455af7a57c373b1b899cf6768c51176b336a200db5de31",
        "e18f625c59096773a08eabc889e41a9b44a265478ca3ad36441b66f8216dde17",
    ),
}

managers = {
    "pnpm": (
        "pnpm/-/pnpm-10.34.10.tgz",
        "0/VP2B0ZRYbSINWus5ieYnqjzQrYomFiuuKkpuCkF41emQVtjTP2MDSwYz2pQsf1n4Q7q6Nxapg3qCbJqqAeSg==",
        "pnpm.cjs",
    ),
    "yarn": (
        "yarn/-/yarn-1.22.22.tgz",
        "prL3kGtyG7o9Z9Sv8IPfBNrWTDmXB4Qbes8A9rEzt6wkJV8mUvoirjU0Mp3GGAU06Y0XQyA3/2/RQFVuK7MTfg==",
        "yarn.js",
    ),
    "yarn-modern": (
        "@yarnpkg/cli-dist/-/cli-dist-4.19.0.tgz",
        "jjv4NIPlz974CUxGIdQDuK7mRb1f26BFIdkCkuFcM/64LT9tTRVj7/UqEv9bcB8DKFvtUw680CVo71bEBsHjuA==",
        "yarn.js",
    ),
}


def install_manager(name):
    import tempfile

    asset, checksum, entry = managers[name]
    dest = Path("/opt/harbor") / name
    dest.parent.mkdir(exist_ok=True, parents=True)
    if dest.exists():
        if dest.is_symlink() or (dest / ".digest").read_text() != checksum:
            raise ValueError()
        return
    with tempfile.TemporaryDirectory(dir=dest.parent) as tmp:
        archive = Path(tmp) / "manager.tgz"
        run("curl", "-fsS", "--max-time", "180", "-o", str(archive), "https://registry.npmjs.org/" + asset)
        if hashlib.sha512(archive.read_bytes()).digest() != base64.b64decode(checksum):
            raise ValueError()
        staged = Path(tmp) / "manager"
        staged.mkdir(mode=0o755)
        run("tar", "--no-same-owner", "-xzf", str(archive), "--strip-components=1", "-C", str(staged))
        (staged / "bin" / entry).chmod(0o755)
        (staged / "bin" / name.split("-")[0]).unlink(missing_ok=True)
        (staged / "bin" / name.split("-")[0]).symlink_to(entry)
        (staged / ".digest").write_text(checksum)
        staged.rename(dest)


def run(*cmd):
    return subprocess.run(
        cmd, check=True, stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=900
    ).stdout.strip()


class SetupBlocked(ValueError):
    pass


def progress(name):
    if args.get("progress") and args.get("digest"):
        print(json.dumps(dict(stage=name)), flush=True)


def check_packages():
    if run("dpkg", "--audit"):
        raise SetupBlocked("Package installation is incomplete. Inspect dpkg before reviewing another installation.")


def verify_web():
    run("nginx", "-t")
    for unit in ("nginx", "cron", "certbot.timer", "apt-daily-upgrade.timer"):
        run("systemctl", "is-active", unit)
    run("curl", "--noproxy", "*", "--max-time", "5", "-fsS", "-o", "/dev/null", "http://127.0.0.1/")
    if run("timedatectl", "show", "-p", "NTP", "--value") != "yes":
        raise SetupBlocked("Enable time synchronization before continuing.")


def verify_access():
    run("sshd", "-t")
    effective = set(run("sshd", "-T").splitlines())
    if not {"permitrootlogin no", "passwordauthentication no", "pubkeyauthentication yes",
            "kbdinteractiveauthentication no"}.issubset(effective):
        raise SetupBlocked("SSH policy could not be verified. Keep the current connection open.")
    firewall = run("ufw", "status")
    if "Status: active" not in firewall or any(
        not re.search(r"^" + re.escape(port) + r"/tcp\s+ALLOW\s+Anywhere\s*$", firewall, re.M)
        for port in (args["port"], "80", "443")
    ):
        raise SetupBlocked("Verify the SSH, HTTP and HTTPS firewall rules before continuing.")


def fresh():
    if not Path("/run/systemd/system").is_dir():
        raise SetupBlocked("Existing workloads or unsupported host. Use Connect an existing server.")
    for pattern in (
        "var/www/*",
        "srv/*",
        "home/*/public_html",
        "home/*/apps",
        "etc/nginx/sites-enabled/*",
        "etc/nginx/conf.d/*.conf",
        "var/lib/harbor/projects/*",
        "var/lib/mysql",
        "var/lib/postgresql",
        "var/lib/docker",
        "var/lib/containers",
        "etc/apache2",
        "etc/kubernetes",
        "etc/harbor/continuity.json",
    ):
        for path in Path("/").glob(pattern):
            if path.as_posix() not in ("/var/www/html", "/etc/nginx/sites-enabled/default"):
                raise SetupBlocked("Existing workloads or unsupported host. Use Connect an existing server.")
    for path in Path("/var/www/html").glob("*"):
        if path.name != "index.nginx-debian.html":
            raise SetupBlocked("Existing workloads or unsupported host. Use Connect an existing server.")
    if re.search(
        r"(?:docker|podman|containerd|mysql|postgresql|harbor-web-|apache2|caddy)",
        run("systemctl", "list-units", "--type=service", "--state=running", "--no-legend"),
    ):
        raise SetupBlocked("Existing workloads or unsupported host. Use Connect an existing server.")
    if Path("/etc/nginx/nginx.conf").exists():
        for name in re.findall(r"^\s*server_name\s+([^;]+);", run("nginx", "-T"), re.M):
            if name.strip() != "_":
                raise SetupBlocked("Existing workloads or unsupported host. Use Connect an existing server.")


def resolve(name):
    if name == "base":
        fresh()
        return base
    if re.fullmatch(r"php8\.[0-9]", name):
        return [
            name + "-" + x
            for x in ("cli", "fpm", "mbstring", "xml", "curl", "mysql", "sqlite3", "zip", "intl", "bcmath")
        ] + ["composer"]
    if re.fullmatch(r"php8\.[0-9]-(?:fpm|gd|redis|xml|mbstring|zip|mysql|pgsql|soap|gmp|ldap|imagick)", name):
        return [name]
    return packages[name]


def alternative_mode(link, value):
    name = Path(link).name
    alternative = "/etc/alternatives/" + name
    try:
        lines = run("update-alternatives", "--query", name).splitlines()
        required = {"Name: " + name, "Link: " + link, "Value: " + value, "Alternative: " + value}
        if required.issubset(lines) and os.readlink(link) == alternative and os.readlink(alternative) == value:
            for mode in ("manual", "auto"):
                if "Status: " + mode in lines:
                    return mode
    except (OSError, subprocess.CalledProcessError):
        pass
    return ""


def manual_php(default):
    return bool(re.fullmatch(r"/usr/bin/php8\.[0-9]", default)
                and alternative_mode("/usr/bin/php", default) == "manual" and os.access(default, os.X_OK))


fpm_link = "/run/php/php-fpm.sock"


def existing_pool(unit):
    link = Path(fpm_link)
    if not link.is_symlink() or link.resolve() == link.parent / (unit + ".sock"):
        return "", ""
    value = str(link.resolve())
    if not link.is_socket():
        return "", ""
    mode = alternative_mode(fpm_link, value)
    if not mode or not re.fullmatch(r"/run/php/php8\.\d-fpm\.sock", value):
        raise SetupBlocked("Inspect the existing PHP-FPM socket alternative before adding another pool.")
    return value, mode


def php_build_update(target, package, change):
    # FPM and bundled extensions depend on the exact build of phpX.Y-common.
    suffix = package.partition("-")[2]
    if suffix not in ("cli", "common", "phpdbg", "opcache", "readline", "mbstring", "xml", "curl",
                      "mysql", "sqlite3", "zip", "intl", "bcmath", "gd", "pgsql", "soap",
                      "gmp", "ldap", "bz2", "enchant", "pspell", "snmp", "tidy"):
        return False
    versions = re.match(r"\[([^]]+)\] \((\S+)", change)
    if not versions or not all(v.split(":")[-1].startswith(target[3:] + ".") for v in versions.groups()):
        return False
    try:
        run("dpkg", "--compare-versions", versions[1], "lt", versions[2])
    except subprocess.CalledProcessError:
        return False
    return True


def php_preferences(target, installed, allow_common=False):
    excluded = ["apache2*", "libapache2-*"]
    excluded.extend(f"php8.{i}*" for i in range(10) if f"php8.{i}" != target)
    rules = []
    for package, version in re.findall(r"^(php-common|php-json) installed (\S+)$", installed, re.M):
        if allow_common and package == "php-common":
            continue
        rules.append(f"Package: {package}\nPin: version {version}\nPin-Priority: 1000")
        excluded.append(package)
    rules.append("Package: " + " ".join(excluded) + "\nPin: version *\nPin-Priority: -1")
    return "\n\n".join(rules) + "\n"


def install_packages(apt, flag, cmd, preferences):
    if not preferences:
        return run(*apt, flag, *cmd)
    import tempfile

    # APT still reads preferences.d. Preserve its main preferences file too.
    with tempfile.NamedTemporaryFile() as temporary:
        original = Path("/etc/apt/preferences")
        if original.is_file():
            temporary.write(original.read_bytes() + b"\n\n")
        temporary.write(preferences.encode())
        temporary.flush()
        return run(*apt, "-o", "Dir::Etc::preferences=" + temporary.name, flag, *cmd)


def check_install(simulation, target, default, pinned, allow_common=False):
    current = Path(default).name
    for line in simulation.splitlines():
        if line.startswith("Remv "):
            raise SetupBlocked("Package simulation would remove installed software. Review dependencies.")
        if not line.startswith("Inst "):
            continue
        _, package, change = line.split(maxsplit=2)
        package = package.partition(":")[0]
        if target and package.startswith(("apache2", "libapache2-")):
            raise SetupBlocked("Installation would add Apache. Check PHP-FPM dependencies.")
        runtime = package.partition("-")[0]
        if re.fullmatch(r"php\d+\.\d+", runtime):
            if target and runtime != target:
                raise SetupBlocked("Installation would modify a different PHP runtime. Review package dependencies.")
            if package == runtime + "-cli" and default and not (target and pinned):
                if not re.fullmatch(r"php8\.\d", current) or runtime > current:
                    raise SetupBlocked("A newer PHP CLI could change the default. Manually select the current PHP with update-alternatives --config php before retrying.")
        if not change.startswith("["):
            continue
        if allow_common and pinned and target == "php8.5" and current == "php8.4" and package == "php-common":
            versions = re.match(r"\[(2:[^]]+)\] \((2:\S+)", change)
            if not versions:
                raise SetupBlocked("Cannot verify the shared php-common upgrade.")
            try:
                run("dpkg", "--compare-versions", versions[1], "lt", versions[2])
            except subprocess.CalledProcessError:
                raise SetupBlocked("Only a forward php-common upgrade is supported.")
        elif not (pinned and runtime == target and target != current and php_build_update(target, package, change)):
            raise SetupBlocked("Package simulation would replace installed software. Review dependencies.")
        if run("systemctl", "show", "-P", "ActiveState", target + "-fpm") != "inactive":
            raise SetupBlocked("Package updates could affect a running PHP-FPM pool. Review the target runtime.")


def node_install(major, arch, digest):
    import tempfile

    dest = Path("/opt/harbor/node-" + major)
    dest.parent.mkdir(exist_ok=True, parents=True)
    if dest.exists():
        if run(str(dest / "bin/node"), "-v") != "v" + nodes[major][0]:
            raise ValueError()
        return
    version = "v" + nodes[major][0]
    with tempfile.TemporaryDirectory(dir=dest.parent) as tmp:
        archive = Path(tmp) / "node.tar.xz"
        run(
            "curl",
            "-fsS",
            "--max-time",
            "180",
            "-o",
            str(archive),
            f"https://nodejs.org/dist/{version}/node-{version}-linux-{arch}.tar.xz",
        )
        if hashlib.sha256(archive.read_bytes()).hexdigest() != digest:
            raise ValueError()
        staged = Path(tmp) / "node"
        staged.mkdir(mode=0o755)
        run("tar", "--no-same-owner", "-xJf", str(archive), "--strip-components=1", "-C", str(staged))
        if run(str(staged / "bin/node"), "-v") != version:
            raise ValueError()
        staged.rename(dest)


def protect_access():
    path = Path("/etc/ssh/sshd_config.d/00-harbor.conf")
    run("sshd", "-t")
    run("systemctl", "is-active", "ssh")
    run(
        "systemd-run",
        "--unit=harbor-access-recovery",
        "--on-active=3min",
        "--collect",
        "/bin/sh",
        "-c",
        "unlink /etc/ssh/sshd_config.d/00-harbor.conf; systemctl reload ssh; ufw --force disable",
    )
    with path.open("x") as f:
        f.write(
            "PermitRootLogin no\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nPubkeyAuthentication yes\n"
        )
    effective = run("sshd", "-T").splitlines()
    if not {
        "permitrootlogin no",
        "passwordauthentication no",
        "pubkeyauthentication yes",
        "kbdinteractiveauthentication no",
    }.issubset(effective):
        raise ValueError()
    run("systemctl", "reload", "ssh")
    run("ufw", "--force", "enable")
    if "Status: active" not in run("ufw", "status"):
        raise ValueError()


def setup():
    name = args["software"]
    apply = args.get("digest", "")
    pool, pool_mode = "", ""
    if apply:
        lock = open("/run/harbor-install.lock", "a")
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    arch = run("dpkg", "--print-architecture")
    if arch not in ("amd64", "arm64"):
        raise ValueError()
    if name == "verify-base":
        check_packages()
        verify_access()
        verify_web()
        run("systemctl", "is-active", "harbor-monitor.timer")
        status = json.loads(Path("/var/lib/harbor-status/monitor.json").read_text())
        if not status.get("history") or status.get("failures"):
            raise SetupBlocked("Inspect the first monitoring observation in Software before continuing.")
        return dict(summary="Base services and first monitoring observation verified")
    if name == "recover":
        if (
            not Path("/etc/ssh/sshd_config.d/00-harbor.conf").exists()
            and not Path("/etc/harbor/continuity.json").exists()
        ):
            fresh()
            if run("dpkg", "--audit"):
                raise ValueError()
            return dict(
                summary="Access change was not committed. Review remaining base packages again.",
                digest="pending",
                pending=True,
            )
        if (
            subprocess.run(["systemctl", "is-active", "--quiet", "harbor-access-recovery.timer"]).returncode
            == 0
        ):
            raise ValueError()
        verify_web()
        verify_access()
        if "Status: active" not in run("ufw", "status"):
            raise ValueError()
        for unit in ("nginx", "cron", "certbot.timer", "apt-daily-upgrade.timer"):
            run("systemctl", "is-active", unit)
        if not Path("/etc/ssh/sshd_config.d/00-harbor.conf").is_file() or run("dpkg", "--audit"):
            raise ValueError()
        monitor = Path("/etc/harbor/continuity.json")
        if monitor.exists():
            run("systemctl", "is-active", "harbor-monitor.timer")
        return dict(
            summary="Verify existing base services and complete pending monitoring setup",
            digest="recover",
            monitor=monitor.exists(),
            reboot=Path("/run/reboot-required").exists(),
        )
    if name == "confirm-access":
        verify_access()
        run("systemctl", "is-active", "harbor-access-recovery.timer")
        run("systemctl", "stop", "harbor-access-recovery.timer")
        return dict(summary="Access confirmed")
    if name in managers or name.startswith("node-"):
        for path in (Path("/opt"), Path("/opt/harbor"), Path("/opt/harbor") / name):
            if path.is_symlink() or path.exists() and (path.stat().st_uid or path.stat().st_mode & 0o022):
                raise ValueError()
    if name=="go-1.27.5":
        checksum={"amd64":"174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91",
                  "arm64":"6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb"}[arch]
        go=Path("/opt/go1.27.5")
        if go.exists() or go.is_symlink() or go.parent.is_symlink() or go.parent.stat().st_uid or go.parent.stat().st_mode & 0o022:
            raise SetupBlocked("Check the existing Go toolchain in /opt before continuing.")
        plan=f"Install isolated Go 1.27.5 from go.dev for {arch} in /opt/go1.27.5 · SHA256 {checksum}"
    elif name in managers:
        plan = (
            "Install isolated package manager from registry.npmjs.org/"
            + managers[name][0]
            + " SHA512 "
            + managers[name][1]
        )
    elif name.startswith("node-"):
        major = name[5:]
        version, arm, x64 = nodes[major]
        checksum = arm if arch == "arm64" else x64
        plan = f"Node.js {version} from nodejs.org for {arch} · SHA256 {checksum}"
    elif re.fullmatch(r"start-php8\.[0-9]-fpm", name):
        unit = name[6:]
        if run("systemctl", "show", "-P", "LoadState", unit) != "loaded" or run("systemctl", "show", "-P", "ActiveState", unit) != "inactive":
            raise SetupBlocked("Refresh inventory and check the inactive PHP-FPM unit.")
        pool, pool_mode = existing_pool(unit)
        plan = "Start " + unit + " and verify its socket without changing the default PHP version."
    elif name == "refresh":
        fresh()
        plan = "Refresh distribution package indexes"
    elif name == "reboot":
        if not Path("/run/reboot-required").exists():
            raise ValueError()
        plan = "Reboot and verify a new boot identity"
    else:
        check_packages()
        items = resolve(name)
        if name.startswith("php") and "composer" in items and (Path("/usr/local/bin/composer").is_file() or shutil.which("composer")):
            items.remove("composer")
        apt = ["apt-get", "--no-remove", "--no-install-recommends"]
        default_php = ""
        if name != "base" and Path("/usr/bin/php").exists():
            default_php = str(Path("/usr/bin/php").resolve())
        target = name.partition("-")[0] if name.startswith("php") else ""
        pinned = bool(target and manual_php(default_php))
        if name != "base" and not (pinned and target != Path(default_php).name):
            apt.append("--no-upgrade")
        cmd = ["install", *items]
        preferences = ""
        if target:
            installed = run("dpkg-query", "-W", "-f=${Package} ${db:Status-Status} ${Version}\n")
            preferences = php_preferences(target, installed)
        allow_common = False
        try:
            try:
                simulation = install_packages(apt, "-s", cmd, preferences)
            except subprocess.CalledProcessError:
                if not (pinned and default_php == "/usr/bin/php8.4" and "php8.5-fpm" in items
                        and re.search(r"^php-common installed ", installed, re.M)
                        and re.search(r"^php-json installed ", installed, re.M)):
                    raise
                allow_common = True
                preferences = php_preferences(target, installed, allow_common=True)
                simulation = install_packages(apt, "-s", cmd, preferences)
        except subprocess.CalledProcessError:
            if target:
                raise SetupBlocked(f"No compatible {target} package set without Apache, another PHP runtime or blocked package changes. Check configured repositories for matching builds.")
            raise SetupBlocked("No installable package set. Check dependencies and configured package repositories.")
        if name == "base":
            simulation += "\n" + run(*apt, "-s", "upgrade")
        else:
            check_install(simulation, target, default_php, pinned, allow_common)
            if target and re.search(r"^Inst " + re.escape(target) + r"-fpm[: ]", simulation, re.M):
                pool, pool_mode = existing_pool(target + "-fpm")
        plan = (
            "\n".join(line for line in simulation.splitlines() if line.startswith("Inst "))
            or "Packages already present"
        )
        if allow_common:
            plan += "\nAllow the listed shared php-common upgrade for PHP 8.5 FPM. This affects all PHP installations. Keep php-json pinned and exclude Apache."
        elif preferences:
            plan += "\nUse only " + target + " without Apache or shared PHP upgrades."
        if default_php:
            plan += "\nKeep the current PHP CLI at " + default_php
            if pinned:
                plan += " (manual selection)"
        if name == "base":
            plan += (
                "\nRequire public-key SSH, disable root login after verifying administrator access and enable nginx, cron, Certbot, security updates, monitoring, time sync and UFW for SSH "
                + args["port"]
                + ", HTTP and HTTPS. Timezone "
                + args["timezone"]
            )
            if (
                Path("/etc/ssh/sshd_config.d/00-harbor.conf").exists()
                or not Path("/etc/ssh/sshd_config.d").is_dir()
            ):
                raise ValueError()
            if shutil.which("ufw") and "Status: active" in run("ufw", "status"):
                raise ValueError()
    if pool:
        plan += "\nKeep the default FPM socket at " + pool
        if pool_mode == "auto":
            plan += " (switch php-fpm.sock from automatic to manual selection before starting the new pool)"
    digest = hashlib.sha256((name + plan).encode()).hexdigest()
    if not apply:
        return dict(summary=plan, digest=digest)
    if digest != apply:
        raise SetupBlocked("The installation plan changed. Review current packages and versions again.")
    if pool_mode == "auto":
        run("update-alternatives", "--set", "php-fpm.sock", pool)
    if name.startswith("start-php"):
        progress("Start PHP service")
        run("systemctl", "start", unit)
        run("systemctl", "is-active", unit)
        if not Path("/run/php", unit + ".sock").is_socket():
            raise SetupBlocked("PHP-FPM started without the expected socket. Inspect the pool configuration.")
    elif name == "refresh":
        progress("Refresh package indexes")
        run("apt-get", "update", "--error-on=any")
    elif name == "reboot":
        run("systemd-run", "--on-active=5s", "systemctl", "reboot")
    elif name=="go-1.27.5":
        import tempfile
        with tempfile.TemporaryDirectory(dir="/opt") as folder:
            tar=Path(folder)/"go.tar.gz"
            run("curl","-fsSL","--proto","=https","--max-time","180","-o",str(tar),f"https://go.dev/dl/go1.27.5.linux-{arch}.tar.gz")
            if hashlib.sha256(tar.read_bytes()).hexdigest()!=checksum:
                raise SetupBlocked("Go archive checksum mismatch. Review the download before retrying.")
            run("tar","--no-same-owner","-xzf",str(tar),"-C",folder)
            if "go1.27.5 linux/"+arch not in run(folder+"/go/bin/go","version"):
                raise ValueError()
            (Path(folder)/"go").rename(go)
    elif name in managers:
        install_manager(name)
    elif name.startswith("node-"):
        node_install(major, "arm64" if arch == "arm64" else "x64", checksum)
    else:
        if name == "base":
            progress("Apply reviewed operating system updates")
            run(*apt, "-y", "-o", "Dpkg::Options::=--force-confold", "upgrade")
        progress("Install reviewed dependencies")
        if target:
            os.environ["NEEDRESTART_MODE"] = "l"
        try:
            install_packages(apt, "-y", cmd, preferences)
        finally:
            if default_php and (str(Path("/usr/bin/php").resolve()) != default_php
                                or pinned and not manual_php(default_php)):
                raise SetupBlocked("PHP default changed unexpectedly. Inspect alternatives before continuing.")
        check_packages()
        if name in ("mysql", "redis", "postgresql"):
            run(
                "systemctl",
                "is-active",
                {"mysql": "mysql", "redis": "redis-server", "postgresql": "postgresql"}[name],
            )
            for port in {"mysql": [3306, 33060], "redis": [6379], "postgresql": [5432]}[name]:
                for line in run("ss", "-H", "-ltn", "sport", "=", ":" + str(port)).splitlines():
                    if not line.split()[3].startswith(("127.", "[::1]")):
                        raise ValueError()
        if target and target + "-fpm" in items:
            run("systemctl", "is-active", target + "-fpm")
            if not Path("/run/php", target + "-fpm.sock").is_socket():
                raise SetupBlocked("PHP-FPM started without the expected socket. Inspect the pool configuration.")
        if name == "base":
            progress("Configure time synchronization, nginx and certificate renewal")
            run("timedatectl", "set-timezone", args["timezone"])
            run("timedatectl", "set-ntp", "true")
            run("nginx", "-t")
            run("systemctl", "enable", "--now", "nginx", "cron", "certbot.timer", "apt-daily-upgrade.timer")
            Path("/etc/apt/apt.conf.d/52harbor").write_text(
                'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n'
            )
            verify_web()
            progress("Protect SSH access and configure firewall recovery")
            for port in (args["port"], "80", "443"):
                run("ufw", "allow", port + "/tcp")
            protect_access()
            verify_access()
            for unit in ("nginx", "cron", "certbot.timer", "apt-daily-upgrade.timer"):
                run("systemctl", "is-active", unit)
    if pool and (alternative_mode(fpm_link, pool) != "manual" or not Path(fpm_link).is_socket()):
        raise SetupBlocked("The default PHP-FPM socket changed unexpectedly. Inspect the active pools.")
    return dict(summary="Installation completed", reboot=Path("/run/reboot-required").exists())


try:
    print(json.dumps(setup()))
except SetupBlocked as e:
    print(json.dumps(dict(error=str(e))))
except Exception:
    print(
        json.dumps(
            dict(
                error="Check workloads, firewall, package availability and interrupted installations. Review the current server state before retrying."
            )
        )
    )
