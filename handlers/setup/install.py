import os, re, shutil, subprocess
packages = {"git":"git","nginx":"nginx","supervisorctl":"supervisor","certbot":"certbot","crontab":"cron"}
env = dict(PATH="/usr/sbin:/usr/bin:/sbin:/bin",LC_ALL="C",DEBIAN_FRONTEND="noninteractive")
if not re.search(r'^ID="?(debian|ubuntu)"?$',open("/etc/os-release").read(),re.M) or shutil.which(tool,path=env["PATH"]):
    raise ValueError()
args = ["/usr/bin/apt-get","--no-remove","--no-upgrade","--no-install-recommends"]
def planned():
    text = subprocess.check_output(args+["-s","install",packages[tool]],text=True,env=env,stderr=subprocess.DEVNULL,timeout=40)
    additions = re.findall(r"^Inst ([^ ]+) \(",text,re.M)
    if not additions or packages[tool] not in additions or len(additions)>100 or re.search(r"^(Remv |Inst [^ ]+ \[)",text,re.M):
        raise ValueError()
    return sorted(additions)
items = planned()
if input(" ".join(items))=="install":
    if items != planned():
        raise ValueError()
    subprocess.run(args+["-y","install",*items],env=env,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True,timeout=600)
    if not shutil.which(tool,path=env["PATH"]):
        raise ValueError()
