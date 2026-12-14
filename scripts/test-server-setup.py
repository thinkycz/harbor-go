"""Run only against a new mountless disposable Lima machine."""

import json
import os
from pathlib import Path
import subprocess
import sys

home = Path(os.environ["LIMA_HOME"]).resolve()
if (
    home.parent.parent != Path("/tmp").resolve()
    or not home.parent.name.startswith("harbor-check.")
    or home.name != "vms"
):
    raise SystemExit("Use a private /tmp/harbor-check.*/vms directory")
vm = os.environ.get("TEST_VM", "harbor-test")
if not __debug__ or vm not in ("harbor-test", "harbor-debian", "harbor-bootstrap"):
    raise SystemExit("Expected a disposable fixture")


def guest(program):
    transport = ["limactl", "shell", vm, "--"]
    if os.environ.get("HARBOR_TEST_NESTED")=="1":
        if os.uname().nodename not in ("lima-harbor-lab-primary","lima-harbor-lab-secondary") or vm!="harbor-test":
            raise SystemExit("Expected nested Linux fixture")
        transport=["ssh","-F",str(home/vm/"ssh.config"),"lima-harbor-test"]
    return subprocess.run(
        [*transport, "sudo", "-n", "python3", "-IB", "-"],
        input=program,
        text=True,
        stdout=subprocess.PIPE,
        check=True,
    ).stdout.strip()


def software(name):
    args = dict(software=name, port="22", timezone="UTC")
    script = Path("actions/remote/software.py").read_text().split("\ntry:\n    print(json.dumps(setup()))")[0]
    for phase in ("review", "install"):
        result = json.loads(guest("args=" + repr(args) + "\n" + script + "\nprint(json.dumps(setup()))"))
        if phase == "review":
            args["digest"] = result["digest"]
        else:
            assert result["summary"] == "Installation completed"
            if name == "base":
                args["software"] = "confirm-access"
                subprocess.run(
                    [
                        "ssh",
                        "-F",
                        str(home / vm / "ssh.config"),
                        "-oControlPath=none",
                        "-oControlMaster=no",
                        "lima-" + vm,
                        "sudo -n true",
                    ],
                    check=True,
                )
                assert (
                    json.loads(guest("args=" + repr(args) + "\n" + script + "\nprint(json.dumps(setup()))"))[
                        "summary"
                    ]
                    == "Access confirmed"
                )
        print(name, phase, "OK", flush=True)


def services():
    print(
        guest(
            Path("actions/remote/addons.py").read_text()
            + """
Path("/var/lib/harbor/jobs").mkdir(mode=0o700,parents=True,exist_ok=True)
for name in ("mailpit","meilisearch"):
    for n in (1,2):
        token=str(n)*32
        owner="site"+str(n)
        spec=dict(owner=owner,domain=owner+".test",mailpit=True,meilisearch=True)
        meta=Path("/var/lib/harbor/projects")/token
        meta.mkdir(mode=0o700,parents=True,exist_ok=True)
        private_file(meta/"plan.json",json.dumps(spec))
        env=install_service(meta,owner,name)
        assert env==install_service(meta,owner,name)
        for action in ("stop","start","restart","status"):
            status=service_action(dict(name=name,owner=owner,token=token,domain=spec["domain"],action=action))
            assert status["state"]==("inactive" if action=="stop" else "active")
        if name=="mailpit":
            assert service_action(dict(name=name,owner=owner,token=token,domain=spec["domain"],action="clear"))["count"]==0
        print(name,owner,status["state"])
    one,two=[Path("/var/lib/harbor/projects")/(str(i)*32) for i in (1,2)]
    a,b=[json.loads((folder/(name+".json")).read_text()) for folder in (one,two)]
    assert {a["port"],a["smtp"]}.isdisjoint({b["port"],b["smtp"]})
    assert a["key"]!=b["key"] and a["smtpKey"]!=b["smtpKey"]
    try:
        if name=="mailpit":
            api(dict(a,key=b["key"]),"/api/v1/messages")
        else:
            api(dict(a,app=(two/"application.key").read_text()),"/indexes",app=True)
    except urllib.error.HTTPError as error:
        assert error.code in (401,403)
    else:
        raise AssertionError("Accepted credentials from a different site")
    print(name,"rejects credentials from a different website")
"""
        )
    )


def website():
    def source(*files):
        return "\n".join(Path(file).read_text() for file in files)

    setup = source(
        "actions/remote/nginx.py",
        "actions/remote/mysql.py",
        "actions/remote/addons.py",
        "actions/remote/provision.py",
    )
    runner = source(
        "actions/remote/nginx.py",
        "actions/remote/ownership.py",
        "ops/retention.py",
        "actions/remote/release.py",
    )
    delete = source("actions/remote/nginx.py", "actions/remote/delete.py")
    print(
        guest(
            "setup,runner,delete,addons=" + repr((setup, runner, delete, source("actions/remote/addons.py"))) + "\n" + source("scripts/site-fixture.py")
        )
    )


for step in sys.argv[1:]:
    if step == "occupied":
        script = Path("actions/remote/software.py").read_text().split("\ntry:\n    print(json.dumps(setup()))")[0]
        print(guest(script + """
try:
    fresh()
except ValueError:
    print("Occupied server blocked")
else:
    raise AssertionError("Expected existing workloads")
"""))
        continue
    if step == "website":
        website()
        continue
    if step == "services":
        services()
    else:
        software(step)
