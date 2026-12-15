set -eu
export PATH=/usr/sbin:/usr/bin:/sbin:/bin LC_ALL=C DEBIAN_FRONTEND=noninteractive
. /etc/os-release
arch=$(dpkg --print-architecture)
case "$ID:$VERSION_ID" in ubuntu:22.04|ubuntu:24.04|debian:12|debian:13) ;; ubuntu:26.04) if [ "$1" != software ]; then echo unsupported; exit 0; fi;; *) echo unsupported; exit 0;; esac
case "$arch" in amd64|arm64) ;; *) echo architecture; exit 0;; esac
port=$(printf '%s\n' "$SSH_CONNECTION" | awk '{print $4}')
case "$port" in ''|*[!0-9]*) exit 1;; esac
if [ "$1" = probe ] || [ "$1" = software ]; then
 if [ "$1" = software ] && { [ "$(id -u)" = 0 ] || [ ! -x /usr/bin/python3 ]; }; then echo needadmin; exit 0; fi
 if [ "$(id -u)" = 0 ] || [ ! -x /usr/bin/python3 ]; then
  for x in /var/www/* /srv/* /home/*/public_html /home/*/apps /etc/nginx/sites-enabled/* /etc/nginx/conf.d/*.conf /var/lib/mysql /var/lib/postgresql /var/lib/docker /var/lib/containers /etc/apache2 /etc/kubernetes /var/lib/harbor/projects; do
   if [ -e "$x" ] || [ -L "$x" ]; then echo occupied; exit 0; fi
  done
 fi
 keys=$(sha256sum /etc/ssh/ssh_host_*_key.pub)
 printf '%s ' "$(printf '%s' "$keys" | sha256sum | cut -d' ' -f1)"
 printf '%s %s %s %s %s %s %s %s\n' "$ID" "$VERSION_ID" "$arch" "$(id -un)" "$port" "$(cat /proc/sys/kernel/random/boot_id)" "$(df -Pk / | awk 'END{print $4}')" "$(awk '/MemTotal/{print $2}' /proc/meminfo)"
 if [ "$(id -u)" != 0 ] && [ ! -x /usr/bin/sudo ]; then echo needroot; exit 0; fi
 if [ -x /usr/bin/python3 ] && [ -x /usr/bin/sudo ] && [ "$(id -u)" != 0 ]; then echo prepared; else echo bootstrap; fi
 exit 0
fi
[ "$(id -u)" = 0 ]
exec 9>/run/harbor-install.lock
flock -n 9
for x in /var/www/* /srv/* /home/*/public_html /home/*/apps /etc/nginx/sites-enabled/* /etc/nginx/conf.d/*.conf /var/lib/mysql /var/lib/postgresql /var/lib/docker /var/lib/containers /etc/apache2 /etc/kubernetes /var/lib/harbor/projects; do
 if [ -e "$x" ] || [ -L "$x" ]; then exit 1; fi
done
if systemctl list-units --type=service --state=running --no-legend |grep -Eq '(docker|podman|containerd|mysql|postgresql|harbor-|nginx|apache2|caddy)'; then exit 1; fi
if [ "$1" = root ]; then
 [ -s /root/.ssh/authorized_keys ]
 if id harboradmin >/dev/null 2>&1; then
  [ -f /var/lib/harbor/bootstrap-user ] && [ "$(id -u harboradmin)" = "$(cat /var/lib/harbor/bootstrap-user)" ] || exit 1
 else
  [ ! -e /home/harboradmin ] && [ ! -L /home/harboradmin ]
 fi
fi
apt-get update -qq </dev/null >/dev/null
apt-get -y --no-remove --no-upgrade install python3 sudo </dev/null >/dev/null
if [ "$1" = root ]; then
 if ! id harboradmin >/dev/null 2>&1; then
  useradd -m -G sudo -s /bin/bash harboradmin
  install -d /var/lib/harbor
  id -u harboradmin > /var/lib/harbor/bootstrap-user
  install -d -m700 -o harboradmin -g harboradmin /home/harboradmin/.ssh
  install -m600 -o harboradmin -g harboradmin /root/.ssh/authorized_keys /home/harboradmin/.ssh/authorized_keys
 fi
 chpasswd
fi
