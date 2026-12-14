"""Shared by provisioning and reviewed service operations."""

import base64, hashlib, json, os, re, secrets, socket, subprocess, time
from pathlib import Path
import urllib.request

releases = {
    "mailpit": (
        "v1.35.1",
        "f4c0d62fcb32faa9747037990dc7667a255224055c9ed482511448fd85e94e20",
        "50d1fbf5d9bb63c0eb283ec6061ae3bbe22ad37ec18115687303355514730874",
    ),
    "meilisearch": (
        "v1.60.1",
        "26c0be1309175050ce9b4d86b0f7653575af77595c1c4504a9892c1d1ecf7a27",
        "c5a527e4b6eef3e1e31d557439388669711a4443f978899349cb50d8a47772a1",
    ),
}


def command(*args):
    return subprocess.run(
        args, capture_output=True, check=True, text=True, timeout=120, stdin=subprocess.DEVNULL
    ).stdout.strip()


def binary(name):
    import tempfile, tarfile

    version, x64, arm = releases[name]
    arch = command("dpkg", "--print-architecture")
    digest = {"amd64": x64, "arm64": arm}[arch]
    if name == "mailpit":
        asset = f"axllent/mailpit/releases/download/{version}/mailpit-linux-{arch}.tar.gz"
    else:
        asset = f"meilisearch/meilisearch/releases/download/{version}/meilisearch-linux-" + (
            "aarch64" if arch == "arm64" else arch
        )
    folder = Path("/opt/harbor")
    folder.mkdir(exist_ok=True)
    target = folder / (name + "-" + version)
    if folder.is_symlink() or folder.stat().st_uid or folder.stat().st_mode & 0o022:
        raise ValueError()
    if target.exists():
        if target.is_symlink() or target.stat().st_uid or target.stat().st_mode & 0o022:
            raise ValueError()
        if (
            hashlib.sha256(target.read_bytes()).hexdigest()
            != target.with_name(target.name + ".sha256").read_text()
        ):
            raise ValueError()
        return target
    with tempfile.TemporaryDirectory(dir=folder) as temp:
        path = Path(temp) / "download"
        command(
            "curl",
            "-fsSL",
            "--proto",
            "=https",
            "--max-time",
            "110",
            "-o",
            str(path),
            "https://github.com/" + asset,
        )
        if hashlib.sha256(path.read_bytes()).hexdigest() != digest:
            raise ValueError()
        if name == "mailpit":
            with tarfile.open(path) as archive:
                payload = archive.extractfile("mailpit").read()
            path.write_bytes(payload)
        target.with_name(target.name + ".sha256").write_text(hashlib.sha256(path.read_bytes()).hexdigest())
        path.chmod(0o755)
        path.rename(target)
    return target


def private_file(path, value):
    if path.exists():
        if path.is_symlink() or path.read_text() != value:
            raise ValueError()
        return
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as f:
        f.write(value)


def ports(count):
    sockets = []
    try:
        for _ in range(count):
            sock = socket.socket()
            sock.bind(("127.0.0.1", 0))
            sockets.append(sock)
        return [s.getsockname()[1] for s in sockets]
    finally:
        for sock in sockets:
            sock.close()


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError()


def api(info, path, method="GET", payload=None, app=False):
    auth = "Bearer " + info.get("app" if app else "key", "")
    if info["name"] == "mailpit":
        auth = "Basic " + base64.b64encode(("harbor:" + info["key"]).encode()).decode()
    request = urllib.request.Request(
        "http://127.0.0.1:" + str(info["port"]) + path,
        headers={"Authorization": auth, "Content-Type": "application/json"},
        method=method,
        data=json.dumps(payload).encode() if payload is not None else None,
    )
    with urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect()).open(
        request, timeout=4
    ) as response:
        if method == "DELETE":
            return {}
        return json.loads(response.read(2**20) or b"{}")


def verify_port(unit, port):
    pid = command("systemctl", "show", "-P", "MainPID", unit)
    listener = command("ss", "-H", "-ltnp", "sport", "=", ":" + str(port))
    if (
        pid == "0"
        or len(listener.splitlines()) != 1
        or "pid=" + pid + "," not in listener
        or listener.split()[3] != "127.0.0.1:" + str(port)
    ):
        raise ValueError()


def verify_mail(info):
    import smtplib
    from email.message import EmailMessage

    msg = EmailMessage()
    msg["From"] = "harbor@example.invalid"
    msg["To"] = "test@example.invalid"
    msg["Subject"] = "Harbor " + secrets.token_hex(12)
    msg.set_content("Delivery test")
    with smtplib.SMTP("127.0.0.1", info["smtp"], timeout=5) as client:
        client.login("harbor", info["smtpKey"])
        client.send_message(msg)
    for _ in range(10):
        for item in api(info, "/api/v1/messages")["messages"]:
            if item["Subject"] == msg["Subject"]:
                api(info, "/api/v1/messages", "DELETE", {"IDs": [item["ID"]]})
                return
        time.sleep(0.2)
    raise ValueError()


