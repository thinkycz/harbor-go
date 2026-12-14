"""SSH integration harness. Only for a throwaway Harbor recovery guest with synthetic projects."""
from pathlib import Path
import hashlib, json, os, pwd, secrets, subprocess, sys, tempfile

if os.uname().nodename!="lima-harbor-lab-recovery" or os.geteuid()!=0 or not __debug__:
    raise SystemExit("Use the disposable recovery VM")
owner=os.environ["SUDO_USER"]
assert pwd.getpwnam(owner).pw_uid>0
bundle=Path(__file__).resolve().parents[1]
runner="\n".join((bundle/path).read_text() for path in ["ops/database.py","ops/migrations.py","actions/remote/nginx.py","actions/remote/ownership.py","ops/retention.py","actions/remote/release.py"])
# Isolate the shared configuration binding from every real environment file.
runner=runner.replace('".env"','"fixture-config"')
def run(*cmd,cwd="/",user=False):
    if user:
        cmd=["runuser","-u",owner,"--",*cmd]
    return subprocess.check_output(cmd,cwd=cwd,text=True,timeout=140).strip()

def exercise(kind):
    alias=kind+secrets.token_hex(3)
    domain=alias+".test"
    root=Path("/srv",alias)
    run("install","-d","-o",owner,"-m","755",root)
    source=root/"source"
    run("mkdir","source","releases","storage",cwd=root,user=True)
    (root/"fixture-config").touch()
    def git(*args):
        return run("git","-c","user.name=Harbor","-c","user.email=fixture@example.test",*args,cwd=source,user=True)
    git("init","-q","-b","main")
    cfg=dict(health="/",scheme="http",instances="1",initiator="Harbor",build="")
    project=dict(owner=owner,domain=domain,kind={"php":"Laravel PHP","go":"Laravel Go","static":"Static site"}.get(kind,"Next.js"),
                 root=str(root),repo=str(source),branch="main",links={"nginx:"+domain:"exclusive"},settings=cfg)
    proxy=kind in ("go","next")
    if kind=="php":
        cfg.update(health="/up",php="8.5",build="cp -r /tmp/larafixture/vendor .; php artisan package:discover")
        run("cp","-r",*[Path("/tmp/larafixture",name) for name in ("app","artisan","bootstrap","config","routes","resources","public","composer.json","database")],".",user=True,cwd=source)
        run("cp","-r","/tmp/larafixture/storage/.",root/"storage",user=True)
        run("chmod","-R","a+rwX",root/"storage")
        body=f"root {root}/current/public; location / {{ include fastcgi_params; fastcgi_param SCRIPT_FILENAME $realpath_root/index.php; fastcgi_pass unix:/run/php/php8.5-fpm.sock; }}"
    elif proxy:
        if kind=="go":
            cfg.update(build="cp /tmp/go_fixture app",health="/up")
        else:
            cfg.update(build="ln -s /tmp/nextfixture/node_modules node_modules; cp -r /tmp/serverbuild .next; cp /tmp/nextfixture/package.json .")
        upstream=Path("/etc/nginx/harbor",hashlib.sha256(str(root).encode()).hexdigest()[:16]+".conf")
        upstream.parent.mkdir(exist_ok=True)
        upstream.write_text("server 127.0.0.1:19099;\n")
        body=f"location / {{proxy_pass http://{alias};}}"
    else:
        body=f"root {root}/current;"
        if kind=="export":
            cfg.update(static="yes",build="cp -r /tmp/nextfixture/out/. .")
    site=Path("/etc/nginx/sites-available",domain)
    site.write_text((f"upstream {alias} {{include {upstream};}}\n" if proxy else "")+f"server {{listen 80; server_name {domain}; {body}}}\n")
    Path("/etc/nginx/sites-enabled",domain).symlink_to(site)
    run("nginx","-t")
    run("systemctl","reload","nginx")
    def release(want="success",rollback="",fault="",**settings):
        token=secrets.token_hex(16)
        job=Path(tempfile.mkdtemp(dir=bundle))
        code=runner
        if fault=="space":
            code=runner.replace("shutil.disk_usage(root).free","0")
        if fault=="health":
            code=runner.replace('    verify()\n    step(stage, "HTTP 2xx")','    raise ValueError()')
        assert not fault or code!=runner
        (job/"runner.py").write_text(code)
        (job/"input.json").write_text(json.dumps(dict(token=token,project=project,settings={**cfg,**settings},rollback=rollback)))
        run("/usr/bin/python3","-IB","runner.py",cwd=job)
        result=json.loads((job/"result.json").read_text())
        assert result["status"]==want,(kind,root,result["summary"])
        if want=="success":
            cfg["current"]=result["candidate"]
        assert (root/"current").resolve()==Path(cfg["current"])
        return result
    def commit(n):
        run("bash","-c",f"echo {n} >index.html",cwd=source,user=True)
        git("add",".")
        git("commit","-qm","fixture"+str(n))
    commit(1)
    first=release()["candidate"]
    commit(2)
    release()
    release(rollback=first)
    assert cfg["current"]==first
    failure=release("failed",build="exit 9")
    assert failure["summary"].startswith("Build failed")
    failure=release("failed",post="exit 8")
    assert "restored and verified" in failure["summary"]
    release("failed",fault="space")
    assert "restored and verified" in release("failed",fault="health")["summary"]
    for i in range(3,6):
        commit(i)
        release()
    assert len(list((root/"releases").iterdir()))==3
    print("PASS",kind,"deploy, switch, rollback, build failure, low storage, post-activation failure, recovery, retention",root,flush=True)
for kind in sys.argv[1:]:
    exercise(kind)
