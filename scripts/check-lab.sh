#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${LIMA_HOME:?Use the dedicated lab vms directory}"
[[ ${HARBOR_MODE:-} == lab && "$HARBOR_DATA_DIR" == "$(dirname "$LIMA_HOME")/profile" ]]
python3 scripts/lab.py
bash scripts/fixture.sh
ssh -F "$LIMA_HOME/harbor-lab-primary/ssh.config" -o ControlPath=none -o ControlMaster=no \
    -o ExitOnForwardFailure=yes -N -L 127.0.0.1:18081:127.0.0.1:80 lima-harbor-lab-primary &
tunnel=$!
trap 'kill "$tunnel" 2>/dev/null || true' EXIT
sleep 1
kill -0 "$tunnel"
HARBOR_LAB_TEST=1 go test -count=1 ./...
HARBOR_AGENT_LAB=1 go test -count=1 -run TestDisposableAgentRelease -v .
