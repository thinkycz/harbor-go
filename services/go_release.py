"""Interactive Ubuntu and Debian Laravel Go release. Root owns configuration and release pointers."""
import base64
import fcntl
import hashlib
import os
from pathlib import Path
import pwd
import re
import secrets
import shutil
import socket
import subprocess
import sys
import tempfile
import time

def run(*args, **kw):
    try:
        return subprocess.run(args, check=True, **kw)
    except subprocess.CalledProcessError as exc:
        import traceback
        reason=traceback.extract_stack()[-2]
        print("\n\x1e"+reason.name+" line "+str(reason.lineno)+" exit "+str(exc.returncode),flush=True)
        raise

def output(*args):
    return subprocess.check_output(args, text=True).strip()

def require(condition, message):
    if not condition:
        raise SystemExit(message)

def write(path, data, mode=0o600):
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(data)
    tmp.chmod(mode)
    tmp.replace(path)

def sql(query):
    run("runuser","-u","postgres","--","psql","-Xq","-v","ON_ERROR_STOP=1",input=query.encode())

def query(q):
    return output("runuser","-u","postgres","--","psql","-XAtqc",q)

def file_sha256(f):
    digest=hashlib.sha256()
    for block in iter(lambda: f.read(1048576), b""):
        digest.update(block)
    return digest.hexdigest()


def install():
    arch={"aarch64":"arm64","x86_64":"amd64"}.get(os.uname().machine)
    require(arch,"Expected Linux arm64 or amd64")
    require(shutil.disk_usage("/").free>3*1024**3,"Need 3 GiB free")
    if "expected_target" in globals():
        require(shutil.which("psql") and go.exists(),"Install PostgreSQL and Go before using this workflow")
    elif not all(shutil.which(x) for x in ["psql","restic"]):
        env=dict(os.environ,DEBIAN_FRONTEND="noninteractive",NEEDRESTART_MODE="l")
        run("apt-get","update",env=env)
        run("apt-get","-y","--no-install-recommends","--no-remove","install","postgresql","restic",env=env)
    run("systemctl","enable","--now","postgresql")
    require(query("show listen_addresses") in ("localhost","127.0.0.1","::1"),"PostgreSQL must be local")
    if not go.exists():
        with tempfile.TemporaryDirectory(dir="/opt") as folder:
            tar=Path(folder)/"go.tar.gz"
            run("curl","-fsSL","--proto","=https","-o",tar,f"https://go.dev/dl/go1.27.5.linux-{arch}.tar.gz")
            with tar.open("rb") as f:
                require(file_sha256(f)==("174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91" if arch=="amd64" else "6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb"),"Go checksum mismatch")
            run("tar","-xzf",tar,"-C",folder)
            (Path(folder)/"go").rename(go)
    require("go1.27.5 linux/"+arch in output(go/"bin/go","version"),"Wrong Go version")

def database(rotate=False):
    role=query(f"select rolname from pg_roles where rolname='{user}'")
    db=query(f"select pg_get_userbyid(datdba) from pg_database where datname='{user}'")
    secret=state/"password"
    if not secret.exists():
        require(not role and not db,"Database or role already exists")
        write(secret,secrets.token_hex(32))
    require(not db or db==user,"Unexpected database owner")
    if not role:
        sql(f'CREATE ROLE "{user}" LOGIN;')
    if not db:
        sql(f'CREATE DATABASE "{user}" OWNER "{user}";')
    if rotate:
        write(secret,secrets.token_hex(32))
    password=secret.read_text()
    sql(f"""ALTER ROLE "{user}" PASSWORD '{password}';
REVOKE ALL ON DATABASE "{user}" FROM PUBLIC;""")
    url=f"DATABASE_URL=postgres://{user}:{password}@127.0.0.1:5432/{user}?sslmode=disable"
    env=shared/".env"
    if env.exists():
        body=re.sub("^DATABASE_URL=.*$",url,env.read_text(),flags=re.M)
    else:
        body=f"""APP_NAME={user.capitalize()}
APP_ENV=production
APP_DEBUG=false
APP_KEY=base64:{base64.b64encode(secrets.token_bytes(32)).decode()}
APP_URL=https://{domain}
{url}
SESSION_DRIVER=database
SESSION_ENCRYPT=true
CACHE_STORE=database
QUEUE_CONNECTION=database
FILESYSTEM_DISK=local
MAIL_MAILER=log
ACCOUNTS_ENABLED=false
AI_ENABLED=false
BILLING_ENABLED=false
PLANNER_PROJECTS=100
PLANNER_SETS=100
PLANNER_BYTES=1000000000
"""
    write(env,body,0o640)
    shutil.chown(env,group=user)

