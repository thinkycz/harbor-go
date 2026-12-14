"""Interactive operations restricted to the configured site owner and reviewed targets."""
import datetime
import hashlib
import json
import os
from pathlib import Path
import pwd
import re
import subprocess
import tempfile


def require(ok, message):
    if not ok:
        raise ValueError(message)


def execute(*argv, data=None, timeout=90):
    return subprocess.run(argv, timeout=timeout, check=True, text=True, input=data,
                          capture_output=True).stdout.strip()


def confirm(summary):
    print(summary)
    require(input("Type APPLY to continue or Return to cancel · ") == "APPLY", "Cancelled")


def secure(path):
    for p in (path, *path.parents):
        require(not p.is_symlink() and p.stat().st_uid == 0 and not p.stat().st_mode & 0o022,
                "Untrusted path " + str(p))


def atomic(path, content, mode):
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
        tmp.write(content)
        tmp.flush()
        os.fsync(tmp.fileno())
    Path(tmp.name).chmod(mode)
    Path(tmp.name).replace(path)


def change(path, data, apply, restore, managed=True):
    secure(path.parent)
    require(not path.is_symlink(), "Unexpected symlink")
    old, mode = None, 0o644
    if path.exists():
        secure(path)
        require(path.is_file() and path.stat().st_nlink == 1, "Unexpected file")
        old, mode = path.read_bytes(), path.stat().st_mode & 0o777
        require(not managed or old.startswith(b"# Harbor managed\n"), "Unmanaged file")
    require(old != data, "No change")
    print("Target", path, "before", hashlib.sha256(old or b"").hexdigest())
    confirm("Remove managed entry" if data is None else data.decode() if managed else "Apply reviewed nginx change")
    archive = Path("/etc/harbor/history")
    archive.mkdir(mode=0o700, parents=True, exist_ok=True)
    secure(archive)
    if old is not None:
        receipt = archive / (path.name + "-" + hashlib.sha256(old).hexdigest())
        atomic(receipt, old, 0o600)
        print("Previous configuration", receipt)
    def current():
        require(not path.is_symlink(), "Concurrent change")
        return path.read_bytes() if path.exists() else None
    def write(value):
        if value is None:
            path.unlink()
        else:
            atomic(path, value, mode)
    require(current() == old, "Concurrent change")
    write(data)
    try:
        apply()
    except BaseException:
        require(current() == data, "Concurrent change, inspect manually")
        write(old)
        restore()
        raise


def verify_runtime(runtime):
    require(re.fullmatch(r"/usr/bin/php8\.[0-9]", runtime) and os.access(runtime, os.X_OK),
            "Check the mapped PHP CLI version")
    secure(Path(runtime))


def worker(owner, root, name, action, runtime):
    path = Path("/etc/supervisor/conf.d") / ("harbor-" + name + ".conf")
    group = "harbor-" + name
    data = None
    if action != "remove":
        count = int(input("Processes (1–8) · "))
        queue = input("Queue · ")
        require(1 <= count <= 8 and re.fullmatch("[a-zA-Z0-9_-]{1,60}",queue), "Invalid queue settings")
        data = f"""# Harbor managed
[program:{group}]
directory={root}/current
command={runtime} artisan queue:work --queue={queue} --tries=3 --timeout=60
user={owner}
process_name=%(program_name)s_%(process_num)02d
numprocs={count}
autorestart=true
stopasgroup=true
killasgroup=true
stopwaitsecs=90
""".encode()
    def update():
        execute("supervisorctl","reread")
        execute("supervisorctl","update",group,timeout=240)
    def activate():
        update()
        if data:
            import time
            time.sleep(3)
            require(execute("supervisorctl","status",group+":*").count("RUNNING")==count,"Worker failed")
    change(path,data,activate,update)


def schedule(owner,root,name,action,runtime):
    path = Path("/etc/cron.d") / ("harbor-" + name)
    data = None
    if action=="save":
        minutes = int(input("Run schedule:run every N minutes (1–59) · "))
        require(1 <= minutes <= 59, "Invalid interval")
        data = f"# Harbor managed\n*/{minutes} * * * * {owner} cd {root}/current && {runtime} artisan schedule:run\n".encode()
    elif action in ("enable","disable"):
        secure(path)
        old = path.read_bytes()
        require(old.startswith(b"# Harbor managed\n") and len(old.splitlines())==2, "Unmanaged schedule")
        line = old.splitlines()[1].removeprefix(b"# paused ")
        require(b" cd "+str(root).encode()+b"/current " in line,"Wrong project")
        data = b"# Harbor managed\n"+(b"# paused " if action=="disable" else b"")+line+b"\n"
    check = lambda: execute("systemctl","is-active","cron.service")
    change(path,data,check,check)


