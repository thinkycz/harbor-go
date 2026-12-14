"""Reviewed removal of a revoked server identity and inactive Forge automation."""
import base64
import collections
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import tempfile


def identity(path):
    item = path.lstat()
    if not stat.S_ISREG(item.st_mode) or item.st_nlink != 1 or path.resolve() != path:
        raise ValueError("Unsafe retirement target")
    return (item.st_dev, item.st_ino, item.st_ctime_ns, item.st_size)


def fingerprint(public):
    fields = public.split()
    if len(fields) < 2 or fields[0] != b"ssh-rsa":
        return ""
    return "SHA256:" + base64.b64encode(hashlib.sha256(base64.b64decode(fields[1], validate=True)).digest()).decode().rstrip("=")


def paired_key(folder, expected):
    public, key = folder/"id_rsa.pub", folder/"id_rsa"
    if not public.exists() or not key.exists():
        return {}
    pair = {p: identity(p) for p in (public, key)}
    if fingerprint(public.read_bytes()) != expected:
        return {}
    # Use the file owner's privileges. Only the derived public identity is compared.
    uid = key.stat().st_uid
    actual = subprocess.check_output(["ssh-keygen","-y","-P","","-f",str(key)],
                                     user=uid, group=key.stat().st_gid, extra_groups=[],
                                     stderr=subprocess.DEVNULL, timeout=5)
    if fingerprint(actual) != expected:
        raise ValueError("Public and private identities differ")
    return pair


def retired_files(home):
    files = {}
    for folder, pattern in [(".forge", r"provision-[0-9]+\.(?:sh|output)"),
                             (".letsencrypt-renew", r"[0-9]+(?:\.out)?")]:
        directory = home/folder
        if directory.is_dir() and directory.resolve() == directory:
            for path in directory.iterdir():
                if re.fullmatch(pattern, path.name):
                    files[path] = identity(path)
    return files


def legacy_aliases(enabled, enrolled):
    roots = collections.defaultdict(list)
    for site in enabled.iterdir():
        if not site.is_symlink() or site.resolve() != enabled.parent/"sites-available"/site.name:
            continue
        config = site.read_text()
        names = re.findall(r"(?m)^\s*server_name\s+([^;]+);", config)
        dirs = re.findall(r"(?m)^\s*root\s+([^;]+);", config)
        if names == [site.name] and len(dirs) == 1 and "/current/" in dirs[0]:
            roots[dirs[0]].append(site)
    matches = {}
    for sites in roots.values():
        replacements = [p for p in sites if p.name in enrolled and
                        re.fullmatch(r"[a-z0-9.-]+",p.name) and not p.name.endswith(".on-forge.com")]
        if len(replacements) == 1:
            for p in sites:
                if re.fullmatch(r"[a-z0-9-]+\.on-forge\.com",p.name) and p.name not in enrolled:
                    matches[p] = replacements[0].name
    return matches


def check_https(host):
    status = execute("curl","-sS","--max-time","8","--resolve",host+":443:127.0.0.1",
                     "-o","/dev/null","-w","%{http_code}","https://"+host+"/up")
    if status != "200":
        raise RuntimeError("Replacement health check failed")


def automation():
    refs = []
    for pattern in ("/etc/cron.d/*", "/etc/crontab", "/var/spool/cron/crontabs/*",
                    "/etc/systemd/system/*.service","/etc/systemd/system/*.timer","/etc/supervisor/conf.d/*.conf",
                    "/etc/letsencrypt/renewal-hooks/*/*"):
        for path in Path("/").glob(pattern[1:]):
            if not path.is_file():
                continue
            if any(re.search(rb"forge\.laravel\.com|forgeapp\.io|\.letsencrypt-renew/|\.forge/provision-|\.ssh/id_rsa\b",
                             line, re.I) for line in path.read_bytes().splitlines() if not line.lstrip().startswith(b"#")):
                refs.append(path.name)
    return sorted(refs)


