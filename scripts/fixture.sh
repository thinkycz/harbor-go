#!/bin/bash
set -euo pipefail
: "${LIMA_HOME:?dedicated Lima directory required}"
[[ ${HARBOR_MODE:-} == lab && "$HARBOR_DATA_DIR" == "$(dirname "$LIMA_HOME")/profile" ]]
for role in primary secondary recovery; do
    limactl shell "harbor-lab-$role" -- sudo env DEBIAN_FRONTEND=noninteractive bash -ec 'apt-get update -qq && apt-get install -y nginx supervisor cron git curl'
done
limactl shell harbor-lab-primary -- bash -se <<'VM'
set -eu
root=/srv/harbor-lab
if test -e "$root"; then
    test -f "$root/fixture-v1"
    exit
fi
sudo install -d -o "$(id -un)" -g "$(id -gn)" -m 755 "$root"
cd "$root"
mkdir -p releases
git init -b main source
cd source
echo original >index.html
git add index.html
git -c user.email=lab@example.test -c user.name=Lab commit -m initial
git clone . ../releases/initial
echo candidate >index.html
git -c user.email=lab@example.test -c user.name=Lab commit -am candidate
cd ..
ln -s releases/initial current
sudo tee /etc/nginx/sites-available/app.test >/dev/null <<'NGINX'
server {
    listen 80;
    server_name app.test;
    root /srv/harbor-lab/current;
    location ~ /\. { deny all; }
}
NGINX
sudo ln -s /etc/nginx/sites-available/app.test /etc/nginx/sites-enabled/app.test
sudo nginx -t
sudo systemctl reload nginx
sleep 1
curl -fsS -H 'Host: app.test' http://127.0.0.1/ | grep -Fx original
touch fixture-v1
VM
