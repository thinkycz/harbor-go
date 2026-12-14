"""Integration fixture for an empty, disposable Ubuntu recovery machine only."""
import hashlib
import json
from pathlib import Path
import sqlite3
import subprocess
import sys
import time

if Path('/etc/hostname').read_text().strip() != 'lima-harbor-lab-recovery' or not __debug__:
    raise SystemExit('Requires an empty disposable recovery VM with Python assertions enabled')
tool = Path(sys.argv[1]).resolve()
sys.path.insert(0,str(tool))
import continuity
state=Path('/var/lib/harbor-continuity')
status=Path('/var/lib/harbor-status')
etc=Path('/etc/harbor')
if any(item.exists() or item.is_symlink() for item in (etc,state,status)):
    raise SystemExit('Expected an empty VM')
for path in (etc,state,status):
    path.mkdir()
lineages = {f'app{i}.test':[f'app{i}.test'] for i in range(10)}
for key in list(lineages)[:2]:
    lineages[key].append('www.'+key)
hosts=sorted(name for names in lineages.values() for name in names)
config=dict(mode='local',observationEnabled=True,workers=['worker-a','worker-b','worker-c'],
            schedulers={'one':'/test','two':'/test'},services=['certbot.timer'],renewals=hosts,
            routes={'https://'+name:200 for name in hosts})
(etc/'continuity.json').write_text(json.dumps(config))
(etc/'renewals.json').write_text(json.dumps(lineages))
scope=continuity.configuration_digest(config)
(state/'monitor-scope').write_text(scope)
now=int(time.time())
start=now-168*3600
summary=dict(history=[[now,30,40,0,10,1]],since=start,failures=[],mode='local',observing=True,timerCovered=True,
             serviceNames=config['services'],workerNames=config['workers'],schedulerNames=['one','two'],renewalHosts=hosts)
(status/'monitor.json').write_text(json.dumps(summary))
for name in hosts:
    (status/('tls-'+name+'.json')).write_text('{}')
db=sqlite3.connect(state/'monitor.sqlite')
db.executescript('CREATE TABLE samples(at INTEGER PRIMARY KEY,metrics TEXT,routes TEXT); CREATE TABLE incidents(at,failures);')
routes=json.dumps({url:[1,15] for url in config['routes']})
db.executemany('INSERT INTO samples VALUES(?,?,?)',((t,json.dumps([t,30,40,0,10,1]),routes) for t in range(start,now+1,300)))
db.commit()
def collect():
    return subprocess.run(['python3','-IB',str(tool),scope],capture_output=True,text=True)
def digest():
    return hashlib.sha256((state/'monitor.sqlite').read_bytes()).digest()
before=digest()
result=collect()
assert result.returncode==0,result.stderr
report=json.loads(result.stdout)
assert report['decision']=='NO-GO' and len(report['pending'])==10 and report['observation']['complete']
assert digest()==before
print('PASS: 2017 healthy samples, 12 routes, 10 pending rotations, unchanged SQLite file')
db.execute('DELETE FROM samples WHERE at BETWEEN ? AND ?',(now-1200,now-600))
db.commit()
result=collect()
assert result.returncode!=0 and 'Gap or inconsistent' in result.stderr,result.stderr
print('PASS: missing interval rejected')