def search_command(exe):
    import tempfile

    if tuple(map(int, os.confstr("CS_GNU_LIBC_VERSION").split()[1].split("."))) >= (2, 39):
        return str(exe)
    # Older hosts use a private loader. No package scripts, global linker changes or APT sources.
    arch = command("dpkg", "--print-architecture")
    target, loader, checksum = {
        "arm64": ("aarch64", "ld-linux-aarch64.so.1", "0966fc3da1a26cc57647c68b5736f791b6e7eb498173a7993f63b6c89b4ed4f5"),
        "amd64": ("x86_64", "ld-linux-x86-64.so.2", "b59b0625cd1a791375d40dab23a4d5d3d0641e3d0a773501becdc3725b7f99cf"),
    }[arch]
    version = "2.41-12+deb13u5"
    folder = exe.parent / ("meili-libc-" + version)
    if not folder.exists():
        with tempfile.TemporaryDirectory(dir=exe.parent) as tmp:
            package = Path(tmp) / "libc6.deb"
            command("curl", "-fsSL", "--proto", "=https", "--max-time", "90", "-o", str(package),
                    f"https://deb.debian.org/debian/pool/main/g/glibc/libc6_{version}_{arch}.deb")
            if hashlib.sha256(package.read_bytes()).hexdigest() != checksum:
                raise ValueError()
            command("dpkg-deb", "--extract", str(package), tmp + "/extract")
            libs = Path(tmp) / "extract/usr/lib" / (target + "-linux-gnu")
            staged = Path(tmp) / "runtime"
            staged.mkdir(mode=0o755)
            for name in (loader, "libc.so.6", "libm.so.6"):
                path = staged / name
                path.write_bytes((libs / name).read_bytes())
                path.chmod(0o755)
            staged.rename(folder)
    for path in (folder, folder / loader, folder / "libc.so.6", folder / "libm.so.6"):
        if path.is_symlink() or path.stat().st_uid or path.stat().st_mode & 0o022:
            raise ValueError()
    return f"{folder / loader} --library-path {folder} {exe}"


def install_service(meta, owner, name):
    exe = binary(name)
    unit = "harbor-" + owner + "-" + name + ".service"
    state = "harbor-" + hashlib.sha256(unit.encode()).hexdigest()[:16]
    receipt = meta / (name + ".json")
    if not receipt.exists():
        reserved = set()
        for other in meta.parent.glob("*/*.json"):
            if other.name in ("mailpit.json", "meilisearch.json"):
                saved = json.loads(other.read_text())
                reserved.update((saved["port"], saved["smtp"]))
        for _ in range(32):
            port, smtp = ports(2)
            if not reserved.intersection((port, smtp)):
                break
        else:
            raise ValueError()
        private_file(
            receipt,
            json.dumps(
                dict(
                    name=name, port=port, smtp=smtp, key=secrets.token_hex(32), smtpKey=secrets.token_hex(24)
                )
            ),
        )
    info = json.loads(receipt.read_text())
    url = "127.0.0.1:" + str(info["port"])
    if name == "mailpit":
        private_file(meta / "smtp", "harbor:" + info["smtpKey"] + "\n")
        private_file(meta / "ui", "harbor:" + info["key"] + "\n")
        config = f"""LoadCredential=smtp:{meta}/smtp
LoadCredential=ui:{meta}/ui
ExecStart={exe} --listen {url} --smtp 127.0.0.1:{info["smtp"]} --database messages.db --max 500 --ui-auth-file ${{CREDENTIALS_DIRECTORY}}/ui --smtp-auth-file ${{CREDENTIALS_DIRECTORY}}/smtp --smtp-auth-allow-insecure --disable-version-check"""
    else:
        private_file(meta / "search.env", "MEILI_MASTER_KEY=" + info["key"] + "\n")
        config = f"""EnvironmentFile={meta}/search.env
ExecStart={search_command(exe)} --env production --http-addr {url} --no-analytics --max-indexing-memory 256MiB --max-indexing-threads 1"""
    body = f"""[Unit]
After=network.target
[Service]
DynamicUser=yes
User={state}
StateDirectory={state}
StateDirectoryMode=0700
WorkingDirectory=/var/lib/{state}
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
NoNewPrivileges=yes
MemoryMax=768M
CPUQuota=100%
Restart=on-failure
{config}
[Install]
WantedBy=multi-user.target
"""
    path = Path("/etc/systemd/system") / unit
    if name == "mailpit" and path.is_file() and not path.is_symlink():
        previous = body.replace("${CREDENTIALS_DIRECTORY}", "%d")
        if path.read_text() == previous and (meta / (unit + ".sha256")).read_text() == hashlib.sha256(previous.encode()).hexdigest():
            body = previous
    if not path.exists():
        with path.open("x") as f:
            f.write(body)
    if path.is_symlink() or path.read_text() != body:
        raise ValueError()
    private_file(meta / (unit + ".sha256"), hashlib.sha256(body.encode()).hexdigest())
    command("systemctl", "daemon-reload")
    command("systemctl", "enable", "--now", unit)
    for _ in range(30):
        try:
            verify_port(unit, info["port"])
            if name == "mailpit":
                verify_port(unit, info["smtp"])
                api(info, "/api/v1/messages")
            else:
                api(info, "/health")
            break
        except Exception:
            time.sleep(0.4)
    else:
        raise ValueError()
    if name == "mailpit":
        verify_mail(info)
        return f"MAIL_MAILER=smtp\nMAIL_HOST=127.0.0.1\nMAIL_PORT={info['smtp']}\nMAIL_USERNAME=harbor\nMAIL_PASSWORD={info['smtpKey']}\nMAIL_ENCRYPTION=null\n"
    keyfile = meta / "application.key"
    if not keyfile.exists():
        key = api(
            info,
            "/keys",
            "POST",
            dict(
                name="Harbor application",
                actions=["search", "documents.*", "indexes.*", "tasks.get", "settings.*", "stats.get"],
                indexes=["*"],
                expiresAt=None,
            ),
        )
        private_file(keyfile, key["key"])
    info["app"] = keyfile.read_text()
    api(info, "/indexes", app=True)
    return f"SCOUT_DRIVER=meilisearch\nMEILISEARCH_HOST=http://{url}\nMEILISEARCH_KEY={info['app']}\n"


