#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${LIMA_HOME:?dedicated Lima directory required}"
[[ ${HARBOR_MODE:-} == lab && "$HARBOR_DATA_DIR" == "$(dirname "$LIMA_HOME")/profile" ]]
vm() { limactl shell harbor-lab-primary -- "$@"; }
[[ "$(vm hostname)" == lima-harbor-lab-primary ]]
vm sudo bash -se <<'VM'
set -eu
if ! id harborfixture >/dev/null 2>&1; then
    useradd -m harborfixture
    cd /home/harborfixture
    mkdir -p demo/releases/one
    ln -s releases/one demo/current
    chown -R harborfixture:harborfixture demo
fi
cd /home/harborfixture/demo
sudo -u harborfixture sh -c 'cat >releases/one/artisan' <<'PHP'
<?php
if (in_array('--queue=broken', $argv)) exit(2);
if ($argv[1] === "queue:work") sleep(600);
PHP
test -x /usr/bin/php8.5
VM
entry=$(printf /home/harborfixture/demo | shasum -a 256 | cut -c1-12)
program="harbor-$entry-check"
run_task() {
  local kind=$1
  shift
  local code
  code="$(cat ops/admin.py)
admin('$kind','harborfixture','demo.test','/home/harborfixture/demo','8.5')"
  printf '%s\n' "$@" APPLY | vm sudo python3 -IB -c "$code"
}
run_task schedule check save 11
run_task schedule check disable
vm sudo grep -q '^# paused ' "/etc/cron.d/$program"
run_task schedule check enable
run_task schedule check remove
vm sudo test ! -e "/etc/cron.d/$program"
run_task worker check save 1 default
run_task process "$program" restart
run_task process "$program" stop
run_task process "$program" start
if run_task worker check save 1 broken; then
    echo "Expected failed worker activation" >&2
    exit 1
fi
sleep 3
vm sudo grep -q -- '--queue=default' "/etc/supervisor/conf.d/$program.conf"
vm sudo supervisorctl status "$program:*" | grep RUNNING
echo "PASS: failed worker edit restored the prior running process"
run_task worker check save 2 changed
run_task worker check remove
vm sudo test ! -e "/etc/supervisor/conf.d/$program.conf"
