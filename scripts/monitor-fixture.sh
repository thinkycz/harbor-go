#!/bin/bash
set -euo pipefail
[[ ${HARBOR_MODE:-} == lab && "$LIMA_HOME" == /tmp/harbor-check.*/vms ]]
case "$1" in harbor-lab-recovery|harbor-debian|harbor-bootstrap) ;; *) exit 2 ;; esac
[[ $(limactl shell "$1" -- hostname) == "lima-$1" ]]
COPYFILE_DISABLE=1 tar -cf - -C ops continuity.py -C ../scripts check-monitor.py |
    limactl shell "$1" -- bash -ec 'dir=$(mktemp -d); cd "$dir"; tar xf -; python3 -B check-monitor.py'
