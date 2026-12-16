"""Only the private, mountless Ubuntu acceptance guest may purge a retired fixture."""

import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import shutil
import socket
import subprocess
import time


def run(*cmd):
    return subprocess.check_output(cmd, text=True, timeout=30).strip()


if not __debug__ or os.geteuid() or socket.gethostname() != "lima-harbor-bootstrap":
    raise RuntimeError("Expected disposable Laravel guest")
assert re.fullmatch("[0-9a-f]{32}", token)
meta = Path("/var/lib/harbor/projects", token)
assert meta.resolve() == meta and meta.stat().st_uid == 0
spec = json.loads((meta / "plan.json").read_text())
owner = spec["owner"]
domain = spec["domain"]
assert expected_owner == owner and spec["environment"] == "development"
assert spec["kind"] == "Laravel PHP" and spec["workers"] == 1 and spec["scheduler"]
assert spec["database"] and spec["mailpit"]
if owner == "fixtureweb":
    assert domain == "provision.test" and spec["tls"]
    assert spec["root"] == "/var/www/fixtureweb/fixtureweb"
else:
    assert owner == "demo" + token[:6] and domain == owner + ".test" and not spec["tls"]
    assert spec["root"] == "/var/www/" + owner + "/html"
root = Path(spec["root"])
assert (meta / "retired/files/current").is_symlink()
assert (meta / "retired/site.conf").is_file()
account = pwd.getpwnam(owner)
assert account.pw_gecos == "Harbor-" + token and str(account.pw_uid) == (meta / "account").read_text()
assert account.pw_dir == "/home/" + owner
assert not os.path.lexists(root) and not os.path.lexists("/etc/nginx/sites-enabled/" + domain)
assert not Path("/etc/nginx/sites-available", domain).exists()
assert not Path("/etc/php", spec["php"], "fpm/pool.d", "harbor-" + owner + ".conf").exists()
assert not Path("/var/spool/cron/crontabs", owner).exists()
# A graceful FPM reload and the last login session may outlive systemctl.
for _ in range(120):
    processes = subprocess.run(["pgrep", "-u", owner], capture_output=True, timeout=5)
    if processes.returncode == 1 and not Path("/run/php", "harbor-" + owner + ".sock").exists():
        break
    time.sleep(0.25)
else:
    raise RuntimeError("Account still active after retirement, preserving all recovery data")
states = []
for name in ["worker-0", "mailpit"] + (["meilisearch"] if spec.get("meilisearch") else []):
    unit = "harbor-" + owner + "-" + name + ".service"
    assert run("systemctl", "show", "-P", "LoadState", unit) == "not-found"
    if name != "worker-0":
        state = "harbor-" + hashlib.sha256(unit.encode()).hexdigest()[:16]
        path = Path("/var/lib", state)
        assert path.is_symlink() and path.resolve() == Path("/var/lib/private", state)
        states.append(path)
if spec["tls"]:
    assert not Path("/etc/letsencrypt/renewal", domain + ".conf").exists()
    assert (meta / "retired" / (domain + ".conf")).is_file()
    for folder in ("live", "archive"):
        shutil.rmtree(Path("/etc/letsencrypt", folder, domain))
    Path("/home/git/.ssh/authorized_keys").unlink()
for path in states:
    shutil.rmtree(path.resolve())
    path.unlink()
run("mysql", "-e", f"DROP DATABASE {owner}; DROP USER '{owner}'@'localhost'")
run("userdel", "-r", owner)
root.parent.rmdir()
shutil.rmtree(meta)
assert not Path(account.pw_dir).exists() and not meta.exists()
assert not run("mysql", "-NBe", f"SELECT user FROM mysql.user WHERE user='{owner}'")
assert owner not in run("mysql", "-NBe", "SHOW DATABASES").splitlines()
print("Removed fixture database, account, deploy key, service data and recovery files")
