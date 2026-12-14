"""One private SSH connection. Only this process holds the sudo timestamp."""
import base64
import json
import os
import pwd
import subprocess
import sys

def send(**fields):
    print(json.dumps(fields), flush=True)

def validate():
    secret = bytearray(sys.stdin.buffer.readline(1026))
    try:
        if not secret.endswith(b"\n") or len(secret) > 1025:
            return False
        return subprocess.run(["/usr/bin/sudo", "-S", "-v"], input=secret,
                              capture_output=True, timeout=30).returncode == 0
    finally:
        secret[:] = b"\0" * len(secret)

loader = """
import base64, builtins, getpass, json, sys, os
def ask(prompt='',hidden=False):
    print('\\x1d'+json.dumps([prompt,hidden]),flush=True)
    line=sys.stdin.buffer.readline()
    if not line:
        raise EOFError()
    return base64.b64decode(line).decode()
builtins.input=ask
getpass.getpass=lambda prompt: ask(prompt,True)
exec(compile(base64.b64decode(sys.stdin.buffer.readline()),'<harbor>','exec'))
"""

helper = ["/usr/bin/sudo", "-n", "--", "/usr/bin/python3", "-IBu", "-c", loader]

def verify_helper():
    # Use the same interpreter, sudo timestamp and loader as reviewed tasks.
    probe = base64.b64encode(b"import os; print(os.geteuid())") + b"\n"
    check = subprocess.run(helper, cwd="/", input=probe, capture_output=True, timeout=5)
    return check.returncode == 0 and check.stdout.strip() == b"0"

def run(program):
    if subprocess.run(["/usr/bin/sudo","-n","/usr/bin/true"], capture_output=True,timeout=10).returncode:
        send(state="expired")
        return False
    with subprocess.Popen(helper,
                          cwd="/", stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          stderr=subprocess.DEVNULL) as job:
        job.stdin.write(program)
        job.stdin.flush()
        for line in job.stdout:
            if line.startswith(b"\x1d"):
                question, hidden = json.loads(line[1:])
                send(prompt=question,hidden=hidden)
                reply=sys.stdin.buffer.readline(8192)
                if not reply.endswith(b"\n"):
                    job.stdin.close()
                    return False
                job.stdin.write(reply)
                job.stdin.flush()
            else:
                send(output=base64.b64encode(line).decode())
        send(state="ok" if job.wait()==0 else "failed")
    return True

send(user=pwd.getpwuid(os.getuid()).pw_name)
try:
    if validate() and verify_helper():
        send(state="ready")
        while True:
            data=sys.stdin.buffer.readline(16*1024*1024)
            if not data.endswith(b"\n") or not run(data):
                break
    else:
        send(state="denied")
finally:
    subprocess.run(["/usr/bin/sudo","-k"],capture_output=True,timeout=5)
