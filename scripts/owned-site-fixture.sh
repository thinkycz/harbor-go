#!/bin/bash
# Build the ownership receipts and a managed service in a mount-free guest.
set -euo pipefail
[[ ${HARBOR_MODE:-} == lab && "$LIMA_HOME" == /tmp/harbor-check.*/vms ]]
vm=harbor-lab-secondary
[[ $(limactl shell "$vm" -- hostname) == lima-harbor-lab-secondary ]]
limactl shell "$vm" -- sudo bash -se <<'VM'
set -eu
token=1234567890abcdef1234567890abcdef
meta=/var/lib/harbor/projects/$token
root=/srv/harborfixture
site=/etc/nginx/sites-available/owned.test
test ! -e "$meta/retired"
id harborfixture >/dev/null 2>&1 || useradd -m harborfixture
install -d -m 700 "$meta" /var/lib/harbor/jobs
install -d -o harborfixture -g harborfixture "$root" "$root/releases" "$root/releases/harbor-$token"
echo fixture > "$root/releases/harbor-$token/index.html"
ln -sfn "releases/harbor-$token" "$root/current"
printf '%s' "$(id -u harborfixture)" > "$meta/account"
echo '{"domain":"owned.test","owner":"harborfixture","root":"/srv/harborfixture","kind":"Static site","mailpit":true,"database":false,"tls":false,"scheduler":false,"workers":0}' > "$meta/plan.json"
echo 'server { listen 80; server_name owned.test; root /srv/harborfixture/current; }' > "$site"
ln -sfn "$site" /etc/nginx/sites-enabled/owned.test
printf '%s' "$(sha256sum "$site" | cut -d' ' -f1)" > "$meta/site.sha256"
nginx -t
systemctl reload nginx
VM
{
    cat actions/remote/addons.py
    echo
    echo 'install_service(Path("/var/lib/harbor/projects/1234567890abcdef1234567890abcdef"), "harborfixture", "mailpit")'
} | limactl shell "$vm" -- sudo python3 -IB -
