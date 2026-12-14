import os
import pwd
import signal
import subprocess
import sys
import re
from pathlib import Path

# Only this fixed dispatcher writes the root-owned unit payload.
token = args["token"]
if not re.fullmatch("[a-f0-9]{32}", token):
    raise ValueError()
owner_mode = args.get("ownerMode", False)
jobs = Path.home() / ".local/state/harbor/jobs" if owner_mode else Path("/var/lib/harbor/jobs")
base = jobs / token
unit = "harbor-" + token


def report(state, summary):
    print(json.dumps(dict(status=state, summary=summary)))
    sys.exit()


if owner_mode and (not os.getuid() or jobs.resolve() != jobs):
    report("failed", "Invalid owner job directory.")
if args.get("runner"):
    if owner_mode:
        project = args["project"]
        workflow = project["settings"].get("workflow")
        static = project["kind"] == "Static site" and workflow == "static-release"
        php = project["kind"] == "Laravel PHP" and workflow in ("php-assets-first", "php-assets-last")
        if (pwd.getpwuid(os.getuid()).pw_name != project["owner"]
                or project["settings"].get("provision") or not project["settings"].get("current")
                or not (static or php)
                or (static and any(args["settings"].get(k) for k in ("build", "post", "migrate")))
                or any(k.startswith("systemd:") or (k.startswith("supervisor:") and
                       (not php or scope != "exclusive" or k.count(":") != 2))
                       for k, scope in project["links"].items())):
            report("failed", "Owner releases require an existing static or PHP site with supported worker links.")
    if base.exists():
        report("unknown", "Attempt already exists. Checking result.")
    try:
        base.mkdir(mode=0o700, parents=True)
        (base / "runner.py").write_text(args.pop("runner"))
        (base / "input.json").write_text(json.dumps(args))
        if owner_mode:
            signal.signal(signal.SIGHUP, signal.SIG_IGN)
            proc = subprocess.Popen(
                ["/usr/bin/timeout", "3600", "/usr/bin/python3", "-IB", "runner.py"],
                cwd=base, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                start_new_session=True,
            )
            (base / "pid").write_text(str(proc.pid))
            report("running", "Release started as the project owner.")
        subprocess.run(
            [
                "systemd-run",
                "--quiet",
                "--collect",
                "--unit=" + unit,
                "--property=RuntimeMaxSec=3600",
                "--working-directory=" + str(base),
                "/usr/bin/python3",
                "-IB",
                "runner.py",
            ],
            check=True,
        )
    except Exception:
        report("failed", "Could not launch the release runner. Check permissions.")
    report("running", "Release runner started")

result = base / "result.json"
data = None
if result.exists():
    data = json.loads(result.read_text())
    data["steps"] = data["steps"][args.get("offset", 0) :]
    if data["status"] != "running":
        print(json.dumps(data))
        sys.exit()
if owner_mode:
    try:
        proc = Path("/proc") / str(int((base / "pid").read_text()))
        if (proc / "cwd").resolve(strict=True) != base:
            raise ValueError()
    except (OSError, ValueError):
        report("unknown", "Owner job ended without a final record. Inspect the active link.")
elif subprocess.run(["systemctl", "is-active", "--quiet", unit]).returncode:
    report("unknown", "No final result and no active unit. Review the live target before retrying.")
if data is not None:
    print(json.dumps(data))
else:
    report("running", "Starting release runner")
