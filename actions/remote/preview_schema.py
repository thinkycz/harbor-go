import os, pwd, subprocess, tempfile
from pathlib import Path

p = args["project"]
check_schema(pwd.getpwuid(os.getuid()).pw_name==p["owner"] and os.getuid()!=0)
env = dict(os.environ,GIT_TERMINAL_PROMPT="0",GIT_SSH_COMMAND="ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UpdateHostKeys=no")
env.update(git_environment(p))
with tempfile.TemporaryDirectory() as repo:
    def git(*cmd,cwd=repo):
        return subprocess.check_output(["git","-c","credential.helper=",*cmd],cwd=cwd,env=env,stderr=subprocess.DEVNULL,timeout=60,text=True).strip()
    live=(Path(p["root"])/"current").resolve(strict=True)
    check_schema(str(live)==p["settings"]["current"] and git("rev-parse","HEAD",cwd=live)==args["old"])
    git("clone","--bare","--single-branch","--branch",p["branch"],"--",p["repo"],repo)
    check_schema(git("rev-parse","HEAD")==args["new"])
    print(json.dumps({"manifest":migration_manifest(git,args["old"],args["new"])}))
