"""Read one Harbor-isolated database. Only compressed frames go over the admin channel."""
import base64
import hashlib
import pathlib
import re
import subprocess
import zlib

def export(schema, account, root, token=None, current=None, domain=None, repo=None, branch=None, php=None):
    key = "hb_" + hashlib.sha256((root + "\n" + schema).encode()).hexdigest()[:16]
    if token is not None:
        if account != schema:
            raise ValueError()
        provision_database(dict(owner=account, root=root, provision=token, current=current,
                                domain=domain, repo=repo, branch=branch, php=php), lambda _: None)
        key = account
    else:
        if not re.fullmatch("[a-zA-Z][a-zA-Z0-9_]{0,63}", schema) or account != key:
            raise ValueError()
        receipt = pathlib.Path("/etc/harbor/database", key + ".json")
        if receipt.resolve() != receipt or receipt.stat().st_uid or receipt.stat().st_mode & 0o077:
            raise ValueError()
    query = f"""SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='{schema}'
        AND table_type='BASE TABLE' AND engine <> 'InnoDB';
        SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='{schema}' AND table_type='BASE TABLE';
        SELECT COUNT(*) FROM mysql.user WHERE user='{key}' AND host='localhost';"""
    counts = subprocess.check_output(['/usr/bin/mysql','--no-defaults','--protocol=socket','-NB','-e',query],
                                     timeout=15).split()
    if len(counts) != 3 or counts[0] != b'0' or int(counts[1]) < 1 or counts[2] != b'1':
        raise ValueError()
    command = ['/usr/bin/mysqldump','--no-defaults','--protocol=socket','--single-transaction',
               '--quick','--skip-lock-tables','--no-tablespaces','--set-gtid-purged=OFF',
               '--routines','--events','--triggers','--hex-blob',schema]
    stream(command)

def stream(command):
    compressor = zlib.compressobj(5, zlib.DEFLATED, 31)
    with subprocess.Popen(command, stdout=subprocess.PIPE) as dump:
        while chunk := dump.stdout.read(65536):
            if frame := compressor.compress(chunk):
                print(base64.b64encode(frame).decode())
        if dump.wait() != 0:
            raise RuntimeError()
        print(base64.b64encode(compressor.flush()).decode())

def postgres(user, domain):
    if not re.fullmatch('[a-z][a-z0-9_]{1,25}', user) or user in ('postgres','template0','template1'):
        raise ValueError()
    state = pathlib.Path('/var/lib/harbor-go',user,'domain')
    if state.resolve()!=state or state.stat().st_uid or state.read_text().strip()!=domain:
        raise ValueError()
    stream(['/usr/sbin/runuser','-u',user,'--','/usr/bin/pg_dump','--no-owner','--no-acl',user])

def static(owner, root, expected, kind, sqlite):
    if not re.fullmatch('[a-z_][a-z_0-9-]*',owner) or owner=='root':
        raise ValueError()
    current = (pathlib.Path(root)/'current').resolve(strict=True)
    if current.parent != pathlib.Path(root)/'releases' or current.owner()!=owner or str(current)!=expected:
        raise ValueError()
    # Read as the project owner. Never follow links out of the release.
    archive = r"""
import os, pathlib, sqlite3, sys, tarfile, tempfile
root=pathlib.Path(sys.argv[1])
with tarfile.open(fileobj=sys.stdout.buffer,mode='w|',dereference=True) as tar:
    def select(info):
        if not (info.isfile() or info.isdir()):
            raise ValueError()
        return info
    for folder,dirs,files in os.walk(root,followlinks=False,onerror=lambda e:sys.exit(1)):
        dirs[:]=[d for d in dirs if d not in ('node_modules','.git','storage') and not (pathlib.Path(folder)/d).is_symlink()]
        for file in files:
            src=pathlib.Path(folder)/file
            if file.startswith('.env') or src.is_symlink():
                continue
            if not src.is_file():
                raise ValueError()
            tar.add(src,arcname=str(src.relative_to(root)),recursive=False,filter=select)
    database=root/'storage/database.sqlite'
    if sys.argv[2]=='Laravel Go' and (database.exists() or sys.argv[3]=='yes'):
        if database.resolve(strict=True)!=root.parent.parent/'shared/storage/database.sqlite':
            raise ValueError()
        db=sqlite3.connect(database.as_uri()+'?mode=ro',uri=True)
        copy=sqlite3.connect(':memory:')
        db.backup(copy)
        import io
        content=copy.serialize()
        info=tarfile.TarInfo('storage/database.sqlite')
        info.size=len(content)
        tar.addfile(info,io.BytesIO(content))
"""
    stream(['/usr/sbin/runuser','-u',owner,'--','/usr/bin/python3','-IB','-c',archive,str(current),kind,sqlite])

def stop_timer(user, domain):
    state = pathlib.Path('/var/lib/harbor-go',user,'domain')
    if state.resolve()!=state or state.stat().st_uid or state.read_text().strip()!=domain:
        raise ValueError()
    timer = 'harbor-' + user + '-backup.timer'
    unit = pathlib.Path('/etc/systemd/system',timer)
    if unit.resolve()!=unit or unit.stat().st_uid or 'OnCalendar=*-*-* 02:35:00' not in unit.read_text():
        raise ValueError()
    subprocess.run(['/usr/bin/systemctl','disable','--now',timer],check=True,timeout=40)
    for prop, expected in [('UnitFileState','disabled'),('ActiveState','inactive')]:
        if subprocess.check_output(['/usr/bin/systemctl','show',timer,'-p',prop,'--value'],text=True).strip()!=expected:
            raise RuntimeError()
