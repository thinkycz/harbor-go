"""One transient job. Project files and commands run as the project owner."""

import datetime
import fcntl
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

args = json.loads(Path("input.json").read_text())
project = args["project"]
cfg = args["settings"]
owner_mode = args.get("ownerMode", False)
token = args["token"]
root = Path(project["root"])
owner = project["owner"]
domain = project["domain"]
current = root / "current"
releases = root / "releases"
prior = None
candidate = releases / ("harbor-" + token)
result = {"status": "running", "summary": "Starting", "steps": []}
activated = False
migrated = False
reviewed = cfg.get("migrationReview","")
switch_schema = cfg.get("switchSchema","")
rebuilt = cfg.get("rebuildSchema","")
recipe = json.loads(cfg["blueprint"]) if cfg.get("blueprint") else None
runtime_env = {}
stage = "Preflight"
ports = []
new_units = []
previous_upstream = None
site_id = hashlib.sha256(str(root).encode()).hexdigest()[:16]
upstream = Path("/etc/nginx/harbor") / (site_id + ".conf")
proxy = project["kind"] == "Laravel Go" or (project["kind"] == "Next.js" and cfg.get("static") != "yes")


def write(status, summary):
    result.update(status=status, summary=summary)
    Path("result.tmp").write_text(json.dumps(result))
    os.replace("result.tmp", "result.json")


def step(name, detail="", state="success"):
    result["steps"].append(
        dict(
            name=name,
            status=state,
            detail=detail,
            at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
        )
    )
    write("running", name)


def runtime_path():
    path="/usr/local/bin:/usr/bin:/bin"
    if project["settings"].get("goVersion")=="1.27.5":
        path="/opt/go1.27.5/bin:"+path
    node=project["settings"].get("node")
    if node:
        if not re.fullmatch("[1-9][0-9]",node):
            raise ValueError()
        path="/opt/harbor/node-"+node+"/bin:"+path
    manager=project["settings"].get("packageManager")
    if manager in ("pnpm","yarn"):
        folder="yarn-modern" if project["settings"].get("modernYarn")=="yes" else manager
        path="/opt/harbor/"+folder+"/bin:"+path
    if project["settings"].get("profile"):
        path="/opt/harbor/sites/"+owner+"/bin:"+path
    return path

def check_runtime():
    settings=project["settings"]
    if settings.get("node") or settings.get("packageManager"):
        version=user("node","-v",cwd=candidate)
        if settings.get("node") and not version.startswith("v"+settings["node"]+"."):
            raise ValueError()
        for filename in (".node-version",".nvmrc"):
            if (candidate/filename).is_file():
                wanted=user("cat",filename,cwd=candidate).lstrip("v")
                if not re.fullmatch(r"[0-9]+(?:\.[0-9]+){0,2}",wanted) or not (version+".").startswith("v"+wanted+"."):
                    raise ValueError()
        if (candidate/"package.json").is_file():
            pkg=json.loads(user("cat","package.json",cwd=candidate))
            pm=settings.get("packageManager","npm")
            manager, _, pin = pkg.get("packageManager",pm).partition("@")
            if manager!=pm or (pin and user(pm,"--version",cwd=candidate) != pin.split("+",1)[0]):
                raise ValueError()
            for lock,expected in (("pnpm-lock.yaml","pnpm"),("yarn.lock","yarn"),("package-lock.json","npm")):
                if (candidate/lock).exists() and pm!=expected:
                    raise ValueError()
            constraint=pkg.get("engines",{}).get("node")
            if constraint:
                user("node","-e","const semver=require(require.resolve('semver',{paths:[require('path').dirname(process.execPath)+'/../lib/node_modules/npm','/usr/share/nodejs']}));if(!semver.satisfies(process.version,process.argv[1]))process.exit(1)","--",constraint,cwd=candidate)
    if project["kind"]=="Laravel Go" and (candidate/"go.mod").is_file():
        source=user("cat","go.mod",cwd=candidate)
        required=re.search(r"^go (\d+\.\d+(?:\.\d+)?)",source,re.M)
        current=re.search(r"go(\d+\.\d+(?:\.\d+)?)",user("go","version"))
        def parts(value):
            return (list(map(int,value.split(".")))+[0])[:3]
        if required and (not current or parts(current[1])<parts(required[1])):
            raise ValueError()
    if project["kind"]=="Laravel PHP" and settings.get("environment") and (candidate/"composer.lock").is_file():
        user("php"+settings["php"],shutil.which("composer"),"--no-plugins","--no-scripts","check-platform-reqs","--lock","--no-dev",cwd=candidate)

