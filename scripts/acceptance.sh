#!/bin/bash
# Keep all registry, keys and guest disks under a fresh private directory.
set -euo pipefail
cd "$(dirname "$0")/.."
case "${1:-}" in
    all|app|codex|lifecycle|bootstrap|ubuntu-26.04|ubuntu-22.04|ubuntu-24.04|debian-12|debian-13|amd64) ;;
    *) echo 'Choose app, codex, lifecycle, bootstrap, an Ubuntu or Debian release, amd64 or all.' >&2; exit 2 ;;
esac
[[ $(uname -sm) == 'Darwin arm64' ]]
command -v limactl >/dev/null
umask 077
scratch=$(mktemp -d /tmp/harbor-check.XXXXXXXX)
export LIMA_HOME="$scratch/vms" HARBOR_DATA_DIR="$scratch/profile" HARBOR_MODE=lab HARBOR_SIGN_IDENTITY=-
unset HARBOR_SSH_CONFIG HARBOR_TEST_NESTED HARBOR_SMOKE_SERVER
mkdir "$LIMA_HOME" "$HARBOR_DATA_DIR"
remove_guest() {
    if [[ -d "$LIMA_HOME/$1" ]]; then
        limactl stop -f "$1" || true
        limactl delete "$1"
    fi
}
cleanup() {
    for name in harbor-lab-{primary,secondary,recovery} harbor-bootstrap harbor-debian; do
        remove_guest "$name" || { echo "Inspect isolated lab at $scratch" >&2; return 1; }
    done
    rm -rf -- "$scratch"
}
trap cleanup EXIT
start_guest() {
    limactl start -y --name "$1" --mount-none --containerd=none --cpus=2 --memory="$3" --disk=14 \
        --set='.ssh.overVsock = false | .portForwards = [{"guestPortRange":[1,65535],"ignore":true}]' "template:$2"
    [[ $(limactl shell "$1" -- hostname) == "lima-$1" ]]
}
if [[ $1 == lifecycle ]]; then
    go test -count=1 -run 'TestAutodeploy|TestTrustedCommandWithoutNativeDialogs' .
    lifecycle=1
    set -- ubuntu-24.04
fi
if [[ $1 == ubuntu-26.04 || $1 == all ]]; then
    start_guest harbor-bootstrap ubuntu-26.04 2
    vm=harbor-bootstrap
    [[ $(limactl shell "$vm" -- sh -s probe < services/fresh.sh) == unsupported ]]
    limactl shell "$vm" -- sh -s software < services/fresh.sh | xargs | grep 'ubuntu 26.04 .* prepared$'
    limactl shell "$vm" -- sudo bash -ec 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y redis-server nginx'
    { sed '/^try:$/,$d' actions/remote/software.py; cat scripts/php-solver-fixture.py; cat <<'PHP_TEST'
import socket
assert socket.gethostname() == "lima-harbor-bootstrap"
args = {"software":"php8.5"}
args["digest"] = setup()["digest"]
setup()
run("systemctl", "stop", "php8.5-fpm")
args = {"software":"start-php8.5-fpm"}
args["digest"] = setup()["digest"]
setup()
assert run("systemctl", "is-active", "nginx") == "active"
PHP_TEST
    } | limactl shell "$vm" -- sudo python3 -IB -
    cat actions/remote/production.py scripts/production-fixture.py | limactl shell "$vm" -- sudo python3 -IB -
    remove_guest "$vm"
    if [[ $1 == ubuntu-26.04 ]]; then exit 0; fi
fi
check_release() {
    local vm=harbor-debian node=22 php
    case "$1" in
        ubuntu-22.04) php=8.1 ;;
        ubuntu-24.04) php=8.3; vm=harbor-bootstrap ;;
        debian-12) php=8.2 ;;
        debian-13) php=8.4; node=24 ;;
        *) exit 2 ;;
    esac
    start_guest "$vm" "$1" 2
    export TEST_VM="$vm"
    if [[ $vm == harbor-bootstrap ]]; then
        limactl shell "$vm" -- sh -ec 'sudo install -d -m 700 /root/.ssh; sudo install -m 600 -o root -g root "$HOME"/.ssh/authorized_keys /root/.ssh/authorized_keys'
        if [[ ${lifecycle:-0} == 1 ]]; then
            HARBOR_MODE= HARBOR_LIFECYCLE=1 go test -timeout=25m -count=1 -run '^TestTrustedFreshLifecycle$' -v .
        else
            HARBOR_MODE= HARBOR_FRESH_VM=1 go test -timeout=25m -count=1 -run '^TestDisposableFreshServer$' -v ./tests/feature
        fi
    else
        python3 -B scripts/test-server-setup.py refresh base
    fi
    if [[ ${lifecycle:-0} != 1 ]]; then python3 -B scripts/test-server-setup.py interrupt; fi
    bash scripts/monitor-fixture.sh "$vm"
    if [[ $1 == debian-13 ]]; then bash scripts/second-pool.sh prepare; fi
    if [[ ${lifecycle:-0} != 1 ]]; then python3 -B scripts/test-server-setup.py "php$php" mysql redis "node-$node"; fi
    if [[ $1 == debian-13 ]]; then bash scripts/second-pool.sh verify; fi
    if [[ $vm == harbor-bootstrap && ${lifecycle:-0} != 1 ]]; then bash scripts/laravel-fixture.sh; fi
    python3 -B scripts/test-server-setup.py services website occupied
    limactl stop "$vm"
    limactl start -y "$vm"
    limactl shell "$vm" -- bash -ec 'for unit in nginx mysql redis-server harbor-site{1,2}-{mailpit,meilisearch}; do systemctl is-active "$unit"; done'
    remove_guest "$vm"
}
if [[ $1 == codex || $1 == all ]]; then
    start_guest harbor-bootstrap ubuntu-24.04 2
    HARBOR_MODE= HARBOR_SETUP_LAB=1 go test -timeout=25m -count=1 -run '^TestDisposableAgentSetup$' -v .
    remove_guest harbor-bootstrap
    if [[ $1 == codex ]]; then exit 0; fi