def checked_dir(path, version):
    fd = os.open(path.parent, os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        info = os.stat(path.name, dir_fd=fd, follow_symlinks=False)
        if (info.st_dev, info.st_ino, info.st_ctime_ns, info.st_size) != version:
            raise ValueError("File changed after review")
        return fd
    except Exception:
        os.close(fd)
        raise


def review(revoke):
    homes = [Path("/root"),Path("/home/forge")]
    secure(Path("/etc/harbor/renewals.json"))
    enrolled = json.loads(Path("/etc/harbor/renewals.json").read_text())
    enabled = Path("/etc/nginx/sites-enabled")
    secure(enabled)
    aliases = legacy_aliases(enabled,enrolled)
    refs = automation()
    files = {}
    for home in homes:
        ssh = home/".ssh"
        for name in ("authorized_keys", "authorized_keys2"):
            f = ssh/name
            if f.exists():
                identity(f)
                keys = [k for k in f.read_bytes().splitlines() if k.strip() and not k.lstrip().startswith(b"#")]
                print(home.name,name,len(keys),"keys. Forge labels",sum(b"forge.laravel.com" in k.lower() for k in keys))
        pub = ssh/"id_rsa.pub"
        if pub.exists():
            identity(pub)
            print(home.name,"default RSA",fingerprint(pub.read_bytes()))
        files.update(retired_files(home))
    print("Forge and default RSA references in automation",len(refs),", ".join(refs[:10]))
    print("Old provisioning and renewal files",len(files))
    for link,host in aliases.items():
        print("Old hostname",link.name,"shares a release with",host)
    if not revoke or refs:
        if refs:
            print("Inspect active references before cleanup.")
        return
    expected = input("Revoked GitHub RSA fingerprint including SHA256 prefix, or leave empty to keep keys · ").strip()
    keys = {}
    if expected:
        require(re.fullmatch(r"SHA256:[A-Za-z0-9/+]{43}",expected),"Invalid fingerprint")
        for home in homes:
            keys.update(paired_key(home/".ssh",expected))
        require(keys,"No matching pair")
    if not files and not keys and not aliases:
        print("No matching files.")
        return
    require(len(aliases)<=1,"Review multiple old hostnames separately")
    for host in aliases.values():
        check_https(host)
    print("Permanently remove these already revoked key files",", ".join(map(str,keys)) or "none",expected)
    print("Move",len(files),"inactive provisioning and renewal files to root-only quarantine. Preserve scheduled logs and active Certbot files.")
    if aliases:
        print("Disable",next(iter(aliases)).name,"and gracefully reload nginx. Keep the site configuration and release files.")
    confirm("Leave all personal SSH access, Harbor deployment keys and Linux accounts in place.")
    require(not automation() and legacy_aliases(enabled,enrolled)==aliases,"Inventory changed")
    for path, version in {**files,**keys}.items():
        require(identity(path)==version,"Target changed")
    folder=Path(tempfile.mkdtemp(prefix="harbor-retired-",dir="/root"))
    moved=[]
    try:
        for path in files:
            dest=folder/path.relative_to("/")
            dest.parent.mkdir(parents=True,exist_ok=True)
            fd=checked_dir(path,files[path])
            try:
                os.rename(path.name,dest,src_dir_fd=fd)
            finally:
                os.close(fd)
            moved.append((path,dest))
        for link in aliases:
            dest=folder/link.name
            link.rename(dest)
            moved.append((link,dest))
            execute("nginx","-t")
            execute("systemctl","reload","nginx")
            check_https(aliases[link])
    except Exception:
        for original,dest in reversed(moved):
            if original.parent.resolve()!=original.parent:
                continue
            fd=os.open(original.parent,os.O_DIRECTORY|os.O_NOFOLLOW)
            try:
                if original.name not in os.listdir(fd):
                    os.rename(dest,original.name,dst_dir_fd=fd)
            finally:
                os.close(fd)
        if aliases:
            execute("nginx","-t")
            execute("systemctl","reload","nginx")
        raise
    for path,version in sorted(keys.items()):
        require(identity(path)==version,"Identity changed")
        fd=checked_dir(path,version)
        try:
            os.unlink(path.name,dir_fd=fd)
        finally:
            os.close(fd)
    print("Removed",len(keys)//2,"revoked RSA pairs. Recovery folder",folder)
    print("Disabled old hostnames",len(aliases),"and isolated files",len(files))