def service_action(request):
    import fcntl

    name, token, owner = request["name"], request["token"], request["owner"]
    if (
        name not in releases
        or not re.fullmatch("[a-f0-9]{32}", token)
        or not re.fullmatch("[a-z][a-z0-9_]{1,25}", owner)
    ):
        raise ValueError()
    meta = Path("/var/lib/harbor/projects") / token
    lock = open(meta.parent.parent / "jobs" / "resource.lock", "a")
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    spec = json.loads((meta / "plan.json").read_text())
    if (
        not spec.get(name)
        or spec["owner"] != owner
        or spec["domain"] != request["domain"]
        or (meta / "retired").exists()
    ):
        raise ValueError()
    info = json.loads((meta / (name + ".json")).read_text())
    unit = "harbor-" + owner + "-" + name + ".service"
    path = Path("/etc/systemd/system") / unit
    if (
        path.is_symlink()
        or hashlib.sha256(path.read_bytes()).hexdigest() != (meta / (unit + ".sha256")).read_text()
        or command("systemctl", "show", "-P", "DropInPaths", unit)
    ):
        raise ValueError()
    action = request["action"]
    if action not in ("restart", "start", "stop", "status", "open", "clear", "reindex"):
        raise ValueError()
    if action in ("restart", "start", "stop"):
        command("systemctl", action, unit)
    status = command("systemctl", "show", "-P", "ActiveState", unit)
    result = dict(
        state=status,
        version=releases[name][0],
        memory=command("systemctl", "show", "-P", "MemoryCurrent", unit),
    )
    if status != "active":
        if action not in ("status", "stop"):
            raise ValueError()
        return result
    if action == "stop":
        raise ValueError()
    for _ in range(20):
        try:
            verify_port(unit, info["port"])
            if name == "mailpit":
                verify_port(unit, info["smtp"])
                result["count"] = api(info, "/api/v1/messages")["total"]
            else:
                info["app"] = (meta / "application.key").read_text()
                result["count"] = api(info, "/indexes", app=True)["total"]
            break
        except Exception:
            time.sleep(0.3)
    else:
        raise ValueError()
    if action == "clear" and name == "mailpit":
        api(info, "/api/v1/messages", "DELETE")
        result["count"] = api(info, "/api/v1/messages")["total"]
    if action == "open" and name == "mailpit":
        result.update(port=info["port"], secret=info["key"])
    if action == "reindex" and name == "meilisearch":
        model = request["model"]
        if not re.fullmatch(r"App\\Models\\[A-Za-z][A-Za-z0-9_]*", model):
            raise ValueError()
        live = Path(spec["root"]) / "current"
        if (
            str(live.resolve(strict=True)) != request["current"]
            or not (live / "vendor/laravel/scout").is_dir()
        ):
            raise ValueError()
        command(
            "runuser",
            "-u",
            owner,
            "--",
            "php" + spec["php"],
            str(live / "artisan"),
            "scout:import",
            model,
            "--no-interaction",
        )
    return result