def unit(name, command, timer=None, directory=None):
    service=prefix+name
    runtime="" if name=="backup" else f"""User={user}
WorkingDirectory={directory or current}
NoNewPrivileges=yes
PrivateTmp=yes
ProtectHome=yes
ProtectSystem=strict
ReadWritePaths={shared}/storage"""
    kind="Type=oneshot" if timer else "Restart=always\nRestartSec=4"
    write(units/(service+".service"),f"""[Unit]
After=network.target postgresql.service
[Service]
{runtime}
{kind}
ExecStart={command}
[Install]
WantedBy=multi-user.target
""",0o644)
    if timer:
        write(units/(service+".timer"),f"""[Timer]
OnCalendar={timer}
Persistent=true
AccuracySec=1s
[Install]
WantedBy=timers.target
""",0o644)

def backups():
    script=state/"backup"
    if not (state/"key").exists():
        write(state/"key",secrets.token_urlsafe(48))
    write(script,f"""#!/bin/bash
set -euo pipefail
umask 077
cd {state}
exec 9>backup.lock
flock -n 9
export RESTIC_PASSWORD_FILE={state}/key RESTIC_REPOSITORY={state}/repo
if [[ ! -e repo/config ]]; then restic init; fi
if [[ ${{1:-}} == verify ]]; then
  restic check --read-data
  restic dump latest {state}/db.dump >verify.dump
  trap 'rm -f verify.dump' EXIT
  pg_restore --file=/dev/null verify.dump
  exit
fi
trap 'rm -f db.dump' EXIT
runuser -u postgres -- pg_dump -Fc {user} >db.dump
restic backup --quiet {state}/db.dump {state}/password {shared}/.env {shared}/storage
restic forget --keep-daily 7 --prune
restic check
touch backup-ok
""",0o700)
    unit("backup",script,"*-*-* 02:35:00")

def activate(target):
    tmp=root/"current.new"
    tmp.unlink(missing_ok=True)
    tmp.symlink_to(target)
    tmp.replace(current)
    run("systemctl","restart",prefix+"web")
    for _ in range(45):
        if subprocess.call(["curl","-fs","--max-time","2","-H","Host: "+domain,"-o","/dev/null",f"http://127.0.0.1:{port}/up"])==0:
            run("systemctl","restart",prefix+"worker-0",prefix+"schedule.timer")
            return
        time.sleep(1)
    raise RuntimeError("Readiness failed")

def nginx_workers():
    workers = {line.strip().split()[0] for line in output("ps","-C","nginx","-o","pid=,args=").splitlines()
               if "nginx: worker process" in line}
    if not workers:
        raise RuntimeError("No nginx workers")
    return workers


def route(text):
    write(site,text,0o644)
    run("nginx","-t")
    before=nginx_workers()
    run("systemctl","reload","nginx")
    # systemctl reload returns before the old connections have drained.
    for _ in range(300):
        if not (before & nginx_workers()):
            return
        time.sleep(0.2)
    raise RuntimeError("Previous nginx workers are still draining")


def public_health():
    for endpoint in ["/up","/"]:
        code=output("curl","-sS","--max-time","10","--resolve",domain+":443:127.0.0.1",
                    "-w","%{http_code}","-o","/dev/null","https://"+domain+endpoint)
        if code!="200":
            raise RuntimeError("Unexpected HTTPS response")


def ready(service, address, target):
    for _ in range(80):
        try:
            pid=int(output("systemctl","show",service,"-p","MainPID","--value"))
            if pid>1 and Path(f"/proc/{pid}/cwd").resolve()==target:
                sockets={os.readlink(fd) for fd in Path(f"/proc/{pid}/fd").iterdir()}
                bound=any(row[1]==f"0100007F:{address:04X}" and row[3]=="0A" and
                          "socket:["+row[9]+"]" in sockets
                          for row in (line.split() for line in Path("/proc/net/tcp").read_text().splitlines()[1:]))
                if bound and output("curl","-s","--max-time","2","-H","Host: "+domain,
                                    "-w","%{http_code}","-o","/dev/null",f"http://127.0.0.1:{address}/up")=="200":
                    return
        except (OSError,subprocess.CalledProcessError):
            pass
        time.sleep(0.25)
    raise RuntimeError("Web listener did not become ready")


