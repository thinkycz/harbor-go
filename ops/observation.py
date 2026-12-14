"""Read-only evidence collector. Run with the reviewed continuity module alongside."""
import argparse
import hashlib
import json
import math
from pathlib import Path
import re
import sqlite3
import time
from urllib.parse import urlsplit

import continuity
from proof import lineage_proven, rotation

WEEK = 168 * 3600


def require(condition, reason):
    if not condition:
        raise ValueError(reason)


def window(db, report, config, now):
    since = report["since"]
    last = report["history"][-1][0]
    require(report["observing"] is True and report["mode"] == "local" and report["timerCovered"]
            and not report["failures"] and 0 < since <= last and 0 <= now-last <= 900,
            "Inactive, failed or stale monitor")
    require(config["mode"] == "local" and config["observationEnabled"] is True
            and "certbot.timer" in config["services"] and config["routes"]
            and {urlsplit(u).hostname for u in config["routes"]} == set(config["renewals"])
            and all(u.startswith("https://") for u in config["routes"]), "Incomplete scope")
    for field, key in [('serviceNames','services'), ('schedulerNames','schedulers'),
                       ('workerNames','workers'), ('renewalHosts','renewals')]:
        require(sorted(report[field]) == sorted(config[key]), "Coverage mismatch: "+field)
    start = max(since, last-WEEK-900)
    previous = first = count = gap = 0
    digest = hashlib.sha256()
    for at, metrics, routes in db.execute("SELECT at, metrics, routes FROM samples WHERE at>=? ORDER BY at", (start,)):
        sample, checks = json.loads(metrics), json.loads(routes)
        require(len(sample)==6 and sample[0]==at and sample[3]==0
                and all(math.isfinite(x) and 0<=x<=100 for x in (sample[1],sample[2],sample[4]))
                and math.isfinite(sample[5]) and sample[5]>=0, "Invalid or failed sample")
        require(checks.keys()==config["routes"].keys() and all(v[0]==1 and 0<=v[1]<float('inf')
                for v in checks.values()), "Missing or failed route")
        if previous:
            gap = max(gap,at-previous)
        first = first or at
        previous = at
        count += 1
        digest.update(json.dumps([at,sample,checks],sort_keys=True).encode()+b'\n')
    require(previous==last and first and gap<=900, "Gap or inconsistent monitor snapshot")
    require(not any(json.loads(row[0]) for row in db.execute("SELECT failures FROM incidents WHERE at>=?",(first,))),
            "Incident during window")
    return dict(first=first,last=last,count=count,maxGap=gap,seconds=last-first,
                complete=last-first>=WEEK,sha256=digest.hexdigest())


def collect(scope, now):
    state = Path('/var/lib/harbor-continuity')
    status = continuity.STATUS
    config = json.loads(Path('/etc/harbor/continuity.json').read_text())
    def check_scope():
        require(re.fullmatch('[a-f0-9]{64}',scope) and scope == continuity.configuration_digest(config)
                == (state/'monitor-scope').read_text(), 'Reviewed monitoring scope changed')
    check_scope()
    report = json.loads((status/'monitor.json').read_text())
    db = sqlite3.connect((state/'monitor.sqlite').as_uri()+'?mode=ro', uri=True)
    try:
        db.execute('BEGIN')
        result = window(db,report,config,now)
    finally:
        db.close()
    lineages = json.loads(Path('/etc/harbor/renewals.json').read_text())
    names = [name for domains in lineages.values() for name in domains]
    require(sorted(names)==sorted(config['renewals']) and len(names)==len(set(names))==12
            and len(lineages)==10 and all(re.fullmatch('[a-z0-9][a-z0-9.-]+',n) for n in names)
            and all(lineages.values()), 'Expected ten lineages with twelve distinct hostnames')
    proofs = {}
    pending = []
    for lineage, domains in lineages.items():
        records = [json.loads((status/('tls-'+n+'.json')).read_text()) for n in domains]
        if lineage_proven(records, now):
            proofs[lineage] = {n:r['scheduled'] for n,r in zip(domains,records)}
        else:
            pending.append(lineage)
    check_scope()
    require(report == json.loads((status/'monitor.json').read_text()), 'Monitor advanced, retry collection')
    return dict(version=1, collected=now, scope=scope, observation=result, rotations=proofs,
                since=report['since'], routes=sorted(urlsplit(u).hostname for u in config['routes']),
                workers=config['workers'], schedulers=list(config['schedulers']),
                services=config['services'], renewals=config['renewals'],
                pending=pending, decision='NO-GO' if pending or not result['complete'] else 'REVIEW REQUIRED',
                manualChecks=['Harbor offline','Worker and scheduler execution','Recovery access',
                              'Fresh inventory and handovers','Account terms and billing'])


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('scope',help='Independently reviewed monitor scope SHA-256')
    args = parser.parse_args()
    print(json.dumps(collect(args.scope,int(time.time())),sort_keys=True,indent=2))
