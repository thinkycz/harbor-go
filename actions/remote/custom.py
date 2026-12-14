"""Run one approved command with no interactive input and bounded output."""
import json
import os
import pwd
import selectors
import signal
import subprocess
import time

if pwd.getpwuid(os.geteuid()).pw_name != args["user"]:
    raise RuntimeError("Identity changed")
if not args["elevated"] and os.geteuid() == 0:
    raise RuntimeError("Administrator approval required")
command = ["/bin/sh", "-c", args["command"]]
if not args["elevated"]:
    command = ["/usr/bin/setpriv", "--no-new-privs", "--", *command]
end = time.monotonic() + args["timeout"]
output = bytearray()
truncated = False
expired = False
with subprocess.Popen(command, cwd=args["directory"], stdin=subprocess.DEVNULL,
                      stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True,
                      env={"PATH":"/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
                           "HOME":pwd.getpwuid(os.geteuid()).pw_dir, "LANG":"C.UTF-8"}) as job:
    try:
        with selectors.DefaultSelector() as selector:
            selector.register(job.stdout, selectors.EVENT_READ)
            while True:
                left = end - time.monotonic()
                if left <= 0 or not selector.select(left):
                    raise subprocess.TimeoutExpired(command, args["timeout"])
                chunk = os.read(job.stdout.fileno(), 8192)
                if not chunk:
                    break
                room = 8192 - len(output)
                output.extend(chunk[:room])
                truncated |= len(chunk) > room
        job.wait(timeout=max(0, end-time.monotonic()))
    except subprocess.TimeoutExpired:
        expired = True
        try:
            os.killpg(job.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
print(json.dumps(dict(output=output.decode(errors="replace"), truncated=truncated,
                      exitCode=job.returncode, timedOut=expired)))