def overlap(old,target,prior):
    print("Harbor: handoff",flush=True)
    service=prefix+"web-candidate"
    unitfile=units/(service+".service")
    upstream=f"proxy_pass http://127.0.0.1:{port};"
    docroot=f"root {current}/public;"
    if (not prior or site.is_symlink() or enabled.resolve()!=site or prior.count(upstream)!=1
            or prior.count(docroot)!=1 or os.path.lexists(unitfile) or not current.is_symlink()):
        raise RuntimeError("Review nginx or a previous cutover")
    for path in (old,target):
        if (path.parent!=releases or not re.fullmatch(r"[0-9]{16,20}-[a-f0-9]{12}",path.name)
                or path.resolve(strict=True)!=path or not (path/"app").is_file()):
            raise RuntimeError("Invalid release path")
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0))
        alternate=sock.getsockname()[1]
    stage=prior.replace(upstream,f"proxy_pass http://127.0.0.1:{alternate};").replace(docroot,f"root {target}/public;")
    unit("web-candidate",f"{target}/app serve --host=127.0.0.1 --port={alternate}",directory=target)
    routed=False
    switched=False
    safe=True
    try:
        run("systemctl","daemon-reload")
        run("systemctl","enable","--now",service)
        ready(service,alternate,target)
        if current.resolve()!=old or site.read_text()!=prior:
            raise RuntimeError("Website changed while building")
        routed=True
        safe=False
        route(stage)
        public_health()
        switched=True
        activate(target)
        ready(prefix+"web",port,target)
        route(prior)
        public_health()
        write(state/"previous",old.name)
        safe=True
    except Exception:
        if routed:
            if switched:
                if site.read_text()!=stage:
                    route(stage)
                activate(old)
                ready(prefix+"web",port,old)
            route(prior)
            public_health()
            safe=True
        raise
    finally:
        # Keep the second unit running if nginx may still be using it.
        if safe:
            run("systemctl","disable","--now",service)
            unitfile.unlink()
            run("systemctl","daemon-reload")
    print("Overlapping web handoff verified",flush=True)
    print("Serving",domain,target.name,flush=True)


def publish(target):
    old=current.resolve() if current.exists() else None
    prior=site.read_text() if site.exists() else None
    if old:
        return overlap(old,target,prior)
    try:
        activate(target)
        challenge=Path("/var/www/harbor-acme",domain)
        challenge.mkdir(parents=True,exist_ok=True,mode=0o755)
        http=f"""server {{
 listen 80;
 server_name {domain};
 location ^~ /.well-known/acme-challenge/ {{ root {challenge}; }}
 location / {{ return 301 https://{domain}$request_uri; }}
}}
"""
        cert=Path("/etc/letsencrypt/live",domain)
        if not (cert/"fullchain.pem").exists():
            write(site,http,0o644)
            if not enabled.is_symlink():
                enabled.symlink_to(site)
            run("nginx","-t")
            run("systemctl","reload","nginx")
            run("certbot","certonly","--webroot","-w",challenge,"--non-interactive","--keep-until-expiring","--cert-name",domain,"-d",domain)
        write(site,http+f"""server {{
 listen 443 ssl;
 server_name {domain};
 ssl_certificate {cert}/fullchain.pem;
 ssl_certificate_key {cert}/privkey.pem;
 ssl_protocols TLSv1.2 TLSv1.3;
 client_max_body_size 32m;
 root {current}/public;
 location /build/ {{ try_files $uri =404; }}
 location /catalog/ {{ try_files $uri =404; }}
 location / {{
  proxy_set_header Host $host;
  proxy_set_header X-Forwarded-Proto $scheme;
  proxy_set_header X-Forwarded-For $remote_addr;
  proxy_pass http://127.0.0.1:{port};
 }}
}}
""",0o644)
        if not enabled.is_symlink():
            enabled.symlink_to(site)
        run("nginx","-t")
        run("systemctl","reload","nginx")
        for endpoint in ["/up","/"]:
            run("curl","-fsS","--retry","10","--retry-all-errors","--retry-delay","2","--max-time","10","--resolve",domain+":443:127.0.0.1","-o","/dev/null","https://"+domain+endpoint)
    except Exception:
        enabled.unlink(missing_ok=True)
        run("nginx","-t")
        run("systemctl","reload","nginx")
        current.unlink(missing_ok=True)
        run("systemctl","stop",prefix+"web",prefix+"worker-0",prefix+"schedule.timer")
        raise
    print("Serving",domain,target.name,flush=True)

