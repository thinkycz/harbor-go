def verify_worker(project, kind, name):
    import configparser
    import pwd
    import re
    import subprocess
    from pathlib import Path

    if not re.fullmatch(r"[A-Za-z0-9_][\w.:@-]*", name):
        raise ValueError()
    if kind == "systemd":
        if not name.endswith(".service") or name.startswith("harbor-web-"):
            raise ValueError()
        data = subprocess.run(
            ["systemctl", "show", "-p", "User,WorkingDirectory", name],
            capture_output=True,
            check=True,
            text=True,
            timeout=10,
        ).stdout
        fields = dict(line.split("=", 1) for line in data.splitlines() if "=" in line)
        owner = fields["User"]
        directory = fields["WorkingDirectory"]
    elif kind == "supervisor":
        program = name.split(":")[0]
        config = configparser.RawConfigParser()
        config.read("/etc/supervisor/conf.d/" + program + ".conf")
        section = config["program:" + program]
        owner = section["user"]
        directory = section["directory"]
    else:
        raise ValueError()
    if owner != project["owner"] or pwd.getpwnam(owner).pw_uid == 0:
        raise ValueError()
    base = Path(project["root"])
    if (
        not Path(directory).is_absolute()
        or base.resolve() != base
        or not Path(directory).resolve(strict=True).is_relative_to(base)
    ):
        raise ValueError()


def verify_site(project, proxy, directory=None):
    import hashlib
    import re
    from pathlib import Path

    directory = directory or Path("/etc/nginx")
    current = Path(project["root"]) / "current"
    domain = project["domain"]
    site_id = hashlib.sha256(project["root"].encode()).hexdigest()[:16]
    upstream = directory / "harbor" / (site_id + ".conf")
    for link, scope in project["links"].items():
        kind, name = link.split(":", 1)
        if scope != "exclusive" or kind != "nginx" or not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]*", name):
            continue
        path = directory / "sites-available" / name
        if not path.is_file() or (directory / "sites-enabled" / name).resolve() != path:
            continue
        config = re.sub(r"#.*", "", path.read_text())
        if not any(domain in names.split() for names in re.findall(r"server_name\s+([^;]+);", config)):
            continue
        if proxy:
            if not upstream.is_file() or upstream.is_symlink() or str(upstream) not in config:
                continue
        else:
            roots = re.findall(r"\broot\s+([^;]+);", config)
            if not roots or any(
                not Path(x.strip().strip('"')).is_relative_to(current) or ".." in Path(x).parts for x in roots
            ):
                continue
        return hashlib.sha256(config.encode()).digest()
    raise ValueError()


def git_environment(project):
    import pwd
    import re
    import shlex
    import stat
    from pathlib import Path

    name = project.get("settings", {}).get("deployKey", "")
    if not name:
        return {}
    if not re.fullmatch(r"harbor-[A-Za-z0-9_-]{1,64}", name) or not re.fullmatch(
        r"git@[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*:(?:(?!(?:\.{1,2}|\.git)(?:/|$))[A-Za-z0-9_.][A-Za-z0-9_.-]*/)+(?!(?:\.{1,2}|\.git)$)[A-Za-z0-9_.][A-Za-z0-9_.-]*", project["repo"]
    ):
        raise ValueError()
    account = pwd.getpwnam(project["owner"])
    identity = Path(account.pw_dir) / ".ssh" / name
    info = identity.lstat()
    if (not account.pw_uid or info.st_uid != account.pw_uid
            or not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077
            or identity.resolve(strict=True) != identity):
        raise ValueError()
    return {
        "GIT_CONFIG_GLOBAL": "/dev/null",
        "GIT_CONFIG_NOSYSTEM": "1",
        "GIT_SSH_COMMAND": "ssh -F /dev/null -i " + shlex.quote(str(identity))
            + " -o BatchMode=yes -o IdentitiesOnly=yes -o IdentityAgent=none"
            + " -o ControlPath=none -o StrictHostKeyChecking=yes -o UpdateHostKeys=no",
    }
