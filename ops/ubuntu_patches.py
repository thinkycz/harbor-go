"""Review a closed set of security upgrades with no service lifecycle operations."""
import apt
import apt_pkg
import shutil

# Skip the boot, session, authentication and service management stacks even if
# individual binaries ship without their own maintainer scripts.
defer_prefixes = (
    "linux-", "grub", "initramfs", "systemd", "libsystemd", "libudev", "udev",
    "openssh", "ssh", "libssh", "libpam", "libnss", "libc6", "libc-bin", "sudo",
    "dbus", "libdbus", "apt", "libapt", "dpkg", "cloud-init", "needrestart",
    "nginx", "apache2", "php", "mysql", "postgresql", "redis", "snapd", "polkit",
    "python3-minimal", "libpython3", "ufw", "iptables", "nftables",
)
scripts = {"preinst", "postinst", "prerm", "postrm", "config"}
sensitive = re.compile(r"(^|/)(etc|boot|systemd|init\.d|cron\.\w+|ssh|pam\.d|modules|dbus-1|nginx|apache2|supervisor)(/|$)")


def eligible(pkg, suite, held):
    if (not pkg.is_installed or not pkg.is_upgradable or pkg.name in held
            or pkg.name.startswith(defer_prefixes) or not pkg.candidate):
        return False
    candidate = pkg.candidate
    if not any(o.trusted and o.origin == "Ubuntu" and o.archive in (suite, suite.removesuffix("-security")+"-updates")
               for o in candidate.origins):
        return False
    if not any(apt_pkg.version_compare(v.version, pkg.installed.version) > 0
               and apt_pkg.version_compare(v.version, candidate.version) <= 0
               and any(o.trusted and o.origin == "Ubuntu" and o.archive == suite for o in v.origins)
               for v in pkg.versions):
        return False
    return not any(sensitive.search(f) for f in pkg.installed_files)


def simulation(options, versions):
    output = execute("apt-get", "-s", *options, "install", *versions)
    require(not re.search(r"^(Remv|Purg) ", output, re.M), "Removal proposed")
    return set(re.findall(r"^Inst ([a-z0-9+.-]+)(?::[a-z0-9-]+)? ", output, re.M))


def closed_set(options, versions):
    # A library upgrade can force a daemon or a new dependency into the transaction.
    if not versions:
        return {}
    try:
        if simulation(options, versions.values()) == set(versions):
            return versions
    except subprocess.CalledProcessError:
        pass
    safe = {}
    for name, spec in versions.items():
        try:
            if simulation(options, [spec]) <= set(versions):
                safe[name] = spec
        except subprocess.CalledProcessError:
            continue
    if len(safe) == len(versions):
        return {}
    if safe:
        return closed_set(options, safe)
    return safe


def archive_safe(path, name):
    current = execute("dpkg-query", "--control-list", name).split()
    if scripts.intersection(current):
        return False
    with tempfile.TemporaryDirectory() as folder:
        execute("dpkg-deb", "--control", path, folder)
        if scripts.intersection(os.listdir(folder)):
            return False
    files = execute("dpkg-deb", "--contents", path)
    return not sensitive.search(files)


def patch_security():
    import platform
    release = platform.freedesktop_os_release()
    require(release.get("ID") == "ubuntu", "Requires Ubuntu")
    suite = release["VERSION_CODENAME"] + "-security"
    require(not execute("dpkg", "--audit"), "Resolve unfinished package configuration first")
    held = {p.split(":")[0] for p in execute("apt-mark", "showhold").splitlines()}
    os.environ.update(DEBIAN_FRONTEND="noninteractive", NEEDRESTART_MODE="l", NEEDRESTART_SUSPEND="1")
    central = ["--only-upgrade", "--no-install-recommends", "--no-remove"]
    with apt.Cache(memonly=True) as cache:
        candidates = {p.name: p.candidate for p in cache if eligible(p, suite, held)}
        for name in list(candidates):
            if scripts.intersection(execute("dpkg-query", "--control-list", name).split()):
                del candidates[name]
        versions = {n: n+"="+v.version for n,v in candidates.items()}
        selected = closed_set(central, versions)
        if not selected:
            print("No closed upgrade set passed preflight. No packages installed.")
            return
        size = sum(candidates[n].size for n in selected)
        require(shutil.disk_usage("/var/cache/apt").free > 3*size + 1024**3, "Insufficient package cache space")
        with tempfile.TemporaryDirectory(dir="/var/cache/apt") as folder:
            options = [*central, "-o", "Dir::Cache::archives="+folder]
            execute("apt-get", "-y", "--download-only", *options, "install", *selected.values(), timeout=600)
            safe = {}
            for path in Path(folder).glob("*.deb"):
                name = execute("dpkg-deb", "-f", path, "Package")
                if name not in selected:
                    continue
                require(hashlib.sha256(path.read_bytes()).hexdigest() == candidates[name].sha256, "Archive mismatch")
                if archive_safe(path, name):
                    safe[name] = selected[name]
            safe = closed_set(central, safe)
            if not safe:
                print("No service-free upgrade set after archive inspection. No packages installed.")
                return
            confirm(f"Upgrade {len(safe)} installed Ubuntu packages with security fixes. No new packages or removals. Service restarts and SSH updates excluded from the plan. Running processes may still need a later restart.\n"+", ".join(sorted(safe)))
            require(not execute("dpkg", "--audit") and simulation(options, safe.values()) == set(safe), "Plan changed")
            execute("apt-get", "-y", "--no-download", *options, "install", *safe.values(), timeout=900)
            require(not execute("dpkg", "--audit"), "Check package configuration")
            for name in safe:
                require(execute("dpkg-query", "-W", "-f=${Version}", name) == candidates[name].version, "Package version mismatch")
            print(f"Verified {len(safe)} upgrades. No service restart requested.")
