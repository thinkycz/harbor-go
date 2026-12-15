"""Runs without sudo privileges. Never return credentials to the local application."""
from contextlib import contextmanager
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile


def check(ok):
    if not ok:
        raise ValueError("Database transition precondition failed")


def run(*cmd, cwd=None, env=None):
    return subprocess.run(cmd, check=True, capture_output=True, timeout=180, cwd=cwd,
                          env=env, text=True).stdout.strip()


def rewrite(data, previous, replacement):
    check(len(previous)==len(replacement)==2)
    for name, old, new in zip(("DB_USERNAME", "DB_PASSWORD"), previous, replacement):
        check(re.fullmatch(r"[a-zA-Z0-9_!./@+%=:,-]+", new))
        key = name.encode()
        pattern = rb"(?m)^[ \t]*(?:export[ \t]+)?" + key + rb"[ \t]*=[^\r\n]*"
        matches = list(re.finditer(pattern, data))
        check(len(matches) == 1)
        match = matches[0]
        value = match.group().split(b"=", 1)[1].strip()
        check(value in (old.encode(), b'"'+old.encode()+b'"', b"'"+old.encode()+b"'"))
        data = data[:match.start()] + key + b'="' + new.encode() + b'"' + data[match.end():]
    return data


def swap(path, before, after):
    check(path.resolve() == path and path.is_file() and path.stat().st_nlink == 1 and
          path.stat().st_uid == os.getuid() and path.stat().st_gid == os.getgid())
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as handle:
        handle.write(after)
        handle.flush()
        os.fsync(handle.fileno())
    tmp = Path(handle.name)
    try:
        tmp.chmod(stat.S_IMODE(path.stat().st_mode))
        check(path.read_bytes() == before)
        tmp.replace(path)
    finally:
        tmp.unlink(missing_ok=True)


INSPECT = r"""
$c=require $argv[1];
$d=$c['database']['connections'][$c['database']['default']];
if ($d['driver']!=='mysql'||!in_array($d['host'],['localhost','127.0.0.1'],true)
    ||!empty($d['url'])||!empty($d['unix_socket'])
    ||(int)$d['port']!==3306||$d['database']!==$argv[2])exit(2);
foreach(['read','write'] as $side)if(!empty($d[$side])&&$d[$side]!==['host'=>$d['host']])exit(2);
if(getenv("HARBOR_READ_CONFIG_ONLY")!=="yes"){
$db=new PDO("mysql:host=".$d['host'].";port=3306;dbname=".$d['database'],$d['username'],$d['password']);
$r=$db->query('SELECT DATABASE(),CURRENT_USER()')->fetch(PDO::FETCH_NUM);
if($r[0]!==$d['database']||explode('@',$r[1])[0]!==$d['username'])exit(3);
}
if(getenv("HARBOR_EXPECT_RUNTIME")!==false){
 if(!isset($r)||$r[1]!==getenv("HARBOR_EXPECT_RUNTIME")."@localhost")exit(5);
 echo "verified";exit(0);
}
if(isset($argv[3])){
 $a=require $argv[3];$key=$a['database']['default'];
 foreach($a['database']['connections'] as $name=>$conn){
   foreach(['username','password'] as $k){
    if(isset($conn[$k]) && $conn[$k]===$a['database']['connections'][$key][$k] && ($c['database']['connections'][$name][$k]??null)===$d[$k])
      $copy[$name][$k]=$d[$k];
   }
 }
 foreach($copy??[] as $name=>$pair)foreach($pair as $k=>$v)$a['database']['connections'][$name][$k]=$v;
 if($a!=$c)exit(4);
}
echo json_encode([$d['username'],$d['password']]);
"""


def health(project):
    host = project["domain"]
    check(re.fullmatch("[a-zA-Z0-9.-]+", host) and re.fullmatch("/[a-zA-Z0-9._/-]*",project["health"]))
    for path in (project["health"],):
        code=run("curl","-q","--noproxy","*","--max-time","10","-sS","--resolve",host+":443:127.0.0.1",
                 "-o","/dev/null","-w","%{http_code}","https://"+host+path)
        check(code=="200")