def user(*cmd, cwd=None, timeout=900, capture=True):
    # Project hooks must not inherit sudo access from the SSH management account.
    args = [
        "/usr/bin/setpriv",
        "--no-new-privs",
        "--reuid=" + owner,
        "--regid=" + str(account.pw_gid),
        "--init-groups",
        "--",
        *cmd,
    ]
    if owner_mode:
        if os.getuid() != account.pw_uid or not os.getuid():
            raise ValueError()
        args = ["/usr/bin/setpriv", "--no-new-privs", "--", *cmd]
    env = {
        "HOME": account.pw_dir,
        "USER": owner,
        "LOGNAME": owner,
        "PATH": runtime_path(),
        "LANG": "C.UTF-8",
        "GIT_TERMINAL_PROMPT": "0",
        "GIT_SSH_COMMAND": "ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no",
    }
    if project["settings"].get("goVersion"):
        env["GOTOOLCHAIN"]="local"
    if cwd == candidate and len(cmd)>1 and cmd[1]=="artisan":
        env.update(runtime_env)
    if cmd[0] == "git":
        env.update(git_environment(project))
    out = subprocess.run(
        args,
        cwd=cwd or root,
        env=env,
        check=True,
        timeout=timeout,
        stdout=subprocess.PIPE if capture else subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
        text=True,
    )
    return (out.stdout or "").strip()


