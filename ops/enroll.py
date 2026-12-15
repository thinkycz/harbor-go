def enroll_certificate(domain, hook_source=None, *, retest=False):
    """Called under the nginx lock for Harbor-issued single-name certificates."""
    import datetime
    import hashlib
    import json
    import os
    from pathlib import Path
    import re
    import ssl
    import subprocess
    import tempfile

    if not re.fullmatch(r"[a-z0-9][a-z0-9.-]*\.[a-z]{2,}", domain):
        raise ValueError("Invalid DNS name")
    lineage = Path("/etc/letsencrypt/live") / domain
    registry = Path("/etc/harbor/renewals.json")
    hook = Path("/etc/letsencrypt/renewal-hooks/deploy/harbor")
    status = Path("/var/lib/harbor-status")
    proof = status / ("tls-" + domain + ".json")
    public_leaf = status / ("leaf-" + domain + ".pem")

    def secure(path, directory=False):
        if (path.resolve() != path or path.is_symlink() or path.stat().st_uid != 0
                or path.stat().st_mode & 0o022 or not (path.is_dir() if directory else path.is_file())):
            raise ValueError("Unsafe enrollment path")

    def save(path, data, mode):
        with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as tmp:
            tmp.write(data)
        try:
            os.chmod(tmp.name, mode)
            os.replace(tmp.name, path)
        finally:
            Path(tmp.name).unlink(missing_ok=True)

    secure(lineage, True)
    secure(Path("/etc/letsencrypt/renewal") / (domain + ".conf"))
    leaf = lineage / "cert.pem"
    names = subprocess.check_output(["openssl", "x509", "-in", str(leaf), "-noout", "-ext", "subjectAltName"],
                                    text=True, timeout=10).splitlines()
    if len(names) != 2 or names[1].strip() != "DNS:" + domain:
        raise ValueError("Review certificate names")
    fingerprint = hashlib.sha256(ssl.PEM_cert_to_DER_cert(leaf.read_text())).hexdigest()
    for folder in (registry.parent, hook.parent, status):
        folder.mkdir(parents=True, exist_ok=True, mode=0o755)
        secure(folder, True)
    for path in (hook, registry, proof, public_leaf):
        if os.path.lexists(path):
            secure(path)
    original = registry.read_bytes() if registry.exists() else None
    entries = json.loads(original) if original is not None else {}
    if entries.get(domain, [domain]) != [domain] or any(domain in v for k, v in entries.items() if k != domain):
        raise ValueError("Conflicting certificate enrollment")
    if not hook.exists():
        if not hook_source:
            raise ValueError("Missing renewal hook")
        save(hook, hook_source.encode(), 0o700)
    if not os.access(hook, os.X_OK):
        raise ValueError("Inactive renewal hook")

    def verified():
        if not proof.exists() or not public_leaf.exists():
            return False
        record = json.loads(proof.read_bytes())
        return (not record.get("failure") and record.get("fingerprint") == fingerprint
                and ssl.PEM_cert_to_DER_cert(public_leaf.read_text()) == ssl.PEM_cert_to_DER_cert(leaf.read_text()))

    def rehearse():
        record = json.loads(proof.read_bytes())
        if record.get("simulation") and not retest:
            return
        subprocess.run(["certbot", "renew", "--cert-name", domain, "--dry-run", "--no-directory-hooks",
                        "--no-random-sleep-on-renew", "-n"], check=True, capture_output=True, timeout=420)
        if not verified() or json.loads(proof.read_bytes()) != record:
            raise ValueError("Renewal evidence changed")
        record["simulation"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
        save(proof, json.dumps(record).encode(), 0o644)

    if domain in entries and verified():
        rehearse()
        return
    added = domain not in entries
    entries[domain] = [domain]
    updated = json.dumps(entries).encode()
    if added:
        save(registry, updated, 0o600)
    try:
        subprocess.run([str(hook)], env=dict(os.environ, RENEWED_LINEAGE=str(lineage), RENEWED_DOMAINS=domain),
                       capture_output=True, timeout=120, check=True)
        if not verified():
            raise ValueError("Certificate verification missing")
    except Exception:
        if added and registry.read_bytes() == updated:
            if original is None:
                registry.unlink()
            else:
                save(registry, original, 0o600)
        raise
    rehearse()
