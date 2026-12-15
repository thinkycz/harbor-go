import fcntl
import hashlib
import pwd
import tempfile


def run(*cmd, data=None):
    return subprocess.run(cmd, check=True, input=data, capture_output=True, text=True, timeout=30).stdout.strip()


def replace_rule(access, rule):
    with tempfile.NamedTemporaryFile("w", dir=access.parent, delete=False) as handle:
        handle.write(rule)
    os.replace(handle.name, access)
    run("nginx", "-t")
    reload_nginx(run)


def review_production(args, initial=False):
    metadata = Path("/var/lib/harbor/projects") / args["token"]
    spec = json.loads((metadata / "plan.json").read_text())
    if spec.get("profile") != "laravel-production-v1" or any(spec[k] != args[k] for k in ("owner", "domain", "root")):
        raise ValueError()
    owner, domain = spec["owner"], spec["domain"]
    root = Path(spec["root"])
    current = root / "current"
    if root.resolve() != root or root.owner() != owner or str(pwd.getpwnam(owner).pw_uid) != (metadata / "account").read_text():
        raise ValueError()
    site_id = hashlib.sha256(str(root).encode()).hexdigest()[:16]
    if initial:
        # The release runner already holds both locks.
        if spec.get("publicPreview") is not True or args["action"] != "open_preview" or spec["revision"] != args["revision"]:
            raise ValueError()
        args["keys"] = sorted(production_fields(spec.get("invoiceBackup")))
    else:
        jobs = Path("/var/lib/harbor/jobs")
        lock = open(jobs / (site_id + ".lock"), "a")
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        nginx = open(jobs / "nginx.lock", "a")
        fcntl.flock(nginx, fcntl.LOCK_EX | fcntl.LOCK_NB)
    access, passwd = preview_files(owner)
    site = Path("/etc/nginx/sites-available") / domain
    if (site.is_symlink() or access.is_symlink() or passwd.is_symlink() or
            (Path("/etc/nginx/sites-enabled") / domain).resolve() != site or
            hashlib.sha256(site.read_bytes()).hexdigest() != (metadata / "site.sha256").read_text() or
            "include " + str(access) + ";" not in site.read_text()):
        raise ValueError()
    rule = preview_rule(owner)
    public_preview = "# Harbor public preview\n"
    current_rule = access.read_text()
    if current_rule not in ("", rule, public_preview):
        raise ValueError()
    private = current_rule == rule
    preview = current_rule == public_preview
    action = args["action"]
    if action == "restrict":
        replace_rule(access, rule)
        private = True
        preview = False
    blockers = []

    def user(*cmd, data=None):
        return run("runuser", "-u", owner, "--", "env", "PATH=/opt/harbor/sites/"+owner+"/bin:/usr/bin:/bin",
                   *cmd, data=data)

    def http(auth, path=None):
        flags = ["-K", str(metadata / "preview.curl")] if auth else []
        return run("curl", "-qs", *flags, "--max-time", "8", "--noproxy", "*", "--resolve",
                   domain + ":443:127.0.0.1", "-o", "/dev/null", "-w", "%{http_code}", "https://"+domain+(path or spec.get("health", "/")))

    def check_home(auth):
        flags = ["-K", str(metadata / "preview.curl")] if auth else []
        origin = "https://" + domain
        status, _, location = run("curl", "-qs", *flags, "--max-time", "8", "--noproxy", "*",
                                  "--resolve", domain+":443:127.0.0.1", "-o", "/dev/null", "-w",
                                  "%{http_code} %{redirect_url}", origin+"/").partition(" ")
        return status.startswith("2") or (status in ("301","302","303","307","308") and
               location.startswith(origin+"/") and http(auth, location[len(origin):]).startswith("2"))

    def revision():
        if not current.is_symlink() or str(current.resolve()) != args["current"]:
            return ""
        return user("git", "-C", str(current), "rev-parse", "HEAD")

    active = revision()
    if not active or active != args["revision"]:
        blockers.append("Check active revision against the latest deployment.")
    env = root / "shared/.env"
    raw = user("cat", str(env))
    if action == "configure":
        if spec.get("invoiceBackup") and not args.get("group"):
            original = next((x for x in raw.splitlines() if x.startswith("INVOICE_BACKUP_PASSWORD=")), "")
            if original and original not in production_values(args["values"], True).splitlines():
                raise ValueError()
        changed = active != args["revision"] and (active or args["current"])
        if not private or changed or http(False,"/") != "401":
            raise ValueError()
        extra = production_values(args["values"], spec.get("invoiceBackup"), args.get("group", ""))
        updated = "".join(x+"\n" for x in raw.splitlines() if x.partition("=")[0] not in args["values"]) + extra

        def apply(content):
            user("sh", "-ec", 'umask 077; tmp=$(mktemp "$1.XXXXXX"); cat > "$tmp"; mv -T "$tmp" "$1"',
                 "sh", str(env), data=content)
            if active:
                user("sh", "-ec", 'cd "$1"; umask 077; php artisan config:cache', "sh", str(current))
                for i in range(spec["workers"]):
                    run("systemctl", "restart", f"harbor-{owner}-worker-{i}.service")
        try:
            apply(updated)
        except Exception:
            apply(raw+"\n")
            raise
        raw = updated
        (metadata / "attested").unlink(missing_ok=True)
    release_ok = not blockers
    captured = spec.get("mailpit", False) and any(line.startswith("MAIL_HOST=") and line.split("=", 1)[1].strip('"') in ("localhost", "127.0.0.1", "::1") for line in raw.splitlines())
    if captured:
        try:
            run("systemctl", "is-active", "harbor-"+owner+"-mailpit.service")
        except Exception:
            release_ok = False
            blockers.append("Verify the private Mailpit service.")
        blockers.append("Mailpit captures messages. Configure external SMTP before public launch.")
    configured = [k for k in args["keys"] if any(x.startswith(k+"=") and x != k+"=" for x in raw.splitlines())]
    if configured != args["keys"]:
        if set(args["keys"]) - set(configured) != {"INVOICE_BACKUP_MIRROR"}:
            release_ok = False
        blockers.append("Complete private application settings.")
    if spec.get("invoiceBackup"):
        try:
            mirror = json.loads(next(x.partition("=")[2] for x in raw.splitlines() if x.startswith("INVOICE_BACKUP_MIRROR=")))
            user("sh", "-ec", 'test -d "$1" && test -w "$1" && test -f "$1/.easyinvoice-backup-volume" && test ! -s "$1/.easyinvoice-backup-volume" && mount=$(findmnt -no TARGET -T "$1") && test -n "$mount" && test "$mount" != /',
                 "sh", mirror)
        except Exception:
            blockers.append("Check the off-site mount, write access and empty .easyinvoice-backup-volume marker.")
    launch_only = len(blockers)
    try:
        port, password = json.loads((metadata / "redis.json").read_text())
        run("systemctl", "is-active", "harbor-"+owner+"-redis")
        if not redis_ping(port, password):
            raise ValueError()
    except Exception:
        blockers.append("Verify the dedicated Redis instance and append-only persistence.")
    for i in range(spec["workers"]):
        try:
            run("systemctl", "is-active", f"harbor-{owner}-worker-{i}.service")
        except Exception:
            blockers.append("Check queue worker "+str(i)+".")
    try:
        run("systemctl", "is-active", "cron")
        command = ("PATH=/opt/harbor/sites/"+owner+"/bin:/usr/bin:/bin /bin/bash provision/crontab/scheduler.sh"
                   if spec.get("schedulerScript") else "php"+spec["php"]+" artisan schedule:run")
        if "* * * * * cd "+str(current)+" && "+command not in run("crontab", "-u", owner, "-l").splitlines():
            raise ValueError()
    except Exception:
        blockers.append("Verify the per-minute scheduler.")
    try:
        if not http(private).startswith("2") or not check_home(private) or private and (http(False) != "401" or http(False,"/") != "401"):
            raise ValueError()
    except Exception:
        blockers.append("Verify HTTPS, preview access and application health.")
    attested = metadata / "attested"
    healthy = release_ok and len(blockers) == launch_only
    opening = action in ("launch", "open_preview")
    if opening and not private:
        blockers.append("Access changed after review. Recheck public traffic.")
    can_preview = healthy and (captured or (initial and not blockers and not spec.get("mailpit")))
    if action == "open_preview" and not can_preview:
        blockers.append("Verify release health and preview mail settings before opening access.")
    if private and ((action == "launch" and not blockers) or (action == "open_preview" and can_preview)):
        try:
            replace_rule(access, public_preview if action == "open_preview" else "")
            if not http(False).startswith("2") or not check_home(False) or revision() != active:
                raise ValueError()
            if action == "launch":
                attested.write_text(active)
            else:
                attested.unlink(missing_ok=True)
                preview = True
            private = False
        except Exception:
            replace_rule(access, rule)
            if http(False,"/") != "401":
                raise ValueError()
            blockers.append("Launch failed. Preview protection restored.")
    return dict(access="private" if private else "public", revision=active, configured=configured,
                publicPreview=preview, capturedMail=bool(captured),
                previewVerified=(private or preview) and healthy and len(blockers)==launch_only,
                blockers=blockers, attested=attested.exists() and attested.read_text()==active)