fi
if [[ $1 == bootstrap || $1 == all ]]; then
    start_guest harbor-bootstrap debian-12 2
    limactl shell harbor-bootstrap -- sh -ec 'sudo install -d -m 700 /root/.ssh; sudo install -m 600 -o root -g root "$HOME"/.ssh/authorized_keys /root/.ssh/authorized_keys'
    # Verify a separate root channel before simulating a minimal image in this throwaway VM.
    ssh -F "$LIMA_HOME/harbor-bootstrap/ssh.config" -oControlPath=none -oControlMaster=no -l root lima-harbor-bootstrap sh -se <<'VM'
test "$(hostname)" = lima-harbor-bootstrap
test "$(id -u)" = 0
# This guest loses netplan, cloud-init and its interface naming rules with
# Python. Give the fixture a DHCP lease independent of the interface name.
install -d /etc/systemd/network
printf '%s\n' '[Match]' 'Driver=virtio_net' '[Network]' 'DHCP=ipv4' '[DHCPv4]' 'ClientIdentifier=mac' >/etc/systemd/network/01-lab.network
systemctl enable systemd-networkd
export SUDO_FORCE_REMOVE=yes DEBIAN_FRONTEND=noninteractive
apt-get -o DPkg::Lock::Timeout=180 remove -y python3 python3-minimal sudo
test ! -x /usr/bin/python3
test ! -x /usr/bin/sudo
VM
    HARBOR_MODE= HARBOR_FRESH_VM=1 go test -timeout=25m -count=1 -run '^TestDisposableFreshServer$' -v ./tests/feature
    remove_guest harbor-bootstrap
    if [[ $1 == bootstrap ]]; then exit 0; fi
fi
if [[ $1 == all || $1 == app ]]; then
    bash scripts/desktop.sh
    bash scripts/check-lab.sh
    bash scripts/monitor-fixture.sh harbor-lab-recovery
    # The password tests need a fresh Git identity and their own loopback TLS listener.
    remove_guest harbor-lab-secondary
    python3 scripts/lab.py
    limactl shell harbor-lab-secondary -- sudo bash -ec 'apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y nginx supervisor cron git curl'
    bash scripts/password-fixture.sh
    limactl shell harbor-lab-primary -- sudo apt-get install -y php8.5-cli
    bash scripts/admin-fixture.sh
    bash scripts/prepare-rehearsals.sh
    bash scripts/check-families.sh
    HARBOR_TEST_RESTORE=1 go test -count=1 -timeout=15m ./services -run 'Restore|Rehears|Ledger' -v
    for vm in harbor-lab-{primary,secondary,recovery}; do remove_guest "$vm"; done
fi
if [[ $1 == all ]]; then
    for release in ubuntu-24.04 debian-13 ubuntu-22.04 debian-12; do check_release "$release"; done
elif [[ $1 != app && $1 != amd64 ]]; then
    check_release "$1"
fi
if [[ $1 == all || $1 == amd64 ]]; then
    start_guest harbor-lab-primary ubuntu-24.04 4
    limactl shell harbor-lab-primary -- sudo bash -ec 'apt-get update -qq; apt-get install -y qemu-system-x86 qemu-utils cloud-image-utils'
    COPYFILE_DISABLE=1 tar --no-xattrs -cf - scripts/{amd64-lab.sh,site-fixture.py,purge-fixture.py,test-server-setup.py} actions/remote ops/retention.py |
        limactl shell harbor-lab-primary -- bash -ec 'cd "$(mktemp -d)"; tar xf -; for release in debian-12 ubuntu-22.04 debian-13 ubuntu-24.04; do bash scripts/amd64-lab.sh "$release"; done'
fi
