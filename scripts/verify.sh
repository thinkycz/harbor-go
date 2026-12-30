#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
profile=$(mktemp -d /tmp/harbor-check.XXXXXXXX)
trap 'rm -rf -- "$profile"' EXIT
export HARBOR_DATA_DIR="$profile/profile" HARBOR_MODE=lab HARBOR_SIGN_IDENTITY=-
unset HARBOR_SSH_CONFIG HARBOR_FRESH_VM HARBOR_AGENT_LAB HARBOR_SETUP_LAB HARBOR_LAB_TEST HARBOR_TEST_RESTORE HARBOR_SMOKE_SERVER
for script in scripts/*.sh services/fresh.sh; do bash -n "$script"; done
python3 -B - <<'PY'
from pathlib import Path
import ast
for root in ('ops','services','scripts','actions/remote'):
    for path in Path(root).rglob('*.py'):
        ast.parse(path.read_bytes(), str(path))
PY
go test -count=1 ./...
go vet ./...
npm run types:check
npm run check
node scripts/check-domain-groups.mjs
python3 -B -m unittest discover -s ops -p 'test_*.py'
python3 -B -m unittest discover -s services -p 'test_*.py'
bash scripts/test-local-signing.sh
bash scripts/desktop.sh
"dist/Harbor Dev.app/Contents/MacOS/HarborDev" --smoke-test
python3 -B scripts/check-mcp-reconnect.py "dist/Harbor Dev.app/Contents/Resources/harbor-dev"