def verify_restore():
    run(state/"backup","verify")
    scratch="harbor_check_"+secrets.token_hex(8)
    env=dict(os.environ,RESTIC_PASSWORD_FILE=str(state/"key"),RESTIC_REPOSITORY=str(state/"repo"))
    sql(f'CREATE DATABASE "{scratch}" OWNER "{user}";')
    try:
        with tempfile.TemporaryDirectory(dir=state) as target:
            run("restic","restore","latest","--target",target,env=env)
            restored=Path(target)
            require((restored/shared.relative_to("/")/".env").is_file(),"Missing environment")
            require((restored/shared.relative_to("/")/"storage").is_dir(),"Missing storage")
            with (restored/state.relative_to("/")/"db.dump").open("rb") as dump:
                run("runuser","-u",user,"--","pg_restore","--exit-on-error","--no-owner","--no-acl","-d",scratch,stdin=dump)
            require(output("runuser","-u",user,"--","psql","-XAt",scratch,"-c","select count(*)>0 from pg_tables where schemaname='public'")=="t","Empty restore")
    finally:
        sql(f'DROP DATABASE "{scratch}";')
    print("Verified storage and database recovery")

def enroll():
    import json
    registry=Path("/etc/harbor/renewals.json")
    hook=Path("/etc/letsencrypt/renewal-hooks/deploy/harbor")
    for item in [registry,hook]:
        require(item.is_file() and not item.is_symlink() and item.stat().st_uid==0 and not item.stat().st_mode & 0o022,"Unsafe enrollment file")
    cert=Path("/etc/letsencrypt/live",domain)
    names=output("openssl","x509","-in",cert/"cert.pem","-noout","-ext","subjectAltName").splitlines()
    require(len(names)==2 and names[1].strip()=="DNS:"+domain,"Expected single domain certificate")
    original=registry.read_text()
    approved=json.loads(original)
    require(approved.get(domain,[domain])==[domain],"Mismatched enrollment")
    approved[domain]=[domain]
    write(registry,json.dumps(approved))
    try:
        run(hook,env=dict(os.environ,RENEWED_LINEAGE=str(cert),RENEWED_DOMAINS=domain))
    except Exception:
        write(registry,original)
        raise
    run("systemctl","is-active","certbot.timer")
    run("certbot","renew","--cert-name",domain,"--dry-run","--no-directory-hooks","--no-random-sleep-on-renew","-n")

def monitor():
    import json
    config=Path("/etc/harbor/continuity.json")
    require(Path("/usr/local/lib/harbor/.local-monitor-v1").is_file() and not config.is_symlink() and config.stat().st_uid==0,"Local Harbor monitor required")
    before=config.read_text()
    data=json.loads(before)
    require(data.get("mode")=="local","Not a local monitor")
    url="https://"+domain+"/up"
    run("curl","-fsS","--max-time","10","-o","/dev/null",url)
    if url not in data["routes"]:
        data["routes"][url]=200
        write(config,json.dumps(data))
        try:
            run("systemctl","start","harbor-monitor.service")
        except Exception:
            write(config,before)
            raise
    print("Monitoring",url)

def check_initial():
    require(not any(os.path.lexists(p) for p in (state/"domain",state/"password",root.parent,site,enabled)), "Existing site requires backup and review")

