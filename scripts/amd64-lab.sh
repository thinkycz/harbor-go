#!/bin/bash
# Run in a throwaway Linux lab guest. All test disks and SSH identities are ephemeral.
set -euo pipefail
case "$(hostname)" in lima-harbor-lab-primary|lima-harbor-lab-secondary) ;; *) exit 2;; esac
[[ $EUID -ne 0 ]]
case "$1" in
    debian-12) php=8.2; url=https://cloud.debian.org/images/cloud/bookworm/20261130-2678/debian-12-genericcloud-amd64-20261130-2678.qcow2
        verify=sha512sum; hash=2fc43c1c977c4e1d81aef0789b410e3d2b663aec32bc6b9340e102669b822311608aa93aa5fb9d98b585902134fb850a09e5aeaadfaf43be271d462b938c9397;;
    debian-13) php=8.4; url=https://cloud.debian.org/images/cloud/trixie/20261130-2678/debian-13-genericcloud-amd64-20261130-2678.qcow2
        verify=sha512sum; hash=f5bb8e84eb2b99de53f38b2cfaad68364bdcebace3007235c367678f03b628d18b09fc20ee214c25c85a6f3e6eb4cdb68fce9978337e8939ca1f35d76ecf8407;;
    ubuntu-22.04) php=8.1; url=https://cloud-images.ubuntu.com/releases/jammy/release-20261109/ubuntu-22.04-server-cloudimg-amd64.img
        verify=sha256sum; hash=77d19e53656f87c95f1f6c6be59c789083b3f77fa08f9d88011ee04085c61f87;;
    ubuntu-24.04) php=8.3; url=https://cloud-images.ubuntu.com/releases/noble/release-20261017/ubuntu-24.04-server-cloudimg-amd64.img
        verify=sha256sum; hash=04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94;;
    *) exit 2;;
esac
release=$1
export HARBOR_MODE=lab
dir=$(mktemp -d /tmp/harbor-check.XXXXXXXX)
image=$(mktemp -d /var/tmp/harbor-disk.XXXXXXXX)
cleanup(){
    if [[ -n ${pid:-} ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" || true
    fi
    rm -rf -- "$dir" "$image"
}
trap cleanup EXIT
export LIMA_HOME=$dir/vms
export TEST_VM=harbor-test
mkdir -p "$LIMA_HOME/$TEST_VM"
curl -fsSL --proto '=https' --retry 2 -o "$image/disk" "$url"
printf '%s  %s\n' "$hash" "$image/disk" | "$verify" -c -
# TCG can stall in the Debian 13 image's GRUB. Boot its own kernel and
# initrd directly from the checksum-verified root partition, without mounts.
set --
if [[ $php == 8.4 ]]; then
    qemu-img convert -O raw "$image/disk" "$image/raw"
    dd if="$image/raw" of="$image/root" bs=1M skip=128 count=2943 conv=sparse status=none
    for part in vmlinuz initrd.img; do
        debugfs -R "dump /boot/$part-6.12.118+deb13-cloud-amd64 $image/$part" "$image/root"
        test -s "$image/$part"
    done
    rm "$image/raw" "$image/root"
    set -- -kernel "$image/vmlinuz" -initrd "$image/initrd.img" -append 'root=/dev/vda1 ro console=ttyS0,115200'
fi
qemu-img resize "$image/disk" 9G
ssh-keygen -q -N '' -t ed25519 -f "$dir/key"
ssh-keygen -q -N '' -t ed25519 -f "$dir/host"
echo "fixture $(cat "$dir/host.pub")" > "$dir/known"
cat > "$dir/data" <<DATA
#cloud-config
hostname: harbor-amd64
users:
  - name: fixture
    shell: /bin/bash
    sudo: ["ALL=(ALL) NOPASSWD:ALL"]
    ssh_authorized_keys:
      - $(cat "$dir/key.pub")
ssh_keys:
  ed25519_private: |
$(sed 's/^/    /' "$dir/host")
  ed25519_public: $(cat "$dir/host.pub")
DATA
cloud-localds "$dir/seed" "$dir/data"
config=$LIMA_HOME/$TEST_VM/ssh.config
cat > "$config" <<SSH
Host lima-harbor-test
 HostName 127.0.0.1
 Port 30222
 HostKeyAlias fixture
 User fixture
 StrictHostKeyChecking yes
 IdentityFile $dir/key
 IdentitiesOnly yes
 UserKnownHostsFile $dir/known
 GlobalKnownHostsFile /dev/null
 BatchMode yes
 ConnectTimeout 5
SSH
qemu-system-x86_64 "$@" -machine q35 -cpu max -accel tcg,thread=multi -smp 2 -m 1824 -display none -serial "file:$dir/serial" -nodefaults \
    -drive "file=$image/disk,if=virtio,format=qcow2" -drive "file=$dir/seed,if=virtio,format=raw" \
    -netdev user,id=network,hostfwd=tcp:127.0.0.1:30222-:22 -device virtio-net-pci,netdev=network &
pid=$!
guest(){ ssh -F "$config" lima-harbor-test "$@"; }
for attempt in {1..120}; do
    kill -0 "$pid"
    if guest true 2>/dev/null; then break; fi
    sleep 3
done
guest 'test "$(hostname)" = harbor-amd64 && test "$(uname -m)" = x86_64 && sudo -n true' || { tail -15 "$dir/serial"; exit 1; }
guest 'cloud-init status --wait; cat /etc/os-release | head -1'
node=22
if [[ $php == 8.4 ]]; then node=24; fi
HARBOR_TEST_NESTED=1 python3 -B scripts/test-server-setup.py refresh base "php$php" mysql "node-$node" redis services website occupied
echo "PASS $release amd64"