def control(*cmd):
    subprocess.run(cmd, check=True, timeout=45, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def hook(key):
    script = cfg.get(key, "")
    if not script.strip():
        return
    if re.search(r"\b(migrate:(fresh|reset|refresh)|db:wipe)\b", script, re.I):
        raise ValueError()
    if "$FORGE_" in script or re.search(r"\$(CREATE_RELEASE|ACTIVATE_RELEASE|RESTART_QUEUES)", script):
        raise ValueError()
    if reviewed and key=="build":
        # Defer this exact pending check until after ledger verification.
        script="\n".join(line for line in script.splitlines() if not re.fullmatch(r'if grep -q Pending <<<"\$state"; then exit [1-9]; fi',line))
    user("bash", "-euo", "pipefail", "-c", script, cwd=candidate, capture=False)


def verify(port=None):
    path = cfg["health"]
    url = "http://127.0.0.1:" + str(port) + path if port else cfg["scheme"] + "://" + domain + path
    args = [
        "curl",
        "-qs",
        "--max-time",
        "3",
        "--noproxy",
        "*",
        "--output",
        "/dev/null",
        "-w",
        "%{http_code}",
        "--resolve",
        domain + ":80:127.0.0.1",
        "--resolve",
        domain + ":443:127.0.0.1",
        "-H",
        "Host: " + domain,
        url,
    ]
    if project["settings"].get("profile"):
        key = project["settings"]["provision"]
        if not re.fullmatch("[0-9a-f]{32}", key):
            raise ValueError()
        if (Path("/etc/nginx/harbor") / (owner+".access")).read_text().startswith("auth_basic "):
            args[2:2] = ["--config", "/var/lib/harbor/projects/"+key+"/preview.curl"]
    for _ in range(10):
        check = subprocess.run(args, capture_output=True, text=True)
        if check.returncode == 0 and check.stdout.startswith("2"):
            return int(check.stdout)
        time.sleep(0.5)
    raise RuntimeError()


def switch(target):
    temp = root / (".current-" + token)
    user("ln", "-s", str(target), str(temp))
    user("mv", "-Tf", str(temp), str(current))


def reload_proxy(content):
    temp = upstream.with_suffix(".tmp")
    temp.write_bytes(content)
    os.replace(temp, upstream)
    control("nginx", "-t")
    reload_nginx(control)


def verify_listener(unit, port):
    # A free port can be taken between bind(0) and systemd launching the candidate.
    control("systemctl", "is-active", "--quiet", unit)
    group = subprocess.check_output(
        ["systemctl", "show", "-P", "ControlGroup", unit], text=True, timeout=5
    ).strip()
    if not group.startswith("/") or Path(group).name != unit + ".service":
        raise RuntimeError("Missing candidate control group")
    members = set((Path("/sys/fs/cgroup") / group.lstrip("/") / "cgroup.procs").read_text().split())
    listeners = subprocess.check_output(
        ["ss", "-H", "-ltnp", "sport", "=", ":" + str(port)], text=True, timeout=5
    ).splitlines()
    if not listeners:
        raise RuntimeError("Candidate is not listening")
    for line in listeners:
        processes = set(re.findall(r"pid=(\d+)", line))
        if line.split()[3] != "127.0.0.1:" + str(port) or not processes or not processes <= members:
            raise RuntimeError("Unexpected listener")


def verify_candidates():
    for unit, port in zip(new_units, ports, strict=True):
        verify_listener(unit, port)


def start_proxy():
    for index in range(int(cfg["instances"])):
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        name = "harbor-web-" + token + "-" + str(index)
        binary = (
            [str(candidate / "app"), "serve"]
            if project["kind"] == "Laravel Go"
            else [
                shutil.which("node",path=runtime_path()) or "/usr/bin/node",
                str(candidate / "node_modules/next/dist/bin/next"),
                "start",
                "-H",
                "127.0.0.1",
                "-p",
                str(port),
            ]
        )
        config = "\n".join(
            [
                "[Unit]",
                "After=network.target",
                "[Service]",
                "User=" + owner,
                "WorkingDirectory=" + str(candidate),
                "NoNewPrivileges=yes",
                "Environment=SERVER_HOST=127.0.0.1 SERVER_PORT=" + str(port),
                "ExecStart=" + " ".join(binary),
                "Restart=on-failure",
                "[Install]",
                "WantedBy=multi-user.target",
                "",
            ]
        )
        service = Path("/etc/systemd/system") / (name + ".service")
        with service.open("x") as file:
            file.write(config)
        new_units.append(name)
        control("systemctl", "daemon-reload")
        control("systemctl", "enable", "--now", name)
        verify(port)
        verify_listener(name, port)
        ports.append(port)


def stop_units(names):
    for name in names:
        if not re.fullmatch("harbor-web-[a-f0-9]{32}-[0-9]+", name):
            raise ValueError()
        control("systemctl", "disable", "--now", name)
        (Path("/etc/systemd/system") / (name + ".service")).unlink(missing_ok=True)
    if names:
        control("systemctl", "daemon-reload")


def database_guard(target):
    schema = switch_schema if switch_schema and target == candidate else cfg.get("runtimeSchema")
    runtime = identity(str(root),schema) if switch_schema and target == candidate else cfg.get("runtimeAccount")
    if not runtime:
        return
    if not re.fullmatch("hb_[0-9a-f]{16}",runtime) or project["kind"]!="Laravel PHP":
        raise ValueError()
    script="""$c=require "bootstrap/cache/config.php";
$d=$c['database']['connections'][$c['database']['default']];
if($d['driver']!=='mysql'||$d['username']!==$argv[1]||$d['database']!==$argv[2]||
!in_array($d['host'],['localhost','127.0.0.1'],true)||!empty($d['url'])||!empty($d['unix_socket'])||(int)$d['port']!==3306)exit(1);
foreach(['read','write'] as $side)if(!empty($d[$side])&&$d[$side]!==['host'=>$d['host']])exit(1);
$db=new PDO("mysql:host=".$d['host'].";port=3306;dbname=".$d['database'],$d['username'],$d['password']);
if($db->query("SELECT CURRENT_USER()")->fetchColumn()!==$argv[1]."@localhost")exit(2);"""
    if not (switch_schema or rebuilt) and (target/".env").resolve(strict=True)!=(prior/".env").resolve(strict=True):
        raise ValueError()
    user("php"+project["settings"]["php"],"-r",script,runtime,schema,cwd=target,timeout=20)


def site_units(spec):
    prefix = "harbor-" + spec["owner"] + "-"
    units = [prefix + f"worker-{i}.service" for i in range(spec["workers"])]
    if spec["kind"] == "Laravel PHP":
        units.append("php" + spec["php"] + "-fpm.service")
    if spec.get("database"):
        units.append("mariadb.service" if shutil.which("mariadbd") else "mysql.service")
    if spec.get("scheduler"):
        units.append("cron.service")
    if spec.get("profile"):
        units.append(prefix + "redis.service")
    for addon in ("mailpit", "meilisearch"):
        if spec.get(addon):
            units.append(prefix + addon + ".service")
    return units


def review_site():
    if owner_mode:
        control("systemctl", "is-active", "--quiet", "nginx")
    else:
        control("nginx", "-t")
    return verify_site(project, proxy)


def supervisor_command(name, preflight=False):
    if not re.fullmatch(r"[a-zA-Z0-9_][a-zA-Z0-9_.-]*:[a-zA-Z0-9_][a-zA-Z0-9_.-]*", name):
        raise ValueError()
    prefix = ["/usr/bin/sudo", "-n"]
    ctl = "/usr/bin/supervisorctl"
    if preflight:
        control(*prefix, "-l", ctl, "restart", name)
    else:
        control(*prefix, ctl, "restart", name)
    output = subprocess.check_output([*prefix, ctl, "status", name], timeout=15, text=True)
    if output.split()[:2] != [name, "RUNNING"]:
        raise RuntimeError("Worker is not running")


def workers():
    for link, scope in project["links"].items():
        if scope != "exclusive":
            continue
        kind, name = link.split(":", 1)
        if not re.fullmatch(r"[A-Za-z0-9_][\w.:@-]*", name):
            continue
        if kind in ("systemd", "supervisor"):
            verify_worker(project, kind, name)
        if kind == "supervisor":
            if owner_mode:
                supervisor_command(name)
            else:
                control("supervisorctl", "restart", name)
        if kind == "systemd" and name.endswith(".service"):
            control("systemctl", "restart", name)
            control("systemctl", "is-active", "--quiet", name)


try:
    lock = open("../" + site_id + ".lock", "a")
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    account = pwd.getpwnam(owner)
    if (
        root.owner() != owner
        or account.pw_uid == 0
        or not re.fullmatch(r"/[A-Za-z0-9_./-]+", str(root))
        or root.resolve() != root
    ):
        raise ValueError()
    if not releases.is_dir() or releases.is_symlink() or not domain:
        raise ValueError()
    if current.is_symlink():
        prior = current.resolve(strict=True)
        if prior.parent != releases or str(prior) != project["settings"]["current"]:
            raise ValueError()
    elif current.exists() or project["settings"].get("current"):
        raise ValueError()
    if shutil.disk_usage(root).free < 256 * 1024 * 1024:
        raise ValueError()
    if proxy:
        if not upstream.is_file() or upstream.is_symlink():
            raise ValueError()
        previous_upstream = upstream.read_bytes()
    step(stage, "Verified release layout and available disk")
    stage = "Verify nginx and worker ownership"
    write("running", "Running · " + stage)
    mapping = review_site()
    if prior:
        for link, scope in project["links"].items():
            if link.startswith(("supervisor:", "systemd:")) and scope == "exclusive":
                verify_worker(project, *link.split(":", 1))
                if owner_mode:
                    supervisor_command(link.split(":", 1)[1], preflight=True)
    result["previous"] = str(prior or "")
    step(stage, "Verified enabled site and linked workers")
    open_preview = False
    monitor_spec = None
    provision = project["settings"].get("provision", "")
    if not owner_mode and cfg.get("scheme") == "https" and re.fullmatch("[0-9a-f]{32}", provision) and not args.get("rollback"):
        metadata = Path("/var/lib/harbor/projects") / provision
        if (metadata / "tls").is_file():
            stage = "Verify certificate enrollment"
            saved = json.loads((metadata / "plan.json").read_text())
            if not saved.get("tls") or any(saved[k] != project[k] for k in ("owner", "domain", "root")):
                raise ValueError()
            write("running", "Running · " + stage)
            with open("../nginx.lock", "a") as enrollment_lock:
                fcntl.flock(enrollment_lock, fcntl.LOCK_EX)
                if review_site() != mapping:
                    raise ValueError()
                enroll_certificate(domain, renewal_hook)
            step(stage)
            monitor_spec = saved
            open_preview = (not prior and token == provision and saved.get("profile") == "laravel-production-v1"
                            and saved.get("publicPreview") is True)
    elif (not owner_mode and cfg.get("scheme") == "http" and re.fullmatch("[0-9a-f]{32}", provision)
          and not args.get("rollback")):
        saved = json.loads((Path("/var/lib/harbor/projects") / provision / "plan.json").read_text())
        if not saved.get("tls") and all(saved[k] == project[k] for k in ("owner", "domain", "root")):
            monitor_spec = saved
    if switch_schema or rebuilt:
        stage = "Check retained database and release pairing"
        if (owner_mode or not prior or proxy or project["kind"]!="Laravel PHP" or cfg.get("migrate")
                or not cfg.get("initiator") or cfg.get("scheduler")=="yes" or cfg["scheme"]!="https"
                or any(k.startswith(("supervisor:","systemd:","cron:")) for k in project["links"])
                or identity(str(root),cfg["runtimeSchema"])!=cfg["runtimeAccount"]):
            raise ValueError()
        database_guard(prior)
        if switch_schema:
            if (reviewed or bool(recipe)==bool(args.get("rollback")) or
                    user("git","rev-parse","HEAD",cwd=prior)!=cfg["sourceRevision"] or
                    cfg["sourceSchema"]!=cfg["runtimeSchema"] or (recipe and switch_schema!=rebuilt)):
                raise ValueError()
        elif cfg["runtimeSchema"]!=rebuilt:
            raise ValueError()
    if args.get("rollback"):
        stage = "Validate rollback"
        write("running", "Running · " + stage)
        candidate = Path(args["rollback"])
        if (
            candidate.parent != releases
            or not candidate.is_dir()
            or candidate.resolve() != candidate
            or candidate == prior
        ):
            raise ValueError()
    else:
        stage = "Clone repository"
        write("running", "Running · " + stage)
        repo = project["repo"]
        branch = project["branch"]
        if not repo or not branch:
            raise ValueError()
        ref = user(
            "git", "ls-remote", "--exit-code", "--heads", repo, "refs/heads/" + branch, timeout=30
        ).split()[0]
        if cfg.get("expectedRevision") and cfg["expectedRevision"] != ref:
            stage = "Branch changed since preview. Review the new commit."
            raise ValueError()
        user("git", "clone", "--quiet", "--single-branch", "--branch", branch, "--", repo, str(candidate))
        if user("git", "rev-parse", "HEAD", cwd=candidate) != ref:
            raise ValueError()
        selected = cfg.get("selectedRevision")
        if selected and selected != ref:
            stage = "Verify selected commit belongs to the reviewed branch"
            if not re.fullmatch(r"[a-f0-9]{40}|[a-f0-9]{64}", selected):
                raise ValueError()
            user("git", "merge-base", "--is-ancestor", selected, ref, cwd=candidate)
            user("git", "checkout", "--detach", selected, cwd=candidate)
            if user("git", "rev-parse", "HEAD", cwd=candidate) != selected:
                raise ValueError()
            ref = selected
        step(stage, ref)
        result["revision"] = ref
        result["candidate"] = str(candidate)
        if recipe:
            stage = "Verify isolated rehearsal and unchanged migration files"
            check_recipe(recipe,candidate,cfg["sourceRevision"],ref)
            step(stage)
        elif reviewed:
            stage = "Verify approved schema and release"
            if owner_mode or not prior or project["kind"]!="Laravel PHP" or cfg.get("migrate") or not cfg.get("runtimeAccount") or not cfg.get("initiator"):
                raise ValueError()
            old=user("git","rev-parse","HEAD",cwd=prior)
            def approved_tree():
                return migration_manifest(lambda *cmd:user("git",*cmd,cwd=candidate),old,ref)
            if not old or approved_tree()!=reviewed:
                raise ValueError()
            step(stage,"Encrypted backup restored and migration rehearsed on this Mac")
        elif (cfg.get("initiator") or cfg.get("runtimeAccount")) and prior and project["kind"] in ("Laravel PHP","Laravel Go"):
            stage = "Review changed database migrations under Deployments"
            if user("git","diff","--name-only",user("git","rev-parse","HEAD",cwd=prior),ref,"--","database/migrations","database/harbor-legacy-migrations.json",cwd=candidate):
                raise ValueError()
        stage = "Verify runtime requirements against pinned checkout"
        check_runtime()
        stage = "Link shared files"
        write("running", "Running · " + stage)
        if (owner_mode or rebuilt) and ((candidate / ".env").exists() or (candidate / ".env").is_symlink()):
            raise ValueError()
        if rebuilt:
            storage = root / ("storage-"+rebuilt)
            if recipe:
                user("mkdir","-m","700",str(storage))
            if storage.resolve(strict=True)!=storage or storage.owner()!=owner or storage==(prior/"storage").resolve() and recipe:
                raise ValueError()
            for sub in ("app/private","app/public","framework/cache/data","framework/sessions","framework/views","logs"):
                user("mkdir","-p",str(storage/sub))
            if (candidate/"storage").exists():
                user("mv","-T","storage",".harbor-original-storage",cwd=candidate)
            user("ln","-s",str(storage),"storage",cwd=candidate)
        for name in ([] if rebuilt or owner_mode and project["kind"] == "Static site" else [".env", "storage"]):
            source = next((x for x in [root / "shared" / name, root / name] if x.exists()), None)
            if source is None:
                if project["kind"] == "Laravel PHP" or (name == ".env" and project["kind"] == "Laravel Go"):
                    raise ValueError()
                continue
            if (candidate / name).exists() or (candidate / name).is_symlink():
                user("mv", "-T", str(candidate / name), str(candidate / (".harbor-original-" + name)))
            user("ln", "-s", str(source), str(candidate / name))
        step(stage)
        stage = "Build"
        write("running", "Running · " + stage)
        if rebuilt:
            build_rebuilt_site()
            step(stage,"Dependencies installed and assets compiled")
            stage="Verify isolated database and cache production settings"
            write("running", "Running · "+stage)
            if recipe:
                check_recipe(recipe,candidate,cfg["sourceRevision"],ref)
            runtime_env = rebuild_database(rebuilt,recipe)
            cache_rebuilt_site()
            runtime_env = {}
        else:
            hook("build")
        step(stage, "Build completed")
        if cfg.get("migrate", "").strip():
            stage = "Migrate"
            write("running", "Running · " + stage)
            migrated = True
            hook("migrate")
            step(stage, "Verify database compatibility before rollback")
    result["revision"] = user("git", "rev-parse", "HEAD", cwd=candidate)
    result["candidate"] = str(candidate)
    if proxy:
        stage = "Candidate health"
        write("running", "Running · " + stage)
        start_proxy()
        step(stage, "All instances ready")
    if switch_schema and args.get("rollback") and result["revision"]!=cfg["switchRevision"]:
        raise ValueError()
    if cfg.get("runtimeAccount"):
        stage="Verify runtime database identity"
        database_guard(prior)
        database_guard(candidate)
        step(stage,"Current and target database accounts matched")
    if reviewed:
        stage = "Verify migration inputs"
        write("running", "Running · " + stage)
        if (args.get("rollback") or result["revision"]!=ref or current.resolve()!=prior or
                user("git","rev-parse","HEAD",cwd=prior)!=old or approved_tree()!=reviewed or
                user("git","status","--porcelain","--untracked-files=all","--","database/migrations","database/harbor-legacy-migrations.json",cwd=candidate)):
            raise ValueError()
        plan=json.loads(reviewed)
        stage = "Apply reviewed columns and verify migration history"
        write("running", "Running · " + stage)
        migrated = bool(plan["files"])
        try:
            reviewed_schema(project,cfg,plan)
        except LedgerMismatch:
            stage = "Migration history mismatch. Compare the live database with the approved legacy manifest"
            raise
        except SchemaDrift:
            stage = "Schema or ledger differs from rehearsal. Check for a partially applied migration"
            raise
        stage = "Verify previous release against updated database"
        write("running", "Running · " + stage)
        database_guard(prior)
        verify()
        step(stage,", ".join(f["name"] for f in plan["files"]))
        stage = "Check Laravel migration status"
        write("running", "Running · " + stage)
        state=user("php"+project["settings"]["php"],"artisan","migrate:status","--no-ansi",cwd=candidate,timeout=30)
        if "Pending" in state or any(f["name"] not in state for f in plan["files"]) or "Ran" not in state:
            raise ValueError()
        step(stage,"No pending migrations")
    if (switch_schema or rebuilt) and not args.get("rollback"):
        stage="Verify isolated migration history"
        state=user("php"+project["settings"]["php"],"artisan","migrate:status","--no-ansi",cwd=candidate,timeout=30)
        if "Pending" in state or "Ran" not in state or (recipe and any(k not in state for k in recipe["files"])):
            raise ValueError()
        step(stage)
    stage = "Activation"
    write("running", "Running · " + stage)
    if (current.resolve() if current.is_symlink() else None) != prior:
        raise ValueError()
    nginx_lock = open("../nginx.lock", "a")
    fcntl.flock(nginx_lock, fcntl.LOCK_EX)
    if review_site() != mapping or (proxy and upstream.read_bytes() != previous_upstream):
        raise ValueError()
    if (current.resolve() if current.is_symlink() else None) != prior:
        raise ValueError()
    if proxy:
        verify_candidates()
    if switch_schema or rebuilt:
        stage = "Verify retained storage and database pairing"
        check_storage_pair()
    switch(candidate)
    activated = True
    if proxy:
        content = "".join("# " + name + "\n" for name in new_units) + "".join(
            "server 127.0.0.1:" + str(port) + ";\n" for port in ports
        )
        definitions = {
            unit + ".service": hashlib.sha256(
                (Path("/etc/systemd/system") / (unit + ".service")).read_bytes()
            ).hexdigest()
            for unit in new_units
        }
        definitions["upstream"] = hashlib.sha256(content.encode()).hexdigest()
        Path("proxy.json").write_text(json.dumps(definitions))
        reload_proxy(content.encode())
    step(stage, str(candidate))
    stage = "Live health"
    write("running", "Running · " + stage)
    verify()
    step(stage, "HTTP 2xx")
    stage = "Post-deployment"
    write("running", "Running · " + stage)
    if not args.get("rollback") and not rebuilt:
        hook("post")
    workers()
    verify()
    if proxy:
        verify_candidates()
    if cfg.get("scheduler") == "yes" and not prior:
        command = "php" + cfg["php"] + " artisan" if project["kind"] == "Laravel PHP" else "./app"
        entry = "* * * * * cd " + str(current) + " && " + command + " schedule:run"
        if project["settings"].get("schedulerScript") == "yes":
            entry = "* * * * * cd " + str(current) + " && PATH=/opt/harbor/sites/"+owner+"/bin:/usr/bin:/bin /bin/bash provision/crontab/scheduler.sh"
        old = subprocess.run(["crontab", "-u", owner, "-l"], capture_output=True, text=True)
        if old.returncode and "no crontab for" not in old.stderr:
            raise ValueError()
        if entry not in old.stdout.splitlines():
            subprocess.run(
                ["crontab", "-u", owner, "-"], input=old.stdout + entry + "\n", check=True, text=True
            )
    step(stage, "Verified")
    if open_preview:
        stage = "Verify password-free HTTPS access"
        write("running", "Running · " + stage)
        access = review_production(dict(action="open_preview", token=provision, domain=domain, owner=owner,
                                        root=str(root), current=str(candidate), revision=result["revision"]), initial=True)
        if not access["publicPreview"] or not access["previewVerified"]:
            raise ValueError()
        step(stage, "Public preview verified")
except Exception:
    step(stage, "Check configuration and permissions. Command output suppressed.", "failed")
    summary = stage + " failed."
    if recipe:
        summary += " Inspect the isolated schema and storage before retrying. Never reset either database."
    safe_to_stop = not activated or not proxy
    if activated:
        recovery_errors = []
        try:
            if current.resolve() != candidate:
                raise RuntimeError()
            if prior:
                switch(prior)
            else:
                user("unlink", str(current))
        except Exception:
            recovery_errors.append("release link")
        if proxy:
            try:
                reload_proxy(previous_upstream)
                safe_to_stop = True
            except Exception:
                recovery_errors.append("nginx")
        if prior and "release link" not in recovery_errors:
            try:
                workers()
            except Exception:
                recovery_errors.append("workers")
            try:
                verify()
            except Exception:
                recovery_errors.append("live health")
        if recovery_errors:
            summary += " Recovery failed. Check traffic immediately. Review " + ", ".join(recovery_errors) + "."
        elif prior:
            summary += " Previous release restored and verified."
        else:
            summary += " No previous release."
    if migrated:
        summary += " Verify columns, migration ledger and account lock before retrying. Code rollback does not revert schema." if reviewed else " Review database changes manually."
    if safe_to_stop:
        try:
            stop_units(new_units)
        except Exception:
            summary += " Check candidate units."
    else:
        summary += " Candidate services retained until nginx routing is verified."
    write("failed", summary)
else:
    try:
        if proxy:
            time.sleep(2)
            stop_units(re.findall(r"^# (harbor-web-[a-f0-9]+-\d+)$", previous_upstream.decode(), re.M))
    except Exception:
        step("Cleanup", "Review retained releases and services", "warning")
    else:
        if not args.get("rollback"):
            try:
                removed = prune_releases(releases, candidate, prior, account.pw_uid, anchor=cfg.get("legacyAnchor"))
                step("Retention", f"Kept up to three releases. Removed {removed}.")
            except Exception:
                step("Retention", "Review extra releases for shared files or changed ownership", "warning")
    summary = "Active release verified"
    if monitor_spec:
        stage = "Set up monitoring"
        write("running", "Running · " + stage)
        try:
            route = None
            if monitor_spec["tls"] and (not monitor_spec.get("profile") or
                    (Path("/etc/nginx/harbor") / (owner+".access")).read_text() in ("", "# Harbor public preview\n")):
                route = (cfg["health"], verify())
            units = site_units(monitor_spec)
            nginx_lock.close()
            monitor_deployment(domain, route, units, monitor_spec["tls"])
            step(stage, "Verified local monitoring" + (" including " + route[0] if route else " without a public HTTPS route"))
        except Exception:
            summary += ". Review monitoring configuration and latest checks."
            step(stage, "Monitoring unconfirmed. Compare live configuration and review incidents.", "warning")
    write("success", summary)
