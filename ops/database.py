"""Existing-schema account preparation. Only this process runs as root."""
import base64
from contextlib import contextmanager
import fcntl
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import secrets
import subprocess
import tempfile

DATA = {"SELECT", "INSERT", "UPDATE", "DELETE"}
MIGRATION = DATA | {"CREATE", "ALTER", "DROP", "INDEX", "REFERENCES"}
VAULT = Path("/etc/harbor/database")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def sql(statement, user=None, password=None):
    args = ["/usr/bin/mysql", "--no-defaults", "--protocol=socket", "--batch", "--skip-column-names", "--raw"]
    with tempfile.TemporaryDirectory(dir="/run") as tmp:
        if user:
            path = Path(tmp) / "client.cnf"
            path.write_text(f"[client]\nuser={user}\npassword={password}\n")
            path.chmod(0o600)
            args[1] = "--defaults-file=" + str(path)
        result = subprocess.run(args, input=statement, text=True, capture_output=True, timeout=30)
        require(result.returncode == 0, "MySQL operation failed. Review server access and account state.")
        return result.stdout.strip()


def identity(root, schema):
    require(re.fullmatch(r"[a-zA-Z][a-zA-Z0-9_]{0,63}", schema) and
            schema.lower() not in ("mysql", "performance_schema", "information_schema", "sys", "test"),
            "Select a non-system schema")
    return "hb_" + hashlib.sha256((root + "\n" + schema).encode()).hexdigest()[:16]


def grant_target(schema):
    # With partial revokes disabled, underscores are wildcards in MySQL schema grants.
    return schema if sql("SELECT @@partial_revokes") == "1" else schema.replace("_", "\\_")


def persist(file, record):
    with tempfile.NamedTemporaryFile(dir=file.parent, delete=False, mode="w") as f:
        json.dump(record, f)
        f.flush()
        os.fsync(f.fileno())
    Path(f.name).replace(file)


@contextmanager
def migration_access(record):
    name=record["migration"][0]
    sql(f"ALTER USER '{name}'@'localhost' ACCOUNT UNLOCK")
    try:
        yield
    finally:
        sql(f"ALTER USER '{name}'@'localhost' ACCOUNT LOCK")


def verify_accounts(record):
    schema = record["schema"]
    target = grant_target(schema)
    for role, expected in (("runtime", DATA), ("migration", MIGRATION)):
        name, password = record[role]
        grants = sql(f"SHOW GRANTS FOR '{name}'@'localhost'").splitlines()
        data = [x for x in grants if not x.startswith("GRANT USAGE ON *.* TO ")]
        require(len(data) == 1 and "WITH GRANT OPTION" not in data[0], "Unexpected grants")
        privileges, _, suffix = data[0].partition(" ON ")
        require(suffix.startswith(f"`{target}`.* TO ") and set(privileges[6:].split(", ")) == expected,
                "Unexpected schema or privilege")
        if role=="migration":
            require(sql(f"SELECT account_locked FROM mysql.user WHERE User='{name}' AND Host='localhost'")=="Y",
                    "Expected the migration account to be locked")
            continue
        result = sql(f"USE `{schema}`; SELECT DATABASE(), CURRENT_USER()", name, password)
        require(result == f"{schema}\t{name}@localhost", "Wrong database identity")


def stage(file, record):
    require(not file.exists(), "Existing account receipt. Verify before proceeding.")
    for role in ("runtime", "migration"):
        name = record[role][0]
        require(not sql(f"SELECT User FROM mysql.user WHERE User='{name}'"), "Account already exists")
    record["state"] = "pending"
    persist(file, record)
    created = []
    try:
        target = grant_target(record["schema"])
        for role, rights in (("runtime", DATA), ("migration", MIGRATION)):
            name, password = record[role]
            sql(f"CREATE USER '{name}'@'localhost' IDENTIFIED BY '{password}' ACCOUNT LOCK")
            created.append(name)
            sql(f"GRANT {', '.join(sorted(rights))} ON `{target}`.* TO '{name}'@'localhost'")
            if role=="runtime":
                sql(f"ALTER USER '{name}'@'localhost' ACCOUNT UNLOCK")
        verify_accounts(record)
        with migration_access(record):
            name,password=record["migration"]
            schema=record["schema"]
            require(sql(f"USE `{schema}`; SELECT CURRENT_USER()",name,password)==name+"@localhost",
                    "Migration login failed")
        record["state"] = "staged"
        persist(file, record)
    except BaseException:
        for name in created:
            try:
                sql(f"ALTER USER '{name}'@'localhost' ACCOUNT LOCK")
            except Exception:
                print("Manual account lock review required for", name)
        print("Review partial creation. No existing account removed.")
        raise


