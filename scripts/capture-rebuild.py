"""Capture only a disposable MySQL rehearsal's empty table definitions and migration names."""
import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("socket", type=Path)
parser.add_argument("schema")
parser.add_argument("live")
parser.add_argument("candidate")
parser.add_argument("checkout", type=Path)
parser.add_argument("output", type=Path)
a = parser.parse_args()
if (not a.socket.is_socket() or not re.fullmatch("[a-z][a-z0-9_]{1,60}_ci", a.schema)
        or not all(re.fullmatch("[a-f0-9]{40}", x) for x in (a.live, a.candidate)) or a.live == a.candidate):
    parser.error("Use an isolated local *_ci schema, socket and two distinct full revisions")


def query(stmt):
    return subprocess.check_output(["mysql", "--no-defaults", "--protocol=socket", "--socket="+str(a.socket),
                                    "-uroot", "-NBr", a.schema, "-e", stmt], text=True).strip()


tables = {}
for table in query("SHOW TABLES").splitlines():
    if not re.fullmatch("[a-z][a-z0-9_]{0,63}", table):
        raise ValueError("Unexpected table")
    if table != "migrations" and query(f"SELECT COUNT(*) FROM `{table}`") != "0":
        raise ValueError("Use an empty rehearsal without seed data")
    ddl = query(f"SHOW CREATE TABLE `{table}`").split("\t", 1)[1]
    tables[table] = re.sub(r" ENGINE=InnoDB AUTO_INCREMENT=\d+ ", " ENGINE=InnoDB ", ddl)
files = {}
for name in query("SELECT migration FROM migrations ORDER BY id").splitlines():
    if not re.fullmatch("[0-9_]{17}_[a-z0-9_]+", name):
        raise ValueError("Unexpected migration name")
    path = "database/migrations/" + name + ".php"
    content = subprocess.check_output(["git", "-C", a.checkout, "show", a.candidate+":"+path])
    files[name] = hashlib.sha256(content).hexdigest()
with a.output.open("x") as f:
    json.dump(dict(live=a.live, candidate=a.candidate, tables=tables, files=files), f, sort_keys=True)