def admin(kind, owner, domain, root, version):
    require(os.geteuid()==0, "Interactive sudo required")
    os.environ.clear()
    os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C", HOME="/root")
    os.chdir("/root")
    if kind in ("forge-review", "forge-retire"):
        review(kind == "forge-retire")
        return
    if kind in ("worker","schedule","process"):
        require(re.fullmatch("[a-z_][a-z0-9_-]*",owner) and pwd.getpwnam(owner).pw_uid>=1000,"Invalid owner")
        base = Path(root)
        active = (base / "current").resolve(strict=True)
        layout = (re.fullmatch("/home/"+re.escape(owner)+"/[a-zA-Z0-9._-]+", root)
                  or re.fullmatch("/var/www/"+re.escape(owner)+"/[a-zA-Z0-9_/-]+", root))
        require(layout and base.resolve() == base and base.owner() == owner
                and active.parent == base / "releases" and active.owner() == owner
                and (active / "artisan").is_file(), "Review release layout")
        runtime = "/usr/bin/php" + version
        if kind=="process":
            import configparser
            program=input("Existing Supervisor program · ")
            require(re.fullmatch("[a-zA-Z0-9][a-zA-Z0-9_-]{0,80}",program),"Invalid program")
            conf=Path("/etc/supervisor/conf.d")/(program+".conf")
            secure(conf)
            settings=configparser.ConfigParser(interpolation=None)
            settings.read(conf)
            section=settings["program:"+program]
            require(section["user"]==owner and section["directory"].rstrip("/")==root+"/current",
                    "Process does not belong to this project")
            action=input("start, stop or restart · ")
            require(action in ("start","stop","restart"),"Unsupported action")
            group=program+":*"
            print(execute("supervisorctl","status",group) if action!="start" else "Start stopped program")
            confirm(action+" "+program+" for "+domain)
            execute("supervisorctl",action,group,timeout=240)
            if action!="stop":
                require(execute("supervisorctl","status",group).count("RUNNING")==int(section.get("numprocs","1")),
                        "Verify process state")
            print("Process action completed")
            return
        label = input("Harbor entry name · ")
        require(re.fullmatch("[a-z][a-z0-9-]{0,40}",label),"Invalid name")
        name=hashlib.sha256(root.encode()).hexdigest()[:12]+"-"+label
        if kind=="worker":
            action=input("save or remove · ")
            require(action in ("save","remove"),"Invalid action")
            if action=="save":
                verify_runtime(runtime)
            worker(owner,root,name,action,runtime)
        else:
            action=input("save, enable, disable or remove · ")
            require(action in ("save","remove","enable","disable"),"Invalid action")
            if action=="save":
                verify_runtime(runtime)
            schedule(owner,root,name,action,runtime)
    elif kind=="restart":
        unit=input("Service · ")
        require(unit in ("nginx","redis-server","mysql","php8.4-fpm","supervisor","cron"),"Unapproved service")
        if unit=="nginx":
            execute("nginx","-t")
        execute("systemctl","is-active",unit+".service")
        confirm("Restart "+unit+". Check clients for interruption. Recover with systemctl start "+unit)
        execute("systemctl","restart",unit+".service",timeout=180)
        execute("systemctl","is-active",unit+".service")
    elif kind=="ubuntu-patches":
        patch_security()
    elif kind=="ubuntu-security":
        refresh_security()
    elif kind=="packages":
        pkg=input("Installed Ubuntu package · ")
        require(re.fullmatch("[a-z0-9][a-z0-9+.-]{1,95}",pkg),"Invalid package")
        print(execute("apt-get","-s","--only-upgrade","--no-remove","install",pkg))
        confirm("Upgrade this package? Review dependencies and recovery options first.")
        subprocess.run(["apt-get","-y","--only-upgrade","--no-remove","-o","Dpkg::Options::=--force-confold","install",pkg],stdin=subprocess.DEVNULL,check=True,env=dict(os.environ,DEBIAN_FRONTEND="noninteractive"),timeout=900)
        execute("dpkg-query","-W",pkg)
    elif kind=="monitor":
        execute("systemctl","start","harbor-monitor.service",timeout=180)
        require(execute("systemctl","show","harbor-monitor.service","--property=Result","--value")=="success","Monitor failed")
    elif kind=="disk":
        print(execute("df","-h","/"))
        print("Downloaded package cache (KiB)",execute("du","-sk","/var/cache/apt/archives").split()[0])
        print(execute("journalctl","--disk-usage"))
    elif kind=="clean-cache":
        size=execute("du","-sk","/var/cache/apt/archives").split()[0]
        confirm("Remove cached package downloads only? Up to "+size+" KiB. Installed software and website files are preserved.")
        execute("apt-get","clean")
        print(execute("df","-h","/"))
    elif kind=="firewall":
        print(execute("ufw","status","verbose"))
        port=input("Allow inbound web traffic on TCP 80 or 443 · ")
        require(port in ("80","443"),"Unsupported port")
        print(execute("ufw","--dry-run","allow",port+"/tcp"))
        confirm("Allow "+port+"/tcp. Only remove the rule later if it was newly added.")
        print(execute("ufw","allow",port+"/tcp"))
    elif kind=="mysql-create":
        import getpass
        db=input("New schema and matching localhost user · ")
        require(re.fullmatch("[a-z][a-z0-9]{2,30}",db) and db not in
                ("mysql","root","sys","test","admin","forge"),"Unsupported name")
        require(not execute("mysql","-BN",data=f"SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='{db}'; SELECT User FROM mysql.user WHERE User='{db}'"),"Name is in use")
        confirm("Create "+db+" with a local account and privileges limited to this schema")
        password=getpass.getpass("New application password (hidden) · ")
        require(re.fullmatch("[a-zA-Z0-9!@#$%^&*_+=.?-]{20,128}",password) and
                password==getpass.getpass("Repeat password · "),"Use 20–128 supported characters and repeat exactly")
        execute("mysql",data=f"CREATE USER '{db}'@'localhost' IDENTIFIED BY '{password}' ACCOUNT LOCK")
        try:
            execute("mysql",data=f"CREATE DATABASE `{db}` CHARACTER SET utf8mb4")
            execute("mysql",data=f"GRANT ALL PRIVILEGES ON `{db}`.* TO '{db}'@'localhost'; ALTER USER '{db}'@'localhost' ACCOUNT UNLOCK")
        except BaseException:
            print("Review partial schema creation. No application data has been deleted.")
            raise
        print(execute("mysql","-BN",data=f"SHOW GRANTS FOR '{db}'@'localhost'"))
    elif kind=="database":
        db=input("Existing MySQL schema · ")
        account=input("Existing localhost account · ")
        for value in (db,account):
            require(re.fullmatch("[A-Za-z][A-Za-z0-9_]{0,31}",value) and value.lower() not in ("mysql","root","sys","performance_schema","information_schema"),"Unsupported target")
        def sql(query):
            return execute("mysql","--batch","--skip-column-names",data=query)
        require(sql(f"SELECT SCHEMA_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='{db}'")==db and
                sql(f"SELECT user FROM mysql.user WHERE user='{account}' AND host='localhost'")==account,"Unknown database or user")
        print(sql(f"SHOW GRANTS FOR '{account}'@'localhost'"))
        action=input("inspect, grant or revoke application data access · ")
        require(action in ("inspect","grant","revoke"),"Invalid operation")
        if action!="inspect":
            scoped=db if sql("SELECT @@partial_revokes")=="1" else db.replace("_","\\_")
            direction="TO" if action=="grant" else "FROM"
            query=f"{action.upper()} SELECT,INSERT,UPDATE,DELETE ON `{scoped}`.* {direction} '{account}'@'localhost'"
            confirm(query)
            sql(query)
            print(sql(f"SHOW GRANTS FOR '{account}'@'localhost'"))
    elif kind=="php":
        require(re.fullmatch("[a-z0-9][a-z0-9.-]+",domain),"Unknown domain")
        path=Path("/etc/nginx/sites-available")/domain
        secure(path)
        version=input("PHP-FPM version (8.x) · ")
        require(re.fullmatch(r"8\.[0-9]",version) and Path("/run/php/php"+version+"-fpm.sock").is_socket(),"Unavailable runtime")
        old=path.read_text()
        if "fastcgi_pass" not in old:
            includes=re.findall(r"(?m)^\s*include (forge-conf/[0-9]+/site\.conf);",old)
            require(len(includes)==1,"Review included configuration")
            users=[p for p in path.parent.iterdir() if p.is_file() and includes[0] in p.read_text()]
            require(users==[path],"Shared PHP configuration. Review all sites together.")
            path=Path("/etc/nginx")/includes[0]
            secure(path)
            old=path.read_text()
        updated,n=re.subn(r"(?m)^(\s*fastcgi_pass unix:/var/run/php/php)8\.\d(-fpm\.sock;)$",lambda m:m[1]+version+m[2],old)
        require(n==1,"Review included or shared configuration separately")
        print(domain,"PHP-FPM",version)
        def reload():
            execute("nginx","-t")
            execute("systemctl","reload","nginx")
        change(path,updated.encode(),reload,reload,False)
    elif kind in ("renewal","renew-due"):
        require(re.fullmatch("[a-z0-9][a-z0-9.-]+",domain),"Unknown domain")
        enrolled=Path("/etc/harbor/renewals.json")
        secure(enrolled)
        require(domain in json.loads(enrolled.read_text()),"Unmanaged certificate")
        if kind=="renew-due":
            confirm("Check for a due renewal and run the installed deploy hook for "+domain)
            execute("certbot","renew","--cert-name",domain,"--no-random-sleep-on-renew","-n",timeout=420)
            print("Renewal check finished. Verify the served leaf in Certificates.")
            return
        confirm("Run a staging renewal check for "+domain)
        execute("certbot","renew","--cert-name",domain,"--dry-run","--no-directory-hooks","--no-random-sleep-on-renew","-n",timeout=420)
        for host in json.loads(enrolled.read_text())[domain]:
            require(re.fullmatch("[a-z0-9][a-z0-9.-]+",host),"Invalid host")
            p=Path("/var/lib/harbor-status")/("tls-"+host+".json")
            secure(p)
            record=json.loads(p.read_text())
            record["simulation"]=datetime.datetime.now(datetime.timezone.utc).isoformat()
            atomic(p,json.dumps(record).encode(),0o644)
    else:
        raise ValueError("Unsupported operation")
    print("Completed. Scan again to verify current inventory.")