def rollback_url(php, cache):
    value = run(php, "-r", '$c=require $argv[1];echo $c["app"]["url"];', str(cache))
    check(re.fullmatch(r"https?://[A-Za-z0-9.-]+(?::[0-9]+)?/?", value))
    return value


def retained_checkout(p, root, env):
    legacy = Path(p["legacyRoot"])
    check(legacy.is_absolute() and legacy != root and legacy.parent == root.parent
          and legacy.resolve(strict=True) == legacy and legacy.owner() == p["owner"]
          and env == legacy/".env" and (root/"shared/.env").resolve(strict=True) == env
          and (root/"shared/storage").resolve(strict=True) == legacy/"storage"
          and run("git","rev-parse","HEAD",cwd=legacy) == p["legacyRevision"])
    return legacy


@contextmanager
def verification_step(stage):
    try:
        yield
    except Exception:
        print(stage, flush=True)
        raise SystemExit(43) from None


def verify_pair(data, root, current, previous):
    project, schema = data["project"], data["schema"]
    check((root/"current").resolve(strict=True)==current and current!=previous)
    check(data["storage"][0]==str(root/("storage-"+schema)))
    for release, database, account, expected in (
            (current, schema, data["currentUser"], data["storage"]),
            (previous, project["previousSchema"], data["previousUser"], data["previousStorage"])):
        side = "current" if release == current else "previous"
        with verification_step(side + "_revision"):
            check(release.parent==root/"releases" and release.resolve(strict=True)==release
                  and release.owner()==project["owner"])
            revision = project["revision"] if release==current else project.get("previousRevision")
            if revision or database!=schema:
                check(run("git","rev-parse","HEAD",cwd=release)==revision)
        with verification_step(side + "_storage"):
            directory = (release/"storage").resolve(strict=True)
            st = directory.stat()
            check(directory.is_relative_to(root) and directory.is_dir()
                  and [str(directory),st.st_dev,st.st_ino]==expected)
        with verification_step(side + "_cache"):
            cache = release/"bootstrap/cache/config.php"
            check(cache.resolve(strict=True)==cache and cache.is_file())
        with verification_step(side + "_connection"):
            check(run("php"+project["php"],"-r",INSPECT,str(cache),database,cwd=release,
                      env=dict(os.environ,HARBOR_EXPECT_RUNTIME=account))=="verified")
    with verification_step("health"):
        health(project)
    with verification_step("generation"):
        check((root/"current").resolve(strict=True)==current)
        cache = (current/"bootstrap/cache/config.php").stat()
    return hashlib.sha256(str((data["storage"],cache.st_ino,cache.st_mtime_ns)).encode()).hexdigest()


def verify_provision(p, root, current, previous):
    env = root/"shared/.env"
    def generation():
        check((root/"current").resolve(strict=True) == current)
        stats = [path.stat() for path in (env, current/"bootstrap/cache/config.php")]
        return hashlib.sha256(str([(s.st_ino,s.st_mtime_ns) for s in stats]).encode()).hexdigest()
    before = generation()
    for release in ([current, previous] if p["previous"] else [current]):
        side = "current" if release == current else "previous"
        with verification_step(side+"_revision"):
            check(release.parent == root/"releases" and release.resolve(strict=True) == release
                  and release.owner() == p["owner"] and (release/".env").resolve(strict=True) == env)
            if release == current:
                check(run("git","rev-parse","HEAD",cwd=release) == p["revision"])
        with verification_step(side+"_cache"):
            cache = release/"bootstrap/cache/config.php"
            check(cache.resolve(strict=True) == cache and cache.is_file())
        with verification_step(side+"_connection"):
            check(run("php"+p["php"],"-r",INSPECT,str(cache),p["owner"],cwd=release,
                      env=dict(os.environ,HARBOR_EXPECT_RUNTIME=p["owner"])) == "verified")
    with verification_step("generation"):
        check(generation() == before)
    return before


