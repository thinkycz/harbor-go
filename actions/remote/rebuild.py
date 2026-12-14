"""Embedded after database.py. Never give a release the schema login."""
stage_accounts = stage


def rebuild_tables(recipe):
    ident = r"`[a-z][a-z0-9_]{0,63}`"
    cols = rf"\({ident}(?:,{ident})*\)"
    column = (rf"{ident} (?:(?:tinyint|int|bigint)(?: unsigned)?|(?:var)?char\([1-9][0-9]{{0,3}}\)|"
              r"timestamp|longtext|mediumtext|text|json)(?: (?:NOT )?NULL)?"
              r"(?: DEFAULT (?:NULL|CURRENT_TIMESTAMP|'[a-zA-Z0-9_]{0,40}'))?(?: AUTO_INCREMENT)?")
    key = rf"(?:PRIMARY KEY|(?:UNIQUE )?KEY {ident}) {cols}"
    foreign = rf"CONSTRAINT {ident} FOREIGN KEY {cols} REFERENCES {ident} {cols}(?: ON DELETE CASCADE)?(?: ON UPDATE CASCADE)?"
    tables = recipe["tables"]
    require("migrations" in tables and 1 < len(tables) <= 100, "Missing Laravel tables")
    pending = {}
    for table, ddl in tables.items():
        lines = ddl.split("\n")
        require(re.fullmatch("[a-z][a-z0-9_]{0,63}", table)
                and lines[0] == f"CREATE TABLE `{table}` ("
                and lines[-1] == ") ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci"
                and len(lines) > 2, "Unsupported table")
        for i, line in enumerate(lines[1:-1], 2):
            suffix = "," if i < len(lines)-1 else ""
            require(re.fullmatch(rf"  (?:{column}|{key}|{foreign}){suffix}", line), "Unsupported definition")
        pending[table] = set(re.findall(r"REFERENCES `([a-z0-9_]+)`", ddl))
    ordered = []
    while pending:
        table = next((t for t, deps in pending.items() if deps.issubset(ordered)), None)
        require(table, "Unknown or cyclic reference")
        ordered.append(table)
        del pending[table]
    return [tables[t] for t in ordered]


def check_recipe(recipe, checkout, old, revision):
    require(recipe["live"] == old and recipe["candidate"] == revision, "Revision changed")
    files = recipe["files"]
    # Read the untrusted checkout with the site's UID, never as the privileged dispatcher.
    hashes = user("/usr/bin/python3","-IB","-c", """
import hashlib, json
from pathlib import Path
folder=Path.cwd()/"database/migrations"
if folder.resolve()!=folder:
    raise ValueError()
files={}
for item in folder.iterdir():
    if item.is_symlink() or not item.is_file() or item.stat().st_size>262144 or not item.name.endswith(".php"):
        raise ValueError()
    files[item.stem]=hashlib.sha256(item.read_bytes()).hexdigest()
print(json.dumps(files))
""", cwd=checkout, timeout=15)
    require(files and json.loads(hashes)==files, "Migration tree changed")
    return rebuild_tables(recipe)


def storage_identity(release):
    storage = (release / "storage").resolve(strict=True)
    require(storage.is_relative_to(root) and storage.is_dir(), "Unexpected storage location")
    st = storage.stat()
    return [str(storage), st.st_dev, st.st_ino]


def verify_rebuild_storage(schema, source, target, record):
    require(record["schema"] == schema and record["root"] == str(root)
            and record["owner"] == owner and record["state"] == "verified", "Wrong database receipt")
    for release, database in ((prior, source), (candidate, target)):
        location = storage_identity(release)
        if database == schema:
            require(location == record["storage"] and location[0] == str(root / ("storage-" + schema)),
                    "Isolated storage changed")
        else:
            require(database == record["previousSchema"] and location == record["previousStorage"],
                    "Retained storage changed")


