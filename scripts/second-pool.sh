#!/bin/bash
# Inject an older FPM pool into the disposable Debian 13 guest. No changes to the host apt sources.
set -euo pipefail
[[ "${HARBOR_MODE:-}" == lab && "$LIMA_HOME" == /tmp/harbor-check.*/vms ]]
case "$1" in prepare|verify) ;; *) exit 2 ;; esac
limactl shell harbor-debian -- sudo bash -se -- "$1" <<'GUEST'
set -eu
test "$(hostname)" = lima-harbor-debian
test "$(cut -d. -f1 /etc/debian_version)" = 13
dir=/opt/harbor-lab-php
if [ "$1" = prepare ]; then
    test ! -e "$dir"
    apt-get --no-install-recommends --no-upgrade install -y libargon2-1 libsodium23 libxml2 libedit2 libapparmor1
    mkdir -p "$dir/lists/partial"
    install -d -o _apt -m 755 "$dir/downloads"
    cd "$dir"
    echo 'deb [signed-by=/usr/share/keyrings/debian-archive-keyring.gpg] https://deb.debian.org/debian bookworm main' > bookworm.list
    opts=(-o Dir::Etc::sourcelist="$dir/bookworm.list" -o Dir::Etc::sourceparts=- -o Dir::State::lists="$dir/lists")
    apt-get "${opts[@]}" update --error-on=any
    cd "$dir/downloads"
    apt-get "${opts[@]}" download php8.2-cli php8.2-fpm
    for package in php8.2-*.deb; do dpkg-deb -x "$package" "$dir"; done
    cd "$dir"
    "$dir/usr/bin/php8.2" -n -v
    mkdir -p /run/php
    cat > pool.conf <<'POOL'
[global]
error_log=/opt/harbor-lab-php/error.log
[fixture]
user=www-data
group=www-data
listen=/run/php/php8.2-fpm.sock
pm=static
pm.max_children=1
POOL
    systemd-run --unit=harbor-lab-php82 "$dir/usr/sbin/php-fpm8.2" -n -F -y "$dir/pool.conf"
    for i in {1..20}; do test -S /run/php/php8.2-fpm.sock && break; sleep 1; done
    test -S /run/php/php8.2-fpm.sock
    systemctl show -p MainPID --value harbor-lab-php82 > "$dir/pid"
else
    test -S /run/php/php8.2-fpm.sock
    test -S /run/php/php8.4-fpm.sock
    systemctl is-active --quiet harbor-lab-php82
    systemctl is-active --quiet php8.4-fpm
    test "$(systemctl show -p MainPID --value harbor-lab-php82)" = "$(cat "$dir/pid")"
    echo 'Original PHP 8.2 pool and new PHP 8.4 pool both active with distinct sockets'
fi
GUEST
