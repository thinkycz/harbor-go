"""Read-only checks shared by the managed MySQL verifier and encrypted export."""
import json
from pathlib import Path
import pwd
import re
import subprocess


def provision_grants(owner, grants, partial_revokes):
    scope = owner if partial_revokes else owner.replace("_", r"\_")
    user = f"`{owner}`@`localhost`"
    if sorted(grants) != sorted([f"GRANT USAGE ON *.* TO {user}",
                                 f"GRANT ALL PRIVILEGES ON `{scope}`.* TO {user}"]):
        raise ValueError("Unexpected provisioned grants")


def provision_database(project, checking):
    checking("provision_plan")
    token, owner = project["provision"], project["owner"]
    root = Path(project["root"])
    if (not re.fullmatch("[a-f0-9]{32}", token) or not re.fullmatch("[a-z][a-z0-9_]{1,25}", owner)
            or owner in ("root", "mysql", "performance_schema", "information_schema", "sys", "test")
            or root != Path("/var/www", owner, owner) or root.resolve(strict=True) != root
            or root.owner() != owner or (root/"current").resolve(strict=True) != Path(project["current"])):
        raise ValueError("Invalid site")
    metadata = Path("/var/lib/harbor/projects", token)
    for path in (metadata, metadata/"plan.json", metadata/"account", metadata/"environment"):
        if path.resolve(strict=True) != path or path.stat().st_uid or path.stat().st_mode & 0o022:
            raise ValueError("Untrusted provisioning record")
    spec = json.loads((metadata/"plan.json").read_text())
    managed = spec.get("profile") == "laravel-production-v1" or (
        not spec.get("profile") and spec.get("environment") in ("development", "staging"))
    if (spec.get("database") is not True or spec.get("kind") != "Laravel PHP"
            or not managed
            or any(spec[k] != project[k] for k in ("root","owner","domain","repo","branch","php"))
            or (metadata/"account").read_text() != str(pwd.getpwnam(owner).pw_uid)
            or (metadata/"environment").read_text() != "ready"):
        raise ValueError("Changed provisioning record")
    checking("provision_grants")
    query = (f"SELECT Host,account_locked FROM mysql.user WHERE User='{owner}';"
             f"SELECT @@partial_revokes; SHOW GRANTS FOR '{owner}'@'localhost';")
    rows = subprocess.check_output(["/usr/bin/mysql","--no-defaults","--protocol=socket","-NB","-e",query],
                                   text=True, timeout=15, stderr=subprocess.DEVNULL).splitlines()
    if rows[0] != "localhost\tN" or rows[1] not in ("0","1"):
        raise ValueError("Unexpected account")
    provision_grants(owner, rows[2:], rows[1] == "1")
