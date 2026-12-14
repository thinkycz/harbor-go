"""Packaged desktop service and real Terminal client, disposable Ubuntu only."""
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import pty
import secrets
import socket
import sqlite3
import struct
import subprocess
import time
import urllib.parse
import urllib.request

if os.environ.get('HARBOR_MODE') != 'lab' or not __debug__:
    raise SystemExit('Use the isolated lab harness')
base=Path(os.environ['HARBOR_DATA_DIR'])
if base.name!='profile' or not (base/'lab.json').exists():
    raise SystemExit('Expected registered lab profile')
binary='dist/Harbor Dev.app/Contents/Resources/harbor-dev'
with socket.socket() as sock:
    sock.bind(('127.0.0.1',0))
    port=sock.getsockname()[1]
url='http://127.0.0.1:'+str(port)
token=secrets.token_bytes(32)
secret=Path(os.environ['HARBOR_SESSION_TEST']).read_bytes().strip()
env=dict(os.environ,HARBOR_DESKTOP='1',HARBOR_PORT=str(port))
env['HOME']=str(base)
proc=subprocess.Popen([binary],bufsize=0,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,env=env)
jar=http.cookiejar.CookieJar()
client=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
client.addheaders=[('Cookie','harbor_desktop='+token.hex())]

def send(path,body=None,background=False):
    req=urllib.request.Request(url+path)
    if background:req.add_header("X-Harbor-Background","1")
    cookies=['harbor_desktop='+token.hex()]+[c.name+'='+c.value for c in jar]
    req.add_header('Cookie','; '.join(cookies))
    if body is not None:
        csrf=next(urllib.parse.unquote(c.value) for c in jar if c.name=='XSRF-TOKEN')
        req.add_header('X-XSRF-TOKEN',csrf)
        req.add_header('Content-Type','application/json')
        req.add_header('Accept','application/json')
        req.data=json.dumps(body).encode()
    with client.open(req,timeout=20) as res:
        data=res.read()
        assert secret not in data
        return data

def state(expected):
    for _ in range(80):
        info=json.loads(send(target+'/sudo-session'))
        if info['state']==expected:
            return info
        time.sleep(.15)
    raise RuntimeError('Expected '+expected+', received '+info['state'])

def check_catalogs(expected):
    if os.environ.get('HARBOR_CATALOG_TEST')!='1':
        return
    operation=json.loads(send(target+'/scans',{}))
    with sqlite3.connect((base/'harbor.sqlite').as_uri()+'?mode=ro',uri=True) as db:
        for _ in range(150):
            row=db.execute('SELECT status,steps FROM operations WHERE id=?',(operation['id'],)).fetchone()
            if row and row[0] not in ('running','queued'):
                steps={x['name']:x['status'] for x in json.loads(row[1])}
                for name in ('mysql','postgresql','rootCron'):
                    assert steps[name]==expected,(name,steps[name],expected)
                print('PASS: packaged inventory checks',expected)
                return
            time.sleep(.2)
    raise RuntimeError('No completed scan')

def terminal(ticket,want,answers=b""):
    master,slave=pty.openpty()
    try:
        if answers:
            os.write(master,answers)
        job=subprocess.run([binary,'desktop:review',info['socket'],ticket],stdin=slave,capture_output=True,timeout=40)
        assert secret not in job.stdout+job.stderr
        assert (job.returncode==0)==want,(job.returncode,job.stdout[:100],job.stderr[:100])
    finally:
        os.close(master)
        os.close(slave)

