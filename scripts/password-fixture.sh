#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${LIMA_HOME:?dedicated Lima directory required}"
[[ ${HARBOR_MODE:-} == lab && "$HARBOR_DATA_DIR" == "$(dirname "$LIMA_HOME")/profile" ]]
vm() { limactl shell harbor-lab-secondary -- "$@"; }
[[ "$(vm hostname)" == lima-harbor-lab-secondary ]]
vm sudo bash -se <<'VM'
set -eu
if ! id harborprompt >/dev/null 2>&1; then
    useradd -m -G sudo harborprompt
    install -m 700 -d -o harborprompt -g harborprompt /home/harborprompt/.ssh
    install -m 600 -o harborprompt -g harborprompt "/home/$(id -nu "$SUDO_UID").guest/.ssh/authorized_keys" /home/harborprompt/.ssh/authorized_keys
    umask 077
    openssl rand -hex 21 >/root/test-secret
    echo "harborprompt:$(cat /root/test-secret)"|chpasswd
fi
VM
umask 077
export HARBOR_SESSION_TEST="$(mktemp "$HARBOR_DATA_DIR/test.XXXXXX")"
trap 'rm -f "$HARBOR_SESSION_TEST"' EXIT
vm sudo cat /root/test-secret >"$HARBOR_SESSION_TEST"
python3 - <<'PY'
import os,json,pathlib
base=pathlib.Path(os.environ['HARBOR_DATA_DIR'])
registry=base/'lab.json'
data=json.loads(registry.read_text())
data['harbor-lab-password']=dict(data['harbor-lab-secondary'],user='harborprompt')
registry.write_text(json.dumps(data))
known=base/'known_hosts'
lines=known.read_text().splitlines()
known.write_text('\n'.join(dict.fromkeys(lines+[l.replace('harbor-lab-secondary ','harbor-lab-password ') for l in lines if l.startswith('harbor-lab-secondary ')]))+'\n')
PY
if [[ ${HARBOR_CATALOG_TEST:-0} == 1 ]]; then
    go test -count=1 -run TestUbuntuInventorySession -v ./tests/feature
fi
go test -count=1 -run TestUbuntuAuthentication -v ./services
[[ "$LIMA_HOME" == /tmp/harbor-check.*/vms && "$(vm hostname)" == lima-harbor-lab-secondary ]]
vm sudo bash -se <<'VM'
set -eu
umask 077
cert=/usr/local/share/ca-certificates/harbor-loopback.crt
openssl req -x509 -nodes -days 90 -newkey rsa:2048 -subj /CN=localhost -addext subjectAltName=DNS:localhost -keyout /etc/nginx/loopback.key -out "$cert" 2>/dev/null
chmod 644 "$cert"
update-ca-certificates >/dev/null
cat >/etc/nginx/conf.d/harbor-loopback.conf <<'SITE'
server {
  listen 127.0.0.1:443 ssl;
  server_name localhost;
  ssl_certificate /usr/local/share/ca-certificates/harbor-loopback.crt;
  ssl_certificate_key /etc/nginx/loopback.key;
  location = /account { return 302 /; }
  location / { return 200 "fixture"; }
}
SITE
nginx -t
systemctl reload nginx
VM
before=$(vm systemctl show nginx -p InvocationID --value)
python3 scripts/desktop-session-test.py
vm systemctl is-active --quiet nginx
[[ -n "$before" && "$before" != "$(vm systemctl show nginx -p InvocationID --value)" ]]
vm sudo bash -se <<'VM'
set -eu
if ! id git >/dev/null 2>&1; then
    useradd -m -s /bin/bash -c HarborFixture git
    install -d -m 700 -o git -g git /home/git/.ssh
    install -m 600 -o git -g git /dev/null /home/git/.ssh/authorized_keys
    runuser -u git -- bash -ec '
        cd /home/git
        git init -q -b main source
        echo website-fixture >source/index.html
        git -C source add index.html
        git -C source -c user.email=lab@example.test -c user.name=Lab commit -qm initial
        git clone -q --bare source demo/site.git'
fi
[[ "$(getent passwd git | cut -d: -f5)" == HarborFixture ]]
VM
go test -count=1 -run 'TestUbuntuWebsiteSession|TestSessionIsReadOnly' -v ./tests/feature
server=$(sqlite3 "$HARBOR_DATA_DIR/harbor.sqlite" "SELECT id FROM servers WHERE host='harbor-lab-password' AND name='Password fixture'")
[[ "$server" =~ ^[0-9]+$ ]]
HARBOR_SMOKE_SERVER="$server" "dist/Harbor Dev.app/Contents/MacOS/HarborDev" --smoke-test
HARBOR_SMOKE_SERVER="$server" "dist/Harbor Dev.app/Contents/MacOS/HarborDev" --smoke-test --check-diagnostics
HARBOR_SMOKE_SERVER="$server" "dist/Harbor Dev.app/Contents/MacOS/HarborDev" --smoke-test --check-website
