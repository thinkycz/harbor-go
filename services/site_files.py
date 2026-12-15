# Runs as the mapped site owner. The archive is streamed into local age encryption.
import io, json, os, re, sys, tarfile, hashlib
from pathlib import Path

def require(condition):
    if not condition:
        raise ValueError("Site mapping or archive changed")

def generation(current):
    version=[]
    for item in (current/".env",current/"storage"):
        if not item.exists():
            version.append(None)
        else:
            st=item.stat()
            version.append((st.st_dev,st.st_ino,st.st_mtime_ns if item.name==".env" else 0))
    return hashlib.sha256(str(version).encode()).hexdigest()

def php_jobs(root,owner,programs=Path("/etc/supervisor/conf.d"),crontab=Path("/etc/crontab")):
    import configparser
    workers={}
    for file in sorted(programs.glob("*.conf")):
        if file.is_symlink() or not file.is_file() or file.stat().st_size>131072:
            continue
        cfg=configparser.RawConfigParser()
        try:
            cfg.read(file)
        except (configparser.Error,UnicodeError):
            continue
        key="program:"+file.stem
        if key not in cfg or cfg[key].get("user")!=owner:
            continue
        section=cfg[key]
        if section.get("directory","").rstrip("/") not in (str(root),str(root/"current")):
            continue
        if re.search(r"artisan\s+(?:queue:work|horizon)\b",section.get("command","")):
            workers[key]=dict(section)
    schedules=[]
    if not crontab.is_symlink() and crontab.is_file() and os.access(crontab,os.R_OK):
        for line in crontab.read_text(errors="replace").splitlines():
            parts=line.split(None,6)
            if len(parts)!=7 or parts[5]!=owner or line.lstrip().startswith("#"):
                continue
            if re.search(r"(?:^|\s)"+re.escape(str(root))+r"(?:/current)?/?(?:\s|/artisan)",parts[6]) and "schedule:run" in parts[6]:
                schedules.append(line)
    return dict(workers=workers,schedules=schedules)

def capture(spec, output):
    root=Path(spec["root"])
    current=(root/"current").resolve(strict=True)
    require(str(current)==spec["current"] and root.resolve()==root and current.parent==root/"releases")
    require(current.owner()==spec["owner"] and current.stat().st_uid==os.getuid())
    require(generation(current)==spec["generation"])
    storage=(current/"storage").resolve(strict=True)
    require(str(storage)==spec["storage"] and storage.is_dir())
    if spec.get("isolatedStorage"):
        require(storage.parent==root and storage.name==spec["isolatedStorage"]
                and re.fullmatch("storage-hbnew[a-f0-9]{16}",storage.name))
    else:
        require(storage.name=="storage" and storage.parent in (root,root/"shared",root.parent/spec["domain"]))
    env=(current/".env").resolve()
    has_env=spec["environment"]!="Missing"
    if has_env:
        require(str(env)==spec["environment"] and env.name==".env" and env.parent in (root,root/"shared",root.parent/spec["domain"]))
    else:
        require(not env.exists())
    total=count=0
    with tarfile.open(fileobj=output,mode="w|") as archive:
        def add(src,name):
            nonlocal total,count
            require(src.is_file() and not src.is_symlink() and src.resolve()==src)
            with src.open("rb") as f:
                info=archive.gettarinfo(fileobj=f,arcname=name)
                require(info.isfile() and os.fstat(f.fileno()).st_nlink==1)
                total+=info.size
                count+=1
                require(total<=4*1024**3 and count<=150000)
                archive.addfile(info,f)
                require(os.fstat(f.fileno()).st_size==info.size and os.fstat(f.fileno()).st_mtime==info.mtime)
        def walk(base,prefix):
            require(base.is_dir() and base.resolve()==base)
            for folder,dirs,files in os.walk(base,onerror=lambda e: (_ for _ in ()).throw(e)):
                rel=Path(folder).relative_to(base)
                for d in list(dirs):
                    item=rel/d
                    if prefix=="release" and str(item) in (".git","storage","node_modules","public/storage","bootstrap/cache"):
                        dirs.remove(d)
                    else:
                        require(not (base/item).is_symlink())
                for file in files:
                    item=rel/file
                    if prefix=="release" and (file.startswith(".env") or str(item) in (".git","storage")):
                        continue
                    add(base/item,prefix+"/"+str(item))
        walk(current,"release")
        if has_env:
            add(env,"shared/.env")
        folder=storage/"app" if spec["kind"]=="Laravel PHP" else storage
        walk(folder,"shared/uploads")
        if spec["kind"]=="Laravel Go":
            for suffix in ("worker-0.service","schedule.service","schedule.timer"):
                unit=Path("/etc/systemd/system","harbor-"+spec["owner"]+"-"+suffix)
                if unit.is_file():
                    add(unit,"units/"+suffix)
        else:
            jobs=json.dumps(php_jobs(root,spec["owner"])).encode()
            info=tarfile.TarInfo("units/php.json")
            info.size=len(jobs)
            archive.addfile(info,io.BytesIO(jobs))
        require(generation(current)==spec["generation"] and current==(root/"current").resolve(strict=True) and storage==(current/"storage").resolve(strict=True))
        data=json.dumps(dict(binding=spec["binding"],kind=spec["kind"],environment=has_env,uploads=True)).encode()
        info=tarfile.TarInfo("harbor-site.json")
        info.size=len(data)
        archive.addfile(info,io.BytesIO(data))

if __name__=="__main__":
    capture(json.loads(sys.argv[1]),sys.stdout.buffer)