def deploy():
    print("Harbor: dependencies",flush=True)
    install()
    home=root.parent
    if not home.exists():
        run("useradd","--user-group","--create-home","--home-dir",home,"--shell","/usr/sbin/nologin",user)
        shutil.chown(home,user="root",group="root")
        home.chmod(0o755)
    require(home.stat().st_uid==0 and pwd.getpwnam(user).pw_dir==str(home),"Unsafe project home")
    for d in [root,releases,shared]:
        d.mkdir(exist_ok=True,mode=0o755)
    for d in [shared/"storage",shared/"cache"]:
        if not d.exists():
            d.mkdir(mode=0o700)
            shutil.chown(d,user=user,group=user)
    if "expected_target" not in globals():
        database()
        backups()
        if current.exists():
            run(state/"backup")
    elif not current.exists():
        database()
    else:
        require((shared/".env").is_file() and (state/"password").is_file(),"Missing shared configuration")
    target=releases/(str(time.time_ns())+"-"+sha[:12])
    target.mkdir(mode=0o755)
    shutil.chown(target,user=user,group=user)
    def build(*args,**kw):
        run("runuser","-u",user,"--","env","-i","HOME="+str(shared/"cache"),"PATH="+str(go)+"/bin:/usr/bin:/bin","GOTOOLCHAIN=local",*args,cwd=target,**kw)
    with open(archive,"rb") as f:
        require(file_sha256(f)==digest,"Source hash mismatch")
        f.seek(0)
        build("tar","xzf","-",stdin=f)
    if (target/"storage").exists():
        build("cp","-rn","storage/.",str(shared/"storage"))
        build("rm","-rf","storage")
    build("ln","-s",str(shared/"storage"),"storage")
    build("ln","-s",str(shared/".env"),".env")
    if (target/"package.json").exists():
        print("Harbor: assets",flush=True)
        build("npm","ci","--no-audit","--no-fund")
        build("npm","run","build")
        build("rm","-rf","node_modules")
    print("Harbor: compile",flush=True)
    build("go","build","-p","2","-trimpath","-o","app",".")
    if "expected_target" in globals() and current.exists():
        print("Harbor: schema",flush=True)
        def migrations(base):
            return {str(p.relative_to(base)):hashlib.sha256(p.read_bytes()).digest() for p in (base/"database/migrations").rglob("*") if p.is_file() and not p.is_symlink()}
        require(migrations(target)==migrations(current.resolve()),"Review migrations first")
    else:
        build("./app","migrate","--force")
    print("Harbor: services",flush=True)
    unit("web",f"{current}/app serve --host=127.0.0.1 --port={port}")
    unit("worker-0",f"{current}/app queue:work")
    unit("schedule",f"{current}/app schedule:run","*-*-* *:*:00")
    run("systemctl","daemon-reload")
    run("systemctl","enable",prefix+"web.service",prefix+"worker-0.service",prefix+"schedule.timer")
    if "expected_target" not in globals():
        run(state/"backup")
        verify_restore()
    initial=not current.exists()
    publish(target)
    if initial:
        for job,marker in [(monitor,"/usr/local/lib/harbor/.local-monitor-v1"),(enroll,"/etc/harbor/renewals.json")]:
            if Path(marker).is_file():
                try:
                    job()
                except Exception:
                    print("HARBOR FOLLOW-UP REQUIRED",job.__name__,flush=True)
    try:
        previous=state/"previous"
        removed=prune_releases(releases,target,releases/previous.read_text() if previous.exists() else None,
                               pwd.getpwnam(user).pw_uid,postgres=True)
        print("Retention verified",removed,flush=True)
    except Exception:
        print("HARBOR FOLLOW-UP REQUIRED retention",flush=True)

if __name__=="__main__":
    os.umask(0o022)
    user,domain,sha,mode,archive,digest=bytes.fromhex(sys.argv[1]).decode().split("|")
    require(re.fullmatch("[a-z][a-z0-9_]{1,25}",user) and re.fullmatch(r"([a-z0-9-]+\.)+[a-z]{2,63}",domain) and re.fullmatch("[0-9a-f]{40}",sha),"Invalid project")
    go=Path("/opt/go1.27.5")
    root=Path("/var/www",user,user)
    releases,shared,current=root/"releases",root/"shared",root/"current"
    prefix="harbor-"+user+"-"
    units=Path("/etc/systemd/system")
    site=Path("/etc/nginx/sites-available",domain)
    enabled=Path("/etc/nginx/sites-enabled",domain)
    state=Path("/var/lib/harbor-go",user)
    state.mkdir(mode=0o700,parents=True,exist_ok=True)
    lock=open(state/"lock","w")
    fcntl.flock(lock,fcntl.LOCK_EX|fcntl.LOCK_NB)
    if mode=="provision":
        check_initial()
        mode="deploy"
    if not (state/"domain").exists():
        require(mode=="deploy" and not any(os.path.lexists(p) for p in (root.parent,site,enabled)) and not list(units.glob(prefix+"*")) and subprocess.call(["id","-u",user],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)!=0,"Existing resources")
        with socket.socket() as sock:
            for candidate in range(18141, 19000):
                try:
                    sock.bind(("127.0.0.1",candidate))
                    break
                except OSError:
                    continue
            else:
                raise SystemExit("No available port")
            write(state/"port",str(sock.getsockname()[1]))
        write(state/"domain",domain)
    require((state/"domain").read_text()==domain,"Domain mismatch")
    port=int((state/"port").read_text())
    if "expected_target" in globals():
        print("Prior",current.resolve().name if current.exists() else "-",flush=True)
        if mode=="rollback":
            require(str(releases/(state/"previous").read_text())==expected_target,"Recovery target changed")
    if mode=="deploy":
        deploy()
    elif mode=="rollback":
        publish(releases/(state/"previous").read_text())
    elif mode=="rotate":
        run(state/"backup")
        database(True)
        activate(current.resolve())
    elif mode=="verify":
        verify_restore()
    elif mode=="renewal":
        enroll()
    elif mode=="monitor":
        verify_restore()
        monitor()
    elif mode=="backup":
        run(state/"backup",mode)
