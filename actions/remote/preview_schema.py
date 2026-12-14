import os, pwd, subprocess, tempfile
from pathlib import Path

p = args["project"]
check_schema(pwd.getpwuid(os.getuid()).pw_name==p["owner"] and os.getuid()!=0)
env = dict(os.environ,GIT_TERMINAL_PROMPT="0",GIT_SSH_COMMAND="ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no")
env.update(git_environment(p))
with tempfile.TemporaryDirectory() as repo:
    def git(*cmd,cwd=repo):
        return subprocess.check_output(["git","-c","credential.helper=",*cmd],cwd=cwd,env=env,stderr=subprocess.DEVNULL,timeout=60,text=True).strip()
    try:
        live=(Path(p["root"])/"current").resolve(strict=True)
        valid=str(live)==p["settings"]["current"] and git("rev-parse","HEAD",cwd=live)==args["old"]
    except (OSError,subprocess.SubprocessError):
        valid=False
    if not valid:
        print(json.dumps({"blockers":[{"code":"live_revision"}]}))
    else:
        git("clone","--bare","--single-branch","--branch",p["branch"],"--",p["repo"],repo)
        if git("rev-parse","HEAD")!=args["new"]:
            print(json.dumps({"blockers":[{"code":"branch_changed"}]}))
        else:
            try:
                result={"manifest":migration_manifest(git,args["old"],args["new"])}
            except LegacyHistoryError:
                result={"blockers":[{"code":"legacy_history"}]}
            except ValueError:
                try:
                    result={"blockers":migration_blockers(git,args["old"],args["new"])}
                except ValueError:
                    result={"blockers":[{"code":"migration_tree"}]}
            print(json.dumps(result))
