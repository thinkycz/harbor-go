"""Private configuration shared by provisioning and production reviews."""

import json
import os
import re
import secrets
import socket
import subprocess
import time
from pathlib import Path


def production_fields(invoice):
    fields = {"APP_NAME", "MAIL_HOST", "MAIL_PORT", "MAIL_USERNAME", "MAIL_PASSWORD",
              "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME"}
    if invoice:
        fields.update(("INVOICE_BACKUP_PASSWORD", "INVOICE_BACKUP_MIRROR"))
    return fields


def production_values(values, invoice, group=""):
    fields = production_fields(invoice)
    if group == "mail":
        fields = {"MAIL_HOST", "MAIL_PORT", "MAIL_USERNAME", "MAIL_PASSWORD"}
    elif group == "mirror" and invoice:
        fields = {"INVOICE_BACKUP_MIRROR"}
    elif group == "identity":
        fields = {"APP_NAME", "MAIL_FROM_ADDRESS", "MAIL_FROM_NAME"}
    elif group:
        raise ValueError()
    if fields != set(values) or any(not v or len(v) > 1024 or re.search(r"[\x00-\x1f]", v) for v in values.values()):
        raise ValueError()
    if "MAIL_PORT" in values and (not values["MAIL_PORT"].isdigit() or not 1 <= int(values["MAIL_PORT"]) <= 65535):
        raise ValueError()
    if "INVOICE_BACKUP_PASSWORD" in values and len(values["INVOICE_BACKUP_PASSWORD"]) < 32:
        raise ValueError()
    if "INVOICE_BACKUP_MIRROR" in values and not Path(values["INVOICE_BACKUP_MIRROR"]).is_absolute():
        raise ValueError()
    # Double quotes protect spaces and escaped interpolation in phpdotenv.
    def quote(v):
        return '"' + v.replace('\\', '\\\\').replace('"', '\\"').replace('$', '\\$') + '"'
    return "".join(k + "=" + quote(v) + "\n" for k, v in sorted(values.items()))


def mailpit_defaults(spec, backup):
    if spec.get("profile") != "laravel-production-v1" or spec.get("environment") != "production":
        raise ValueError()
    name = spec["name"] if re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9 ._-]{0,99}", spec["name"]) else spec["owner"]
    fields = {"LOG_DRIVER": "daily", "LOG_CHANNEL": "daily", "APP_NAME": name, "MAIL_FROM_NAME": name, "MAIL_FROM_ADDRESS": "noreply@" + spec["domain"]}
    if spec.get("invoiceBackup"):
        if not re.fullmatch("[a-f0-9]{64}", backup):
            raise ValueError()
        fields["INVOICE_BACKUP_PASSWORD"] = backup
    return "".join(k + "=" + json.dumps(v) + "\n" for k, v in fields.items())


def redis_ping(port, password):
    with socket.create_connection(("127.0.0.1", port), timeout=2) as conn:
        conn.settimeout(2)
        conn.sendall(("AUTH " + password + "\r\nPING\r\nCONFIG GET appendonly\r\n").encode())
        with conn.makefile("rb") as stream:
            return [stream.readline(100) for _ in range(7)] == [
                b"+OK\r\n", b"+PONG\r\n", b"*2\r\n", b"$10\r\n", b"appendonly\r\n", b"$3\r\n", b"yes\r\n"]


def dedicated_redis(metadata, owner, run, write_once):
    name = "harbor-" + owner + "-redis"
    unit = Path("/etc/systemd/system") / (name + ".service")
    record = metadata / "redis.json"
    if not record.exists():
        if os.path.lexists(unit) or os.path.lexists("/var/lib/" + name):
            raise ValueError()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            write_once(record, json.dumps([sock.getsockname()[1], secrets.token_hex(32)]))
    port, password = json.loads(record.read_text())
    config = metadata / "redis.conf"
    write_once(config, f"bind 127.0.0.1\nprotected-mode yes\nport {port}\nrequirepass {password}\n"
               f"dir /var/lib/{name}\nappendonly yes\nappendfsync everysec\nmaxmemory-policy noeviction\n")
    write_once(unit, f"[Service]\nDynamicUser=yes\nStateDirectory={name}\nStateDirectoryMode=0700\n"
               f"LoadCredential=redis.conf:{config}\nExecStart=/usr/bin/redis-server %d/redis.conf\n"
               "Restart=always\nNoNewPrivileges=yes\nPrivateTmp=yes\n[Install]\nWantedBy=multi-user.target\n")
    run("systemctl", "daemon-reload")
    run("systemctl", "enable", "--now", unit.name)
    for _ in range(30):
        try:
            if redis_ping(port, password):
                return f"REDIS_HOST=127.0.0.1\nREDIS_PORT={port}\nREDIS_PASSWORD={password}\n"
        except OSError:
            pass
        time.sleep(0.25)
    raise ValueError()


def preview_files(owner):
    directory = Path("/etc/nginx/harbor")
    return directory / (owner + ".access"), directory / (owner + ".passwd")


def preview_rule(owner):
    return 'auth_basic "Harbor preview";\nauth_basic_user_file ' + str(preview_files(owner)[1]) + ';\n'


def setup_preview(metadata, owner, password, run, write_once):
    access, passwd = preview_files(owner)
    access.parent.mkdir(exist_ok=True)
    curl = metadata / "preview.curl"
    if not curl.exists():
        if os.path.lexists(passwd) or os.path.lexists(access) or not re.fullmatch(r"[a-zA-Z0-9._~-]{16,128}", password):
            raise ValueError()
        write_once(curl, 'user = "preview:' + password + '"\n')
    else:
        password = json.loads(curl.read_text().split("=", 1)[1]).split(":", 1)[1]
    if passwd.is_symlink() or access.is_symlink():
        raise ValueError()
    if not passwd.exists():
        digest = run("openssl", "passwd", "-6", "-stdin", data=password + "\n")
        write_once(passwd, "preview:" + digest + "\n")
    import grp
    os.chown(passwd, 0, grp.getgrnam("www-data").gr_gid)
    passwd.chmod(0o640)
    write_once(access, preview_rule(owner))
    return "include " + str(access) + ";\n"
