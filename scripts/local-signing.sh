#!/bin/bash
# Provision a personal signing identity once. Never modify certificate trust settings.
set -euo pipefail
umask 077
keychain="$HOME/Library/Keychains/login.keychain-db"
if (( $# )); then
    [[ $# == 1 && $1 == --test && $HOME == /private/tmp/harbor-sign.???????? ]] || exit 2
    keychain="$HOME/test.keychain"
fi
pin="$HOME/Library/Application Support/Harbor Signing/identity"
test -f "$keychain"
label="Harbor Local Code Signing"
dir=$(mktemp -d)
trap 'rm -r "$dir"' EXIT
/usr/bin/security find-identity -p codesigning "$keychain" > "$dir/identities"
ids=$(awk -v label="\"$label\"" 'index($0,label) && length($2)==40 {print $2}' "$dir/identities")
if [[ -f $pin ]]; then
    if [[ ! $ids =~ ^[[:xdigit:]]{40}$ || $ids != "$(cat "$pin")" ]]; then
        echo "Harbor signing identity missing or ambiguous. Keep the original key and certificate." >&2
        exit 1
    fi
elif [[ -n $ids ]]; then
    echo "Found an unpinned Harbor identity. Restore the original public fingerprint before continuing." >&2
    exit 1
else
    cat > "$dir/cert.conf" <<CERT
[req]
distinguished_name=dn
x509_extensions=ext
prompt=no
[dn]
CN=$label
[ext]
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=critical,codeSigning
CERT
    /usr/bin/openssl req -new -x509 -newkey rsa:3072 -sha256 -days 3650 -config "$dir/cert.conf" \
        -nodes -keyout "$dir/key" -out "$dir/cert" 2>"$dir/openssl.log"
    ids=$(/usr/bin/openssl x509 -in "$dir/cert" -noout -fingerprint -sha1 | cut -d= -f2 | tr -d :)
    cat "$dir/cert" "$dir/key" > "$dir/identity.pem"
    /usr/bin/security import "$dir/identity.pem" -k "$keychain" -f pemseq -x -T /usr/bin/codesign
    rm "$dir/key" "$dir/identity.pem"
fi
[[ $ids =~ ^[[:xdigit:]]{40}$ ]] || { echo "Ambiguous Harbor signing identity." >&2; exit 1; }
if [[ ! -f $pin ]]; then
    mkdir -p "${pin%/*}"
    (set -C; printf '%s\n' "$ids" > "$pin")
fi
cp /usr/bin/true "$dir/probe"
/usr/bin/codesign --force --keychain "$keychain" --sign "$ids" --identifier local.harbor.signing-probe --timestamp=none "$dir/probe"
/usr/bin/codesign --verify --strict "$dir/probe"
echo "Harbor local signing ready: $ids"
