#!/usr/bin/python3 -IB
"""Certbot deploy hook for explicitly enrolled nginx sites."""
import datetime
import hashlib
import json
import os
from pathlib import Path
import re
import socket
import ssl
import subprocess
import tempfile
import time

STATUS = Path("/var/lib/harbor-status")


def timer_invocation():
    # Certbot also invokes deploy hooks during forced and operator-initiated runs.
    try:
        def property_value(unit, key):
            return subprocess.check_output(
                ["/usr/bin/systemctl", "show", unit, "-p", key, "--value"],
                timeout=5, text=True).strip()
        pid = int(property_value("certbot.service", "MainPID"))
        start = int(property_value("certbot.service", "ExecMainStartTimestampMonotonic"))
        trigger = int(subprocess.check_output([
            "/usr/bin/busctl", "get-property", "org.freedesktop.systemd1",
            "/org/freedesktop/systemd1/unit/certbot_2etimer",
            "org.freedesktop.systemd1.Timer", "LastTriggerUSecMonotonic"],
            timeout=5, text=True).split()[-1])
        if pid <= 1 or not trigger or not 0 <= start - trigger <= 30_000_000:
            return ""
        parent = os.getppid()
        while parent > 1 and parent != pid:
            parent = int(Path(f"/proc/{parent}/stat").read_text().rsplit(")", 1)[1].split()[1])
        if parent != pid:
            return ""
        args = Path(f"/proc/{pid}/cmdline").read_bytes().rstrip(b"\0").split(b"\0")
        if args[0].startswith(b"/usr/bin/python3"):
            args = args[1:]
        if args != [b"/usr/bin/certbot", b"-q", b"renew", b"--no-random-sleep-on-renew"]:
            return ""
        invocation = property_value("certbot.service", "InvocationID")
        return invocation if re.fullmatch("[a-f0-9]{32}", invocation) else ""
    except (OSError, ValueError, IndexError, subprocess.SubprocessError):
        return ""


def publish(domain, fingerprint, failure, invocation="", dates=None):
    STATUS.mkdir(mode=0o755, exist_ok=True)
    STATUS.chmod(0o755)
    target = STATUS / ("tls-" + domain + ".json")
    record = json.loads(target.read_text()) if target.exists() else {}
    now = datetime.datetime.now(datetime.timezone.utc).isoformat()
    old = record.get("fingerprint", "")
    switch = os.environ.get("HARBOR_SWITCH") == "1"
    scheduled = bool(invocation and not switch and old and old != fingerprint and not failure)
    event = failure or ("Binding activated" if switch else "Scheduled renewal verified" if scheduled
                        else "Verified leaf without scheduled replacement")
    record["history"] = (record.get("history", []) + [[now, event]])[-12:]
    if not failure:
        if switch or old != fingerprint:
            record.update(fingerprint=fingerprint, verified="", scheduled={})
        if switch:
            record.update(switched=now)
        if scheduled:
            proof = dict(at=now, previous=old, replacement=fingerprint, invocation=invocation,
                         dates=dates, reload=True, served=True)
            record.update(verified=now, scheduled=proof, rotations=(record.get("rotations", [])+[proof])[-12:])
        record["lastCheck"] = now
    record["failure"] = failure
    with tempfile.NamedTemporaryFile(mode="w", dir=STATUS, delete=False) as tmp:
        json.dump(record, tmp)
    Path(tmp.name).chmod(0o644)
    Path(tmp.name).replace(target)


def served(domain, fingerprint):
    ctx = ssl.create_default_context()
    for _ in range(6):
        try:
            with socket.create_connection(("127.0.0.1", 443), timeout=3) as raw:
                with ctx.wrap_socket(raw, server_hostname=domain) as conn:
                    if hashlib.sha256(conn.getpeercert(binary_form=True)).hexdigest() == fingerprint:
                        return True
        except OSError:
            pass
        time.sleep(1)
    return False


def deploy(lineage, domains, approved):
    if lineage.name not in approved:
        return
    if lineage.parent != Path("/etc/letsencrypt/live") or not domains or set(domains) != set(approved[lineage.name]):
        raise ValueError("Renewed names do not match enrollment")
    if any(not re.fullmatch(r"[a-z0-9][a-z0-9.-]*\.[a-z]{2,}", d) for d in domains):
        raise ValueError("Invalid domain")
    stage = "Cannot read renewed certificate"
    try:
        leaf = ssl.PEM_cert_to_DER_cert((lineage / "cert.pem").read_text())
        fingerprint = hashlib.sha256(leaf).hexdigest()
        stage = "nginx configuration test failed"
        subprocess.run(["/usr/sbin/nginx", "-t"], timeout=30, check=True)
        stage = "nginx reload failed"
        subprocess.run(["/usr/bin/systemctl", "reload", "nginx"], timeout=45, check=True)
        stage = "Origin did not serve the renewed certificate"
        if not all(served(d, fingerprint) for d in domains):
            raise RuntimeError(stage)
        stage = "Cannot publish public certificate for inventory"
        STATUS.mkdir(mode=0o755, exist_ok=True)
        with tempfile.NamedTemporaryFile(mode="w", dir=STATUS, delete=False) as tmp:
            tmp.write(ssl.DER_cert_to_PEM_cert(leaf))
        Path(tmp.name).chmod(0o644)
        Path(tmp.name).replace(STATUS / ("leaf-" + lineage.name + ".pem"))
    except Exception:
        for domain in domains:
            publish(domain, "", stage)
        raise
    invocation = timer_invocation()
    dates = subprocess.check_output(["/usr/bin/openssl", "x509", "-noout", "-dates",
                                     "-in", str(lineage / "cert.pem")], timeout=10, text=True).splitlines()
    for domain in domains:
        publish(domain, fingerprint, "", invocation, dates)


if __name__ == "__main__":
    deploy(Path(os.environ["RENEWED_LINEAGE"]), os.environ["RENEWED_DOMAINS"].split(),
           json.loads(Path("/etc/harbor/renewals.json").read_text()))
