"""Ubuntu archive maintenance. Never install packages or modify existing sources."""
import apt_pkg
import platform

keyring = Path("/usr/share/keyrings/ubuntu-archive-keyring.gpg")
source_dir = Path("/etc/apt/sources.list.d")
target = source_dir / "harbor-ubuntu-security.sources"


def source_plan():
    release = platform.freedesktop_os_release()
    require(release.get("ID") == "ubuntu", "Requires Ubuntu")
    code = release["VERSION_CODENAME"]
    require(re.fullmatch("[a-z]+", code), "Invalid release")
    arch = execute("dpkg", "--print-architecture")
    require(arch in ("arm64", "amd64"), "Unsupported architecture")
    suite = code + "-security"
    apt_pkg.init()
    sources = apt_pkg.SourceList()
    sources.read_main_list()
    if any(entry.dist == suite for entry in sources.list):
        return suite, arch, ""
    require(any(entry.dist == code for entry in sources.list), "Base Ubuntu archive missing")
    require(Path(apt_pkg.config.find_dir("Dir::Etc::sourceparts")) == source_dir, "Custom source directory")
    secure(source_dir)
    secure(keyring)
    require(not target.exists() and not target.is_symlink(), "Review the existing source file")
    mirror = "ports.ubuntu.com/ubuntu-ports" if arch == "arm64" else "security.ubuntu.com/ubuntu"
    return suite, arch, (f"Types: deb\nURIs: https://{mirror}\nSuites: {suite}\n"
                         f"Components: main restricted universe multiverse\nArchitectures: {arch}\nSigned-By: {keyring}\n")


def security_summary(suite, arch):
    import apt
    sources = apt_pkg.SourceList()
    sources.read_main_list()
    with apt.Cache(memonly=True) as cache:
        require(any(f.origin == "Ubuntu" and f.archive == suite and f.component == "main"
                    and f"_binary-{arch}_Packages" in f.filename
                    and (index := sources.find_index(f)) and index.is_trusted
                    for f in cache._cache.file_list), "No trusted Ubuntu security index")
        pending = []
        for pkg in cache:
            if not pkg.is_installed:
                continue
            if any(apt_pkg.version_compare(v.version, pkg.installed.version) > 0 and
                   any(o.trusted and o.origin == "Ubuntu" and o.archive == suite for o in v.origins)
                   for v in pkg.versions):
                pending.append(pkg.name)
    print(f"Verified {suite} for {arch}. Installed packages with newer Ubuntu security versions: {len(pending)}.")
    if pending:
        print("Packages for review: " + ", ".join(sorted(pending)[:100]))
    print("Third-party and extended support archives excluded. No packages installed.")


def refresh_security():
    suite, arch, content = source_plan()
    summary = f"Add {target} with the following content\n{content}" if content else f"Keep existing {suite} source for {arch}."
    confirm(summary + "\nRefresh APT metadata for all configured sources and check Ubuntu security updates. No package installation or SSH changes.")
    require((suite, arch, content) == source_plan(), "Sources changed during review")
    created = None
    try:
        if content:
            with target.open("x") as stream:
                created = os.fstat(stream.fileno())
                stream.write(content)
                stream.flush()
                os.fchmod(stream.fileno(), 0o644)
                os.fsync(stream.fileno())
        execute("apt-get", "--error-on=any", "update", timeout=300)
        security_summary(suite, arch)
    except Exception:
        if created and target.exists() and os.path.samestat(created, target.lstat()) and target.read_text() == content:
            target.unlink()
        raise
