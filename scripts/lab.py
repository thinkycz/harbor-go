"""Register three isolated Lima machines. Run again after restarting any machine."""
import json, os, re, subprocess, tempfile
from pathlib import Path

home = Path(os.environ["LIMA_HOME"]).resolve()
profile = Path(os.environ["HARBOR_DATA_DIR"]).resolve()
if (home.name != 'vms' or profile != home.parent / 'profile'
        or home.parent.stat().st_mode & 0o077 or os.environ.get("HARBOR_MODE") != "lab"):
    raise SystemExit("Use a private dedicated lab directory with vms and profile siblings")
profile.mkdir(mode=0o700, exist_ok=True)
if profile.stat().st_mode & 0o077 or (profile / "harbor.sqlite").exists() and not (profile / ".harbor-lab").exists():
    raise SystemExit("Expected a private lab profile")
targets, known = {}, []
for role in ('primary','secondary','recovery'):
    alias = 'harbor-lab-' + role
    instance = home / alias
    if not instance.exists():
        subprocess.run(['limactl','start','-y','--name',alias,'--mount-none','--containerd=none',
                        '--cpus=2','--memory=2','--disk=14','--set=.ssh.overVsock = false | .portForwards = [{"guestPortRange":[1,65535],"ignore":true}]',
                        'template:ubuntu'],check=True)
    config = (instance/'ssh.config').read_text()
    def field(name):
        return re.search(r'(?m)^\s*'+name+r' (\S+)',config)[1]
    if field('Hostname') != '127.0.0.1' or field('HostKeyAlias') != 'lima-'+alias:
        raise SystemExit('Unexpected SSH configuration')
    targets[alias] = dict(port=int(field('Port')),user=field('User'),http={'app.test:80':18081} if role=='primary' else {})
    for line in (instance/'ssh.known_hosts').read_text().splitlines():
        if line.startswith('lima-'+alias+','):
            known.append(alias+' '+line.split(' ',1)[1]+'\n')
    if not any(k.startswith(alias+' ') for k in known):
        raise SystemExit('Missing pinned host key')
for name,data in [('known_hosts',''.join(known)), ('identity',(home/'_config/user').read_text()), ('lab.json',json.dumps(targets))]:
    with tempfile.NamedTemporaryFile(mode='w',dir=profile,delete=False) as f:
        f.write(data)
    os.replace(f.name, profile/name)