def operate(data):
    p, mode, schema = data["project"], data["mode"], data["schema"]
    root=Path(p["root"])
    current, previous=Path(p["current"]),Path(p["previous"])
    check(os.getuid()!=0 and root.resolve()==root and root.owner()==p["owner"])
    if mode == "verify_provision":
        return verify_provision(p,root,current,previous)
    if mode == "verify_pair":
        return verify_pair(data,root,current,previous)
    lockdir=Path.home()/".local/state/harbor/jobs"
    check(lockdir.resolve()==lockdir)
    lock=open(lockdir/(hashlib.sha256(str(root).encode()).hexdigest()[:16]+".lock"),"a")
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    if mode == "verify":
        first, second = current/".env", previous/".env"
        if not first.is_file() or not second.is_file() or first.resolve() != second.resolve():
            raise SystemExit(42)
    env=(current/".env").resolve(strict=True)
    check(env.is_file() and current!=previous)
    legacy=None
    if p.get("legacyRoot"):
        legacy=retained_checkout(p,root,env)
    else:
        check(env in (root/".env",root/"shared/.env"))
    def pinned():
        if legacy:
            check(retained_checkout(p,root,env)==legacy)
            for path in (current,previous):
                check((path/".env").resolve(strict=True)==env and
                      (path/"storage").resolve(strict=True)==legacy/"storage")
        check((root/"current").resolve()==current and run("git","rev-parse","HEAD",cwd=current)==p["revision"])
    pinned()
    caches=[]
    for release in ([current,previous,legacy] if legacy else [current,previous]):
        check((release.parent==root/"releases" or release==legacy) and release.resolve()==release and release.owner()==p["owner"]
              and (release/".env").resolve()==env)
        cache=release/"bootstrap/cache/config.php"
        check(cache.resolve()==cache and cache.is_file())
        caches.append(cache)
    php="php"+p["php"]
    if mode=="generation":
        stats=[path.stat() for path in (env,caches[0])]
        return hashlib.sha256(str([(s.st_ino,s.st_mtime_ns) for s in stats]).encode()).hexdigest()
    def login(cache, *prior, inspect_only=False):
        return json.loads(run(php,"-r",INSPECT,str(cache),schema,*map(str,prior),cwd=current,env=dict(os.environ,HARBOR_READ_CONFIG_ONLY="yes" if inspect_only else "no")))
    original=env.read_bytes()
    existing=login(caches[0],inspect_only=mode=="recover")
    check(all(login(cache,inspect_only=mode=="recover")==existing for cache in caches[1:]))
    if mode!="recover":
        health(p)
    if mode=="preflight":
        rewrite(original,existing,existing)
        return existing
    credentials=data["credentials"]
    if mode in ("verify","migrate"):
        check(existing==credentials)
        rewrite(original,existing,existing)
        if mode=="migrate":
            user,password=data["migration"]
            with tempfile.TemporaryDirectory() as tmp:
                params=dict(os.environ, DB_USERNAME=user, DB_PASSWORD=password, APP_CONFIG_CACHE=tmp+"/config.php")
                run(php,"artisan","config:cache",cwd=current,env=params)
                check(login(Path(tmp)/"config.php",caches[0])==data["migration"])
                pinned()
                run(php,"artisan","migrate","--force","--no-interaction",cwd=current,env=params)
            health(p)
        return True
    check(mode in ("activate","recover") and existing==data["expected"])
    updated=rewrite(original,existing,credentials)
    changes=[]
    for cache in caches:
        before=cache.read_bytes()
        with tempfile.TemporaryDirectory(dir=cache.parent) as tmp:
            draft=Path(tmp)/"config.php"
            params=dict(os.environ,DB_USERNAME=credentials[0],DB_PASSWORD=credentials[1],APP_CONFIG_CACHE=str(draft))
            # A fallback release can predate a hostname migration. Preserve its cached URL.
            if cache.parents[2] != current:
                params["APP_URL"] = rollback_url(php, cache)
            run(php,"artisan","config:cache",cwd=cache.parents[2],env=params)
            check(login(draft,cache)==credentials)
            changes.append((cache,before,draft.read_bytes()))
    pinned()
    done=[]
    try:
        for path,before,after in [(env,original,updated),*changes]:
            swap(path,before,after)
            done.append((path,after,before))
        pinned()
        check(env.read_bytes()==updated and all(login(c)==credentials for c in caches))
        health(p)
    except BaseException:
        for change in reversed(done):
            swap(*change)
        raise
    return True


if __name__=="__main__":
    print(json.dumps(operate(json.load(sys.stdin))))
