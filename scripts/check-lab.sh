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
HARBOR_AGENT_LAB=1 go test -count=1 -run 'TestDisposableAgent(Release|Connections)' -v .
bash scripts/owned-site-fixture.sh
HARBOR_AGENT_LAB=1 go test -count=1 -run TestDisposableAgentRetirement -v .
limactl shell harbor-lab-secondary -- sudo grep -Fx fixture /var/lib/harbor/projects/1234567890abcdef1234567890abcdef/retired/files/releases/harbor-1234567890abcdef1234567890abcdef/index.html
bash scripts/acme-fixture.sh
HARBOR_AGENT_LAB=1 go test -count=1 -run TestDisposableAgentProvision -v .
bash scripts/rebuild-fixture.sh
HARBOR_AGENT_LAB=1 go test -count=1 -run TestDisposableSiteFiles -v ./services
HARBOR_AGENT_LAB=1 go test -count=1 -run TestDisposableAgentRebuild -v .
[[ $(limactl shell harbor-lab-secondary -- sudo mysql -NBe "SELECT id FROM legacy.sales") == 17 ]]
[[ $(limactl shell harbor-lab-secondary -- sudo mysql -NBe "SELECT COUNT(*) FROM mysql.user WHERE user LIKE 'hb%ddl' AND account_locked='Y'") == 2 ]]
