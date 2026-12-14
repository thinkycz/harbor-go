import os, secrets, subprocess, sys, tempfile, time
from pathlib import Path

def restore_static(volume):
    import tarfile, shutil
    dest=Path(volume,"website")
    dest.mkdir()
    files=0
    with tarfile.open(fileobj=sys.stdin.buffer,mode="r|") as archive:
        for entry in archive:
            path=Path(entry.name)
            check_schema(not path.is_absolute() and ".." not in path.parts)
            target=dest/path
            if entry.isdir():
                target.mkdir(parents=True,exist_ok=True)
            else:
                check_schema(entry.isfile() and entry.size<=8*1024**3)
                target.parent.mkdir(parents=True,exist_ok=True)
                with target.open("xb") as out:
                    shutil.copyfileobj(archive.extractfile(entry),out)
                check_schema(target.stat().st_size==entry.size)
                target.chmod(0o700 if entry.mode&0o111 else 0o600)
                files+=1
    check_schema(files)
    # Inspect the entry point without executing any restored website code.
    index=dest/"index.html"
    if index.is_file() and index.stat().st_size:
        import hashlib
        digest=hashlib.sha256()
        for folder,dirs,names in os.walk(dest):
            dirs.sort()
            for name in sorted(names):
                f=Path(folder)/name
                content=hashlib.sha256()
                with f.open("rb") as stream:
                    for part in iter(lambda:stream.read(65536),b""):
                        content.update(part)
                digest.update(str(f.relative_to(dest)).encode()+bytes(1)+content.digest())
        print(digest.hexdigest(),flush=True)
    db=dest/"storage/database.sqlite"
    if db.exists():
        import sqlite3
        with sqlite3.connect(db.as_uri()+"?mode=ro&immutable=1",uri=True) as connection:
            connection.execute("PRAGMA trusted_schema=OFF")
            check_schema(connection.execute("PRAGMA integrity_check").fetchall()==[("ok",)])
    while sys.stdin.buffer.read(65536):
        pass

def restore_postgres(work,volume,dump):
    base="/opt/homebrew/opt/postgresql@18/bin/"
    data=volume+"/pg"
    subprocess.run([base+"initdb","-D",data,"-U","admin","-A","trust","--no-locale","-E","UTF8"],check=True,timeout=90)
    daemon=subprocess.Popen([base+"postgres","-D",data,"-h","","-k",work,"-c","unix_socket_permissions=0700"],cwd=volume,stdin=subprocess.DEVNULL)
    try:
        for _ in range(120):
            if daemon.poll()!=None:
                raise RuntimeError()
            if subprocess.run([base+"pg_isready","-h",work,"-U","admin","-d","postgres"]).returncode==0:
                break
            time.sleep(.25)
        client=[base+"psql","-X","-h",work,"-v","ON_ERROR_STOP=1"]
        subprocess.run(client+["-U","admin","-d","postgres","-c","CREATE ROLE restore LOGIN","-c","CREATE DATABASE rehearsal OWNER restore"],check=True)
        client+=["-U","restore","-d","rehearsal"]
        # Keep psql in restricted mode even for older dumps without a guard.
        with open(dump,"rb") as f, tempfile.TemporaryFile(dir=volume) as guarded:
            guarded.write(b"\\restrict "+secrets.token_hex(32).encode()+b"\n")
            copy=False
            for line in f:
                if not copy and re.fullmatch(rb"\\(?:un)?restrict [A-Za-z0-9]+\s*",line):
                    continue
                if copy and line.rstrip()==b"\\.":
                    copy=False
                elif not copy and line.startswith(b"COPY ") and line.rstrip().endswith(b" FROM stdin;"):
                    copy=True
                guarded.write(line)
            guarded.seek(0)
            subprocess.run(client,stdin=guarded,check=True,timeout=600)
        subprocess.run(client+["-c","SELECT 1 / CASE WHEN count(*)>0 THEN 1 ELSE 0 END FROM pg_tables WHERE schemaname='public'"],check=True)
    finally:
        subprocess.run([base+"pg_ctl","-D",data,"-m","fast","stop"],timeout=30)
        daemon.wait(30)

