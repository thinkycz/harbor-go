"""Fixed operations for a reviewed installation, invoked through interactive sudo."""
import os
import subprocess
import sys

os.environ.clear()
os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C", HOME="/root")
actions = {
    "nginx-test": [["/usr/sbin/nginx", "-t"]],
    "nginx-reload": [["/usr/sbin/nginx", "-t"], ["/usr/bin/systemctl", "reload", "nginx"]],
    "monitor": [["/usr/bin/systemctl", "start", "harbor-monitor.service"]],
    "renewal-check": [["/usr/bin/systemctl", "is-active", "certbot.timer"]],
}
if os.geteuid() or len(sys.argv) != 2 or sys.argv[1] not in actions:
    raise SystemExit("Unsupported control operation")
for argv in actions[sys.argv[1]]:
    subprocess.run(argv, check=True, timeout=260)