def check_storage_pair():
    schema = rebuilt or switch_schema
    require(re.fullmatch("hbnew[a-f0-9]{16}", schema), "Unknown isolated database")
    receipt = VAULT / (identity(str(root), schema) + ".json")
    require(receipt.resolve(strict=True) == receipt and receipt.is_file() and not receipt.stat().st_uid
            and not receipt.stat().st_mode & 0o077, "Unsafe receipt")
    verify_rebuild_storage(schema, cfg["runtimeSchema"], switch_schema or cfg["runtimeSchema"],
                           json.loads(receipt.read_text()))


def rebuild_database(schema, recipe):
    require(re.fullmatch("hbnew[a-f0-9]{16}", schema) and (not recipe or schema != cfg["runtimeSchema"]), "Unsafe database name")
    key = identity(str(root), schema)
    file = VAULT / (key+".json")
    require(VAULT.resolve()==VAULT and not VAULT.stat().st_uid and not VAULT.stat().st_mode & 0o022, "Check vault")
    with open(VAULT/"admin.lock", "a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        if recipe:
            statements = rebuild_tables(recipe)
            require(not file.exists() and not file.is_symlink(), "Existing receipt")
            record = dict(schema=schema, root=str(root), owner=owner,
                          storage=storage_identity(candidate), previousStorage=storage_identity(prior),
                          previousSchema=cfg["runtimeSchema"], runtime=[key, secrets.token_hex(32)],
                          migration=[key+"_ddl", secrets.token_hex(32)],
                          appKey="base64:"+base64.b64encode(os.urandom(32)).decode())
            require(record["storage"][0] == str(root / ("storage-" + schema))
                    and record["storage"] != record["previousStorage"], "Expected isolated storage")
            # No IF NOT EXISTS. Even an empty existing schema must never be reused.
            sql(f"CREATE DATABASE `{schema}` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci")
            stage_accounts(file, record)
            with migration_access(record):
                for statement in statements:
                    sql(f"USE `{schema}`; "+statement, *record["migration"])
                for name in sorted(recipe["files"]):
                    require(re.fullmatch("[a-z0-9_]+",name),"Invalid migration")
                    sql(f"USE `{schema}`; INSERT INTO migrations (migration,batch) VALUES ('{name}',1)", *record["migration"])
            verify_accounts(record)
            record["state"] = "verified"
            persist(file, record)
        else:
            require(file.resolve()==file and not file.stat().st_uid and not file.stat().st_mode & 0o077, "Unsafe receipt")
            record = json.loads(file.read_text())
            require((record["schema"],record["root"],record["owner"],record["state"],record["runtime"][0],record["migration"][0])
                    == (schema,str(root),owner,"verified",key,key+"_ddl"),"Wrong receipt")
            verify_accounts(record)
    return dict(APP_NAME=domain, APP_URL="https://"+domain, APP_KEY=record["appKey"], APP_ENV="production",
                APP_DEBUG="false", DB_CONNECTION="mysql", DB_HOST="127.0.0.1", DB_PORT="3306",
                DB_DATABASE=schema, DB_USERNAME=key, DB_PASSWORD=record["runtime"][1],
                CACHE_STORE="database", SESSION_DRIVER="database", SESSION_SECURE_COOKIE="true",
                QUEUE_CONNECTION="sync", MAIL_MAILER="array")


def build_rebuilt_site():
    php = "php"+project["settings"]["php"]
    require(re.fullmatch(r"php8\.[3-9]",php), "Check PHP version")
    user(php, shutil.which("composer",path="/usr/local/bin:/usr/bin"), "install", "--no-dev", "--no-interaction", "--no-scripts",
         "--no-plugins", "--prefer-dist", "--optimize-autoloader", cwd=candidate)
    user("npm","ci","--include=dev","--ignore-scripts",cwd=candidate)
    user("npm","run","build",cwd=candidate)
    require((candidate/"public/build/manifest.json").is_file(), "Missing assets")


def cache_rebuilt_site():
    php = "php"+project["settings"]["php"]
    for command in ["package:discover","config:cache","route:cache","view:cache"]:
        user(php,"artisan",command,cwd=candidate)
    user("chmod","600","bootstrap/cache/config.php",cwd=candidate)