def rehearse(plan,engine,keep):
    import shutil
    os.umask(0o077)
    if plan: compile_schema(plan)
    with tempfile.TemporaryDirectory(dir="/tmp") as work:
        volume=work+"/vol"
        os.mkdir(volume,0o700)
        image=work+"/restore.sparseimage"
        secret=os.read(3,1024) if keep else secrets.token_hex(32).encode()
        check_schema(len(secret)>=12)
        disk=["/usr/bin/hdiutil"]
        subprocess.run(disk+["create","-quiet","-size","8g","-type","SPARSE","-volname","HarborRestore","-fs","APFS","-encryption","AES-256","-stdinpass",image],input=secret,check=True)
        subprocess.run(disk+["attach","-quiet","-nobrowse","-stdinpass","-mountpoint",volume,image],input=secret,check=True)
        try:
            os.chmod(volume,0o700)
            if engine=="static":
                restore_static(volume)
            else:
                dump=volume+"/restore.sql"
                with open(dump,"xb") as out:
                    shutil.copyfileobj(sys.stdin.buffer,out)
                if engine=="postgres":
                    restore_postgres(work,volume,dump)
                else:
                    restore_mysql(work,volume,dump,plan)
        finally:
            subprocess.run(disk+["detach","-quiet",volume],check=True)
        if keep:
            with open(image,"rb") as src, open(keep,"xb") as out:
                shutil.copyfileobj(src,out)
                out.flush()
                os.fsync(out.fileno())

def restore_mysql(work,volume,dump,plan):
    base="/opt/homebrew/opt/mysql@8.0"
    sock=work+"/mysql.sock"
    server=[base+"/bin/mysqld","--no-defaults","--basedir="+base,"--datadir="+volume+"/db","--tmpdir="+volume,"--log-error="+volume+"/server.log"]
    subprocess.run(server+["--initialize-insecure"],check=True,timeout=90,cwd=volume)
    client=[base+"/bin/mysql","--no-defaults","--protocol=socket","-uroot","--socket="+sock,"--batch","--skip-column-names","--local-infile=0","--binary-mode"]
    daemon=subprocess.Popen(server+["--socket="+sock,"--pid-file="+volume+"/pid","--skip-networking","--mysqlx=0","--secure-file-priv=NULL","--skip-log-bin","--event-scheduler=DISABLED"],cwd=volume,stdin=subprocess.DEVNULL)
    try:
        for _ in range(120):
            if daemon.poll()!=None:
                raise RuntimeError()
            if Path(sock).exists() and subprocess.run(client+["-e","SELECT 1"],stdout=subprocess.DEVNULL).returncode==0:
                break
            time.sleep(.25)
        else:
            raise RuntimeError()
        subprocess.run(client+["-e","CREATE DATABASE rehearsal; CREATE USER 'restore'@'localhost'; GRANT ALL ON rehearsal.* TO 'restore'@'localhost'"],check=True)
        client+=["-urestore","rehearsal"]
        with open(dump,"rb") as f:
            subprocess.run(client,stdin=f,check=True,timeout=600)
        check_schema(int(subprocess.check_output(client+["-e","SELECT COUNT(*) FROM information_schema.tables WHERE table_schema=DATABASE()"]))>0)
        if plan:
            try:
                apply_schema(plan,lambda stmt:subprocess.check_output(client+["-e",stmt],text=True,timeout=30).strip())
            except LedgerMismatch:
                sys.exit(43)
            except (SchemaDrift,subprocess.CalledProcessError):
                sys.exit(42)
    finally:
        daemon.terminate()
        try:
            daemon.wait(30)
        except subprocess.TimeoutExpired:
            daemon.kill()
            daemon.wait()
rehearse(json.loads(sys.argv[1]),sys.argv[2],sys.argv[3])
