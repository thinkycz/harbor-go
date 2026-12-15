#!/bin/bash
# Disposable pinned application fixture. No host files, credentials or ports are shared.
set -euo pipefail
cd "$(dirname "$0")/.."
export HARBOR_INVOICE_CAPTURE="${HARBOR_INVOICE_CAPTURE:-1}"
export HARBOR_INVOICE_LAB="${1:?Pass the absolute path to the EasyInvoice checkout}"
test "$(git -C "$HARBOR_INVOICE_LAB" rev-parse main)" = 8dca1305de4e634039d75b4a1185a0c5327ba33b
test "$(uname -sm)" = "Darwin arm64"
export LIMA_HOME
LIMA_HOME=$(mktemp -d /tmp/harbor-invoice.XXXXXXXX)
cleanup(){
    limactl stop -f harbor-invoice && limactl delete harbor-invoice && rm -rf -- "$LIMA_HOME"
}
trap cleanup EXIT
limactl start -y --name harbor-invoice --mount-none --containerd=none --cpus=3 --memory=3 --disk=12 \
  --set='.ssh.overVsock = false | .portForwards = [{"guestPortRange":[1,65535],"ignore":true}]' template:ubuntu-24.04
git -C "$HARBOR_INVOICE_LAB" bundle create - main | limactl shell harbor-invoice -- sh -ec 'cat > /tmp/invoice.bundle; git clone --bare /tmp/invoice.bundle /tmp/invoice.git'
limactl shell harbor-invoice -- sudo bash -ec 'export DEBIAN_FRONTEND=noninteractive; apt-get update -qq; apt-get install -y software-properties-common; add-apt-repository -y ppa:ondrej/php; apt-get install -y --no-install-recommends php8.5-{cli,fpm,mbstring,xml,curl,mysql,zip,gd,redis,intl,bcmath} composer nginx mysql-server redis-server cron git unzip curl openssl; apt-get clean'
{ sed '/^try:$/,$d' actions/remote/software.py; echo 'node_install("22","arm64",nodes["22"][1])'; } | limactl shell harbor-invoice -- sudo python3 -IB -
limactl shell harbor-invoice -- sudo bash -se <<'VM'
test "$(hostname)" = lima-harbor-invoice
echo '127.0.0.1 invoice.test' >> /etc/hosts
mkdir -p /mnt/mirror
mount -t tmpfs -o mode=1777 tmpfs /mnt/mirror
touch /mnt/mirror/.easyinvoice-backup-volume
openssl req -x509 -newkey rsa:2048 -nodes -days 90 -subj /CN=invoice.test -addext subjectAltName=DNS:invoice.test -keyout /etc/ssl/private/test.key -out /usr/local/share/ca-certificates/test.crt 2>/dev/null
update-ca-certificates >/dev/null
# Simulate certificate issuance entirely inside the VM.
cat >/usr/local/bin/certbot <<'CERT'
#!/bin/bash
set -e
if [[ "$1" == renew ]]; then [[ "$*" == *--dry-run* ]]; exit; fi
mkdir -p /etc/letsencrypt/live/invoice.test /etc/letsencrypt/renewal
cp /usr/local/share/ca-certificates/test.crt /etc/letsencrypt/live/invoice.test/cert.pem
touch /etc/letsencrypt/renewal/invoice.test.conf
sed -i '/listen 80;/a listen 443 ssl;\nssl_certificate /usr/local/share/ca-certificates/test.crt;\nssl_certificate_key /etc/ssl/private/test.key;' /etc/nginx/sites-available/invoice.test
nginx -t
systemctl reload nginx
CERT
chmod 755 /usr/local/bin/certbot
printf '[Service]\nType=oneshot\nExecStart=/bin/true\n' > /etc/systemd/system/certbot.service
printf '[Timer]\nOnCalendar=daily\nUnit=certbot.service\n[Install]\nWantedBy=timers.target\n' > /etc/systemd/system/certbot.timer
systemctl enable --now certbot.timer
VM
go test ./actions -count=1 -timeout=20m -run '^TestDisposableProductionRelease$' -v
