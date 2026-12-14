"""Review and switch a single existing nginx vhost to a separately issued Certbot lineage."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import ssl
import subprocess
import tempfile

SITES = Path("/etc/nginx/sites-available")
LIVE = Path("/etc/letsencrypt/live")
ENROLLED = Path("/etc/harbor/renewals.json")
HOOK = Path("/etc/letsencrypt/renewal-hooks/deploy/harbor")
RECEIPTS = Path("/etc/harbor/tls-switches")
STATUS = Path("/var/lib/harbor-status")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def trusted(path):
    for part in (path, *path.parents):
        require(not part.is_symlink() and part.stat().st_uid == 0 and not part.stat().st_mode & 0o022,
                "Untrusted file or directory")


def run(*args, env=None):
    return subprocess.run(args, timeout=90, check=True, stdout=subprocess.PIPE, text=True, env=env).stdout


def candidate(original, lineage, domains):
    require(len(re.findall(r"^\s*server\s*\{", original, re.M)) == 1, "Expected a single server block")
    names = re.findall(r"^\s*server_name\s+([^;]+);", original, re.M)
    require(len(names) == 1 and set(names[0].split()) == set(domains), "Review all server names")
    for directive, file in [("ssl_certificate", "fullchain.pem"), ("ssl_certificate_key", "privkey.pem")]:
        pattern = rf"^(\s*{directive}\s+)(/etc/nginx/ssl/[a-zA-Z0-9._/-]+);"
        found = re.findall(pattern, original, re.M)
        require(len(found) == 1 and ".." not in found[0][1], "Expected one legacy TLS binding")
        original = re.sub(pattern, lambda m: m[1]+str(lineage / file)+";", original, flags=re.M)
    return original


def replace(path, text, mode):
    with tempfile.NamedTemporaryFile("w", dir=path.parent, delete=False) as tmp:
        tmp.write(text)
        tmp.flush()
        os.fsync(tmp.fileno())
    Path(tmp.name).chmod(mode)
    Path(tmp.name).replace(path)


def digest(text):
    return hashlib.sha256(text.encode()).hexdigest()


def reload_nginx():
    run("/usr/sbin/nginx", "-t")
    run("/usr/bin/systemctl", "reload", "nginx")


def check_receipt(path, previous, fingerprint):
    trusted(path)
    record = json.loads(path.read_text())
    require(record.get("switched") and record["switched"] != previous
            and record.get("fingerprint") == fingerprint and record.get("failure") == "",
            "Missing fresh certificate switch verification")


def redirect_candidate(text, original, lineage, domains):
    require(len(domains) == 2 and domains[1] == "www." + domains[0], "Expected apex and www")
    starts = list(re.finditer(r"^[ \t]*server\s*\{", text, re.M))
    require(len(starts) in (1, 2), "Unexpected redirect blocks")
    prefix, block = text[:starts[-1].start()], text[starts[-1].start():]
    require("ssl_certificate" not in prefix, "Unexpected extra binding")
    require(re.findall(r"^\s*return\s+301\s+([^;]+);", block, re.M)
            in (["https://" + domains[0] + "$request_uri"], ["$scheme://" + domains[0] + "$request_uri"]),
            "Expected www redirect to apex")
    for directive in ("ssl_certificate", "ssl_certificate_key"):
        pattern = rf"^\s*{directive}\s+([^;]+);"
        require(re.findall(pattern, original, re.M) == re.findall(pattern, block, re.M),
                "Redirect uses different TLS material")
    return prefix + candidate(block, lineage, domains[1:])


def takeover(site, lineage_name, domains, confirm=None, redirect=None, redirect_digest=None):
    require(re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9._-]*", site), "Invalid site")
    require(re.fullmatch(r"[a-z0-9][a-z0-9.-]*", lineage_name), "Invalid lineage")
    require(domains and all(re.fullmatch(r"[a-z0-9][a-z0-9.-]*\.[a-z]{2,}", d) for d in domains), "Invalid domains")
    path = SITES / site
    trusted(path)
    require(path.is_file() and path.stat().st_nlink == 1, "Check nginx site")
    enabled = SITES.parent / "sites-enabled" / site
    require(enabled.resolve(strict=True) == path, "Site is not enabled")
    original = path.read_text()
    lineage = LIVE / lineage_name
    new = candidate(original, lineage, domains if redirect is None else domains[:1])
    if redirect is not None:
        require(redirect.is_absolute() and ".." not in redirect.parts
                and redirect.is_relative_to(SITES.parent / "forge-conf")
                and redirect.name in ("redirect.conf", "ssl_redirect.conf"), "Unexpected redirect file")
        trusted(redirect)
        require(redirect.is_file() and redirect.stat().st_nlink == 1, "Unsafe redirect")
        old_redirect = redirect.read_text()
        new_redirect = redirect_candidate(old_redirect, original, lineage, domains)
        redirect_mode = redirect.stat().st_mode & 0o777
        print("Review redirect", redirect, digest(old_redirect))
        require(not confirm or redirect_digest == digest(old_redirect), "Redirect changed. Preview again.")
    print("Review", site, "names", *domains, "new lineage", lineage_name, "configuration digest", digest(original))
    if not confirm:
        return
    require(confirm == digest(original), "Configuration changed. Preview again.")
    for item in [ENROLLED, HOOK, lineage, Path("/etc/letsencrypt/renewal")/(lineage_name+".conf")]:
        trusted(item)
    require(os.access(HOOK, os.X_OK), "Missing executable hook")
    require(json.loads(ENROLLED.read_text()).get(lineage_name) == domains, "Review exact enrollment")
    require(run("systemctl", "is-enabled", "certbot.timer").strip()=="enabled", "Enable the timer first")
    run("systemctl", "is-active", "certbot.timer")
    cert = lineage / "cert.pem"
    for item in [cert, lineage/"fullchain.pem", lineage/"privkey.pem", lineage/"chain.pem"]:
        resolved = item.resolve(strict=True)
        require(resolved.parent == LIVE.parent / "archive" / lineage_name, "Unexpected Certbot archive")
        trusted(resolved)
    names = run("openssl", "x509", "-in", str(cert), "-noout", "-ext", "subjectAltName")
    require(set(re.findall(r"DNS:([^,\s]+)", names))==set(domains), "Certificate names differ")
    for domain in domains:
        run("openssl", "verify", "-verify_hostname", domain, "-untrusted", str(lineage/"chain.pem"), str(cert))
    run("openssl","x509","-noout","-checkend","2592000","-in",str(cert))
    run("/usr/sbin/nginx","-t")
    RECEIPTS.mkdir(mode=0o700, exist_ok=True)
    trusted(RECEIPTS)
    receipt = RECEIPTS/(site+"-"+confirm)
    if not receipt.exists():
        replace(receipt, original, 0o600)
    trusted(receipt)
    require(receipt.read_text()==original and path.read_text()==original, "Configuration changed")
    mode = path.stat().st_mode & 0o777
    fingerprint = hashlib.sha256(ssl.PEM_cert_to_DER_cert(cert.read_text())).hexdigest()
    previous = {}
    for domain in domains:
        proof = STATUS / ("tls-" + domain + ".json")
        if proof.exists():
            trusted(proof)
        previous[proof] = json.loads(proof.read_text()).get("switched") if proof.exists() else None
    if redirect is not None:
        saved = RECEIPTS / (site + "-www-" + redirect_digest)
        if not saved.exists():
            replace(saved, old_redirect, 0o600)
        trusted(saved)
        require(saved.read_text() == redirect.read_text() == old_redirect, "Redirect changed")
    require(path.read_text() == original, "Site changed")
    replace(path, new, mode)
    try:
        if redirect is not None:
            replace(redirect, new_redirect, redirect_mode)
        # The hook tests configuration, reloads and verifies the exact SNI leaf.
        env = dict(os.environ, RENEWED_LINEAGE=str(lineage), RENEWED_DOMAINS=" ".join(domains), HARBOR_SWITCH="1")
        run(str(HOOK), env=env)
        for proof, stamp in previous.items():
            check_receipt(proof, stamp, fingerprint)
    except BaseException:
        require(path.read_text()==new, "Configuration changed during activation. Review manually.")
        replace(path, original, mode)
        if redirect is not None:
            require(redirect.read_text() in (old_redirect, new_redirect), "Redirect changed during activation")
            replace(redirect, old_redirect, redirect_mode)
        reload_nginx()
        raise
    print("Origin switched. Verify public TLS before retiring any prior schedule. Previous configuration", receipt)


if __name__ == "__main__":
    os.environ.clear()
    os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C", HOME="/root")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("site")
    parser.add_argument("lineage")
    parser.add_argument("domains", nargs="+")
    parser.add_argument("--confirm")
    parser.add_argument("--redirect", type=Path)
    parser.add_argument("--redirect-digest")
    args = parser.parse_args()
    takeover(args.site, args.lineage, args.domains, args.confirm, args.redirect, args.redirect_digest)