try:
    proc.stdin.write(token)
    proc.stdin.flush()
    for _ in range(100):
        try:
            with urllib.request.urlopen(url+'/desktop-ready',timeout=1) as r:
                assert r.read().decode()==hashlib.sha256(token.hex().encode()).hexdigest()
                break
        except OSError:
            time.sleep(.1)
    else:
        raise RuntimeError('Desktop process did not start')
    try:
        urllib.request.urlopen(url+'/servers')
        raise AssertionError('Unauthenticated request accepted')
    except urllib.error.HTTPError as err:
        assert err.code==403
    send('/servers')
    name='Server · Password fixture'
    def find():
        return next((x['path'].split('/projects')[0] for x in json.loads(send('/navigation')) if x['label']==name),None)
    if not find():
        send('/servers',dict(name='Password fixture',host='harbor-lab-password',username='harborprompt',environment='development',port=22))
    target=find()
    info=state('locked')
    check_catalogs('requires sudo')
    def unlock(scope, expected):
        attempt=secrets.token_bytes(16)
        proc.stdin.write(struct.pack('>QI',int(target.split('/')[-1]),len(secret))+scope+attempt+secret)
        proc.stdin.flush()
        import select
        deadline=time.monotonic()+15
        while time.monotonic()<deadline and select.select([proc.stdout],[],[],15)[0]:
            line=proc.stdout.readline()
            assert line and secret not in line
            if line.startswith((b'HARBOR_LOCKED ',b'HARBOR_UNLOCKED ')):
                assert line.strip()==expected+b' '+attempt.hex().encode()
                return
        raise RuntimeError('No native acknowledgement')
    unlock(b'0'*64,b'HARBOR_LOCKED')
    state('locked')
    unlock(info['scope'].encode(),b'HARBOR_UNLOCKED')
    info=state('unlocked')
    check_catalogs('success')
    for _ in range(2):
        ticket=json.loads(send(target+'/admin-plans',{'task':'audit'}))['ticket']
        terminal(ticket,True)
        terminal(ticket,False)
        state('unlocked')
    ticket=json.loads(send(target+'/admin-plans',{'task':'restart'}))['ticket']
    import concurrent.futures,select
    task=json.loads(send(target+'/backup-checks',dict(all=True,file='')))['task']
    while True:
        assert select.select([proc.stdout],[],[],10)[0]
        line=proc.stdout.readline()
        assert line and secret not in line
        if line.startswith(b'HARBOR_DIALOG '):break
    dialog=json.loads(line[14:])
    assert dialog['kind']=='approve' and 'Check recovery' in dialog['title']
    def recovery():
        return next(t for t in json.loads(send('/activity/live')) if t['id']==task)
    assert recovery()['events'][-1]['status']=='waiting'
    try:
        send(target+'/backup-checks',dict(all=True,file=''))
        raise AssertionError("duplicate recovery accepted")
    except urllib.error.HTTPError as error:
        assert error.code==409
    data=dialog['key'].encode()+b'\0'
    proc.stdin.write(struct.pack('>QI',0,len(data))+data)
    proc.stdin.flush()
    for _ in range(50):
        if recovery().get('finished'):break
        time.sleep(.1)
    assert recovery()['events'][-1]['status']=='cancelled'
    print('PASS: independent recovery task, duplicate rejection and cancellation')
    with concurrent.futures.ThreadPoolExecutor() as pool:
        future=pool.submit(send,target+'/admin-executions',dict(ticket=ticket),True)
        background=json.loads(future.result(timeout=2))['backgroundTicket']
        send('/operations')
        for kind,answer in [('input',b'nginx'),('approve',b'APPLY')]:
            while True:
                if not select.select([proc.stdout],[],[],15)[0]:
                    tasks = json.loads(send('/activity/live'))
                    states = [(x["events"][-1]["status"], x["events"][-1]["stage"]) for x in tasks[:5]]
                    raise AssertionError(("no native request", kind, states))
                line=proc.stdout.readline()
                assert line and secret not in line
                if line.startswith(b'HARBOR_DIALOG '):
                    question=json.loads(line[14:])
                    assert question['kind']==kind
                    live=json.loads(send('/activity/live'))
                    assert any(any(e['stage'].startswith('restart') for e in t['events']) and t['events'][-1]['status']=='waiting' for t in live)
                    assert question['key'] not in json.dumps(live)
                    if kind=='approve':assert 'Restart nginx' in question['body']
                    data=question['key'].encode()+b'\0'+answer
                    proc.stdin.write(struct.pack('>QI',0,len(data))+data)
                    proc.stdin.flush()
                    break
        for _ in range(120):
            result=json.loads(send('/activity/results',dict(ticket=background)))
            if not result['pending']:break
            time.sleep(.2)
        assert result['value']['ok']
        print('PASS: navigation during background administration and verified completion')
    assert not json.loads(send(target+'/admin-executions',dict(ticket=ticket)))['ok']
    queued=json.loads(send(target+'/admin-executions',dict(ticket=ticket),True))['backgroundTicket']
    send('/operations')
    for _ in range(20):
        active=next((x for x in json.loads(send('/activity/live')) if x.get('cancellable')),None)
        if active:break
        time.sleep(.05)
    assert active
    assert json.loads(send('/activity/cancel',dict(task=active['id'])))['cancelled']
    for _ in range(40):
        result=json.loads(send('/activity/results',dict(ticket=queued)))
        if not result['pending']:break
        time.sleep(.05)
    assert result['failed']
    requests=[dict(id=1,method='initialize'),dict(id=2,method='tools/list'),dict(id=3,method='tools/call',params=dict(name='list_servers')),dict(id=4,method='tools/call',params=dict(name='execute_approved_operation',arguments=dict(ticket='invented')))]
    requests.append(dict(id=5,method='tools/call',params=dict(name='get_operation_events',arguments=dict(task=active['id']))))
    wire=b''.join(json.dumps(dict(q,jsonrpc='2.0')).encode()+b'\n' for q in requests)
    raw=subprocess.check_output([binary,'mcp'],input=wire,timeout=10)
    responses=[json.loads(line)['result'] for line in raw.splitlines()]
    assert {'list_active_operations','get_operation_events','match_project','list_backups','plan_verify_backup','get_recovery_status','plan_backup','plan_deployment','plan_rollback','verify_project','execute_approved_operation'} <= {tool['name'] for tool in responses[1]['tools']} and responses[2]['structuredContent']['servers']
    assert responses[4]['structuredContent']['tasks'][0]['events'][-1]['status']=='cancelled'
    assert responses[3]['isError'] and secret not in raw
    print('PASS: native administrator prompts, MCP initialization, discovery, denied fake approval')
    state('unlocked')
    def mcp(tool,blocked=False,**args):
        req=dict(id=1,jsonrpc='2.0',method='tools/call',params=dict(name=tool,arguments=args))
        raw=subprocess.check_output([binary,'mcp'],input=json.dumps(req).encode()+b'\n',timeout=50)
        assert secret not in raw
        result=json.loads(raw)['result']
        assert result['isError']==blocked,(tool,result['structuredContent'].get('nextAction'))
        return result['structuredContent']
    sid=int(target.split('/')[-1])
    account='https://localhost/account'
    def execute_monitor(plan,config,reject=False,stale=False):
        with concurrent.futures.ThreadPoolExecutor() as pool:
            future=pool.submit(mcp,'execute_approved_operation',ticket=plan['ticket'],blocked=reject or stale)
            for stage in range(1 if stale else 2):
                while True:
                    if not select.select([proc.stdout],[],[],12)[0]:
                        proc.stdin.write(bytes(12))
                        proc.stdin.flush()
                        raise AssertionError(('missing monitoring dialog',stage,future.exception() if future.done() else None))
                    line=proc.stdout.readline()
                    assert line and secret not in line
                    if line.startswith(b'HARBOR_DIALOG '):break
                request=json.loads(line[14:])
                assert request['kind']=='approve'
                if stage==0:assert request['body']==plan['summary']
                elif reject:assert 'Remove monitoring checks' in request['title'] and account in request['body']
                else:assert request['title']=='Apply monitoring to Password fixture' and request['body'].endswith(config)
                data=request['key'].encode()+(b'\0' if reject and stage==1 else b'\0APPLY')
                proc.stdin.write(struct.pack('>QI',0,len(data))+data)
                proc.stdin.flush()
            result=future.result()
        return result
    for expected in [200,302]:
        config=json.dumps(dict(mode='local',routes={'https://localhost/':200,account:expected},workers=[],services=[],
            renewals=[],schedulers={},diskWarning=95,diskCritical=99,memoryWarning=99,observationEnabled=False))
        plan=mcp('plan_monitoring_update',serverId=sid,configuration=config)
        assert plan['status']=='requires_approval' and plan['summary'].endswith(config)
        result=execute_monitor(plan,config)
        assert result['status']=='success'
        for _ in range(90):
            status=mcp('get_operation',operationId=result['refreshOperationId'])['status']
            if status not in ('running','queued'):break
            time.sleep(.2)
        assert status in ('success','warning'),status
        report=mcp('get_monitoring_config',serverId=sid)
        rows=json.loads(send(target+'/monitoring'))['history'][0]['items']
        route=next(i for i in rows if i.get('url')==account)
        assert route['observedStatus']=='302' and route['expectedStatus']==str(expected)
        if expected==200:
            assert report['confirmations'][0]['resource']==account and route['review']=='redirect'
        else:
            assert report['confirmations']==[] and rows[0]['state']=='Healthy'
        live=mcp('get_live_monitoring_config',serverId=sid)['live']
        assert live['configuration']==json.loads(config)
        if expected==200:
            pending=mcp('plan_monitoring_patch',serverId=sid,configuration=json.dumps({'services':['cron.service']}))
            assert '2 routes preserved' in pending['summary']
    drafts=json.loads(send(target+'/monitoring'))['drafts']
    assert execute_monitor(pending,'',stale=True)['status']=='blocked'
    reduced=json.loads(config)
    del reduced['routes'][account]
    proposed=json.dumps(reduced)
    diff=mcp('compare_monitoring_config',serverId=sid,configuration=proposed)['comparison']
    assert len(diff['removed'])==1 and account in diff['removed'][0]
    removal=mcp('plan_monitoring_update',serverId=sid,configuration=proposed)
    assert execute_monitor(removal,proposed,reject=True)['status']=='blocked'
    assert mcp('get_live_monitoring_config',serverId=sid)['live']==live
    assert json.loads(send(target+'/monitoring'))['drafts']==drafts
    patch=mcp('plan_monitoring_patch',serverId=sid,configuration=json.dumps({'services':['cron.service']}))
    applied=execute_monitor(patch,patch['summary'].splitlines()[-1])
    assert applied['status']=='success'
    for _ in range(90):
        status=mcp('get_operation',operationId=applied['refreshOperationId'])['status']
        if status not in ('running','queued'):break
        time.sleep(.2)
    assert status in ('success','warning'),status
    updated=mcp('get_live_monitoring_config',serverId=sid)['live']
    assert updated['revision']!=live['revision']
    assert updated['configuration']==dict(live['configuration'],services=['cron.service'])
    print('PASS: rejected removal, stale patch, live comparison and additive service installation')
    print('PASS: reviewed MCP monitor install, desktop 302 confirmation and fresh verification')
    state('unlocked')
    proc.stdin.write(bytes(12))
    proc.stdin.flush()
    state('locked')
    check_catalogs('requires sudo')
    subprocess.run(["python3","-B","scripts/check-mcp.py",binary,target.split("/")[-1]],check=True)
    print('PASS: packaged desktop authentication, two Terminal audits, reviewed nginx restart, ticket replay denial and lock')
finally:
    proc.stdin.close()
    try:
        proc.wait(timeout=20)
    except subprocess.TimeoutExpired:
        proc.kill()
        raise
    assert secret not in proc.stdout.read()
    for path in base.glob('harbor.sqlite*'):
        assert secret not in path.read_bytes()