def verified_storage_pair(record, project, schema, previous, checking):
    if "previousSchema" in record:
        checking("previous_mapping")
        require(record["previousSchema"] == previous, "Wrong previous schema")
        return record["storage"], record["previousStorage"]

    checking("previous_binding")
    require(project.get("legacyRebuild") is True and previous != schema
            and re.fullmatch("[a-f0-9]{40}", project["previousRevision"])
            and re.fullmatch("[a-f0-9]{40}", project["revision"]), "Missing source binding")
    root = Path(project["root"])
    pair = []
    for field, directory, stage in (("storage",root/("storage-"+schema),"current_storage"),
                                     ("previousStorage",root/"storage","previous_storage")):
        checking(stage)
        st = directory.stat()
        require(directory.resolve(strict=True) == directory and directory.is_dir()
                and directory.owner() == project["owner"], "Unexpected storage directory")
        identity = [str(directory), st.st_dev, st.st_ino]
        require(field not in record or record[field] == identity, "Storage record mismatch")
        pair.append(identity)
    require(pair[0][1:] != pair[1][1:], "Shared storage")
    return pair


def database(task, project, program, schema=None, diagnostics=False):
    def checking(stage):
        if diagnostics and task == "db-verify":
            print("HARBOR_DB_CHECK " + stage, flush=True)

    checking("schema")
    os.umask(0o077)
    os.environ.clear()
    os.environ.update(HOME="/root", PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C")
    os.chdir("/")
    root, owner = project["root"], project["owner"]
    account = pwd.getpwnam(owner)
    require(account.pw_uid > 0 and re.fullmatch(r"[a-z_][a-z0-9_-]*", owner), "Invalid owner")
    saved_check = schema is not None and task == "db-verify"
    if schema is None:
        schema = input("Existing MySQL schema · ").strip()
    else:
        require(task == "db-isolate" or saved_check, "Unsupported grouped operation")
    key = identity(root, schema)
    require(sql(f"SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE BINARY SCHEMA_NAME='{schema}'") == schema,
            "Missing schema")
    checking("vault")
    for folder in (VAULT.parent, VAULT):
        folder.mkdir(exist_ok=True, mode=0o700)
        require(folder.resolve() == folder and folder.stat().st_uid == 0 and not folder.stat().st_mode & 0o022,
                "Untrusted storage")
    require(not VAULT.stat().st_mode & 0o077, "Private storage required")
    lock = open(VAULT / "admin.lock", "a")
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    paired = saved_check and bool(project.get("previousSchema"))
    managed = saved_check and bool(project.get("provision"))
    if paired or managed:
        # Rebuilt releases are dispatched as administrator jobs, even on a
        # site that has never run a deployment through the owner account.
        checking("deployment_lock")
        name = hashlib.sha256(root.encode()).hexdigest()[:16] + ".lock"
        path = Path("/var/lib/harbor/jobs") / name
        require(path.resolve(strict=True) == path and path.is_file() and not path.stat().st_uid
                and not path.stat().st_mode & 0o022, "Check the deployment lock")
        deployment_lock = path.open("rb")
        fcntl.flock(deployment_lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    checking("receipt")
    file = VAULT / (key + ".json")
    record = dict(schema=schema, root=root, owner=owner, runtime=[key, secrets.token_hex(24)+"aA9!"],
                  migration=[key+"_ddl", secrets.token_hex(24)+"aA9!"])
    if file.exists():
        require(file.resolve() == file and file.stat().st_uid == 0 and not file.stat().st_mode & 0o077,
                "Untrusted receipt")
        record = json.loads(file.read_text())
        require((record["root"], record["owner"], record["schema"]) == (root, owner, schema) and
                record["state"] != "pending", "Review existing account receipt")
    def child(mode, **extra):
        payload = dict(project=project, schema=schema, mode=mode, **extra)
        result = subprocess.run(["/usr/bin/setpriv", "--no-new-privs", "--reuid="+str(account.pw_uid),
            "--regid="+str(account.pw_gid), "--init-groups", "--", "/usr/bin/python3", "-IB", "-c", program],
            input=json.dumps(payload), text=True, capture_output=True, timeout=600,
            env=dict(HOME=account.pw_dir, USER=owner, PATH="/usr/local/bin:/usr/bin:/bin", LC_ALL="C.UTF-8"))
        if mode in ("verify_pair", "verify_provision") and result.returncode == 43:
            step = result.stdout.strip()
            if re.fullmatch(r"generation|health|(current|previous)_(revision|storage|cache|connection)", step):
                checking(step)
        if task == "db-verify" and mode == "verify" and result.returncode == 42:
            print("HARBOR_DB_ENVIRONMENT_MISMATCH", flush=True)
        require(result.returncode == 0, "Owner check failed at "+mode+". Inspect shared files, cache and health.")
        return json.loads(result.stdout)
    if managed:
        require(schema == owner and not paired, "Unexpected managed schema")
        provision_database(project, checking)
        checking("release")
        stamp = child("verify_provision")
        require(re.fullmatch("[a-f0-9]{64}", stamp), "Invalid verification timestamp")
        print("\n\x1eHARBOR_DB_1 "+schema+" "+owner+" verified "+stamp)
        return
    checking("workers")
    if task!="db-recover": supervisor(project)
    print("Linked processes",project.get("workers", []))
    print("Commit",project["revision"])
    if project.get("legacyRoot"):
        print("Shared environment and third configuration cache in retained checkout",project["legacyRoot"])
    print(task, project["domain"], root, schema, project["current"], project["previous"])
    print("Runtime", key, sorted(DATA), "Migration", key+"_ddl", sorted(MIGRATION))
    if task in ("db-stage","db-isolate"):
        require(not file.exists(),"Existing receipt. Review state before proceeding.")
        child("preflight")
        print("Create two localhost users. The schema account remains locked between migrations.")
        if task=="db-isolate":
            print("Switch only DB_USERNAME and DB_PASSWORD, refresh all linked configuration caches, restart linked workers and verify.")
        else:
            print("No application edits.")
    else:
        checking("current_accounts")
        require(file.exists(), "Stage first")
        if task != "db-recover":
            verify_accounts(record)
        if task == "db-activate":
            require(record["state"] in ("staged","recovered"), "Already activated")
            print("Replace DB_USERNAME and DB_PASSWORD only. Rebuild all linked configuration caches.")
        elif task == "db-recover":
            require("restore" in record and record.get("origin")==project["current"], "Review recovery target before changing credentials")
            print("Restore the prior login and refresh all linked configuration caches.")
        elif task == "db-migrate":
            require(record["state"] == "verified", "Verify runtime access first")
            print("Run php artisan migrate --force on the pinned current revision. Schema changes cannot be rolled back by switching releases.")
        else:
            require(task == "db-verify", "Unsupported database task")
    if not saved_check:
        confirmation = task+" "+schema
        require(input("Type "+confirmation+" to continue · ") == confirmation, "Cancelled")
    if paired:
        checking("pair")
        previous = project["previousSchema"]
        require(re.fullmatch("hbnew[a-f0-9]{16}", schema) and record["state"] == "verified",
                "Review rebuilt schema")
        require(record["runtime"][0] == key and record["migration"][0] == key+"_ddl", "Wrong account")
        checking("previous_schema")
        old_key = identity(root, previous)
        if previous != schema:
            storage, previous_storage = verified_storage_pair(record, project, schema, previous, checking)
            checking("previous_receipt")
            old_file = VAULT / (old_key+".json")
            require(old_file.resolve(strict=True) == old_file and old_file.is_file()
                    and not old_file.stat().st_uid and not old_file.stat().st_mode & 0o077, "Unsafe previous receipt")
            old = json.loads(old_file.read_text())
            checking("previous_identity")
            require((old["root"],old["owner"],old["schema"],old["runtime"][0],old["migration"][0])
                    == (root,owner,previous,old_key,old_key+"_ddl"),
                    "Review retained accounts")
            checking("previous_state")
            require(old.get("state")=="verified", "Review retained account status")
            checking("previous_accounts")
            verify_accounts(old)
        else:
            storage = previous_storage = record["storage"]
        checking("release_pair")
        stamp = child("verify_pair", storage=storage, previousStorage=previous_storage,
                      currentUser=key, previousUser=old_key)
    elif task in ("db-stage","db-isolate"):
        stage(file, record)
    if task in ("db-activate","db-isolate"):
        record["restore"] = child("preflight")
        record["origin"] = project["current"]
        persist(file, record)
        child("activate", credentials=record["runtime"], expected=record["restore"])
        try:
            supervisor(project,True)
            verify_accounts(record)
            child("verify", credentials=record["runtime"])
        except BaseException:
            child("recover", credentials=record["restore"], expected=record["runtime"])
            supervisor(project,True)
            raise
        record["state"] = "verified"
    elif task == "db-recover":
        child("recover", credentials=record["restore"], expected=record["runtime"])
        supervisor(project,True)
        record["state"] = "recovered"
    elif task == "db-verify":
        if not paired:
            checking("release")
            child("verify", credentials=record["runtime"])
        record["state"] = "verified"
    elif task=="db-migrate":
        with migration_access(record):
            child("migrate", credentials=record["runtime"], migration=record["migration"])
        record["state"] = "active"
    if task!="db-verify":
        persist(file, record)
    print("Completed", task, schema)
    if not paired:
        stamp=child("generation")
    require(re.fullmatch("[a-f0-9]{64}", stamp),"Invalid verification timestamp")
    print("\n\x1eHARBOR_DB_1 "+schema+" "+key+" "+record["state"]+" "+stamp)


def supervisor(project, restart=False):
    import configparser
    for worker in project.get("workers", []):
        require(re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_-]*:[a-zA-Z0-9_][a-zA-Z0-9_-]*", worker), "Invalid process")
        group = worker.split(":")[0]
        path = Path("/etc/supervisor/conf.d")/(group+".conf")
        require(path.resolve()==path and path.stat().st_uid==0 and not path.stat().st_mode & 0o022,
                "Untrusted Supervisor definition")
        cfg = configparser.ConfigParser(interpolation=None)
        cfg.read(path)
        section=cfg["program:"+group]
        require(section["user"]==project["owner"] and section["directory"].rstrip("/")==project["root"]+"/current",
                "Worker mapping changed")
        if restart:
            subprocess.run(["supervisorctl","restart",worker],check=True,capture_output=True,timeout=240)
        state=subprocess.check_output(["supervisorctl","status",worker],text=True,timeout=20).split()
        require(state[:2]==[worker,"RUNNING"], "Worker health failed")
