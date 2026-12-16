#!/bin/bash
# Keep Git, DNS and ACME entirely inside the disposable secondary machine.
set -euo pipefail
[[ ${HARBOR_MODE:-} == lab && "$LIMA_HOME" == /tmp/harbor-check.*/vms ]]
vm=harbor-lab-secondary
if [[ ${1:-} == lifecycle ]]; then vm=harbor-bootstrap; fi
[[ $(limactl shell "$vm" -- hostname) == "lima-$vm" ]]
limactl shell "$vm" -- sudo bash -se -- "$vm" <<'VM'
set -eu
DEBIAN_FRONTEND=noninteractive apt-get install -y pebble certbot python3-certbot-nginx
cd /root
echo '127.0.0.1 provision.test git.example.test' >> /etc/hosts
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1' -keyout pebble.key -out /usr/local/share/ca-certificates/pebble.crt 2>/dev/null
cat > pebble.json <<'JSON'
{"pebble":{"listenAddress":"127.0.0.1:14000","managementListenAddress":"127.0.0.1:15000","certificate":"/usr/local/share/ca-certificates/pebble.crt","privateKey":"/root/pebble.key","httpPort":80,"tlsPort":443}}
JSON
systemd-run --unit=harbor-lab-ca --setenv=PEBBLE_VA_NOSLEEP=1 --setenv=PEBBLE_WFE_NONCEREJECT=0 /usr/bin/pebble -config /root/pebble.json
python3 - <<'PYTHON'
import ssl,time,urllib.request
ctx=ssl.create_default_context(cafile="/usr/local/share/ca-certificates/pebble.crt")
for i in range(10):
    try:
        pem=urllib.request.urlopen("https://127.0.0.1:15000/roots/0",context=ctx,timeout=3).read()
        break
    except OSError:
        if i==9: raise
        time.sleep(0.5)
open("/usr/local/share/ca-certificates/fixture-root.crt","wb").write(pem)
PYTHON
update-ca-certificates
cat > /etc/letsencrypt/cli.ini <<'CONF'
server = https://127.0.0.1:14000/dir
agree-tos = true
register-unsafely-without-email = true
CONF
certbot show_account --server https://127.0.0.1:14000/dir >/dev/null 2>&1 || certbot register --non-interactive --server https://127.0.0.1:14000/dir
mkdir -p /etc/harbor /var/lib/harbor-status
echo '{"provision.test":["provision.test"]}' > /etc/harbor/renewals.json
echo '{}' > /var/lib/harbor-status/tls-provision.test.json
git init -b main -q /srv/provision-origin
cd /srv/provision-origin
if [[ $1 == harbor-bootstrap ]]; then
    cp -r /opt/larafixture/. .
    printf 'version: 1\nenvironment: development\nworkers: 1\nscheduler: true\nmailpit: true\nnode: 22\n' > harbor.yaml
    echo first > version.txt
else
    echo 'Harbor provisioned' > index.html
fi
git add .
git -c user.email=lab@example.test -c user.name=Lab commit -qm initial
git bundle create /tmp/fixture.bundle main
useradd -m -s /bin/bash git
git clone --bare . /home/git/site.git
chown -R git:git /home/git/site.git
install -d -o git -g git -m 700 /home/git/.ssh
VM
limactl shell "$vm" -- cat /tmp/fixture.bundle > "$HARBOR_DATA_DIR/fixture.bundle"
limactl shell "$vm" -- cat /etc/ssh/ssh_host_ed25519_key.pub | awk '{print "git.example.test " $1 " " $2}' >> "$HARBOR_DATA_DIR/known_hosts"
