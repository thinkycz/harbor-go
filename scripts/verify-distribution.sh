#!/bin/bash
# Verify a finished, stapled production image without launching or uploading it.
set -euo pipefail
umask 077
if [[ $# != 3 || ! $2 =~ ^[0-9]+\.[0-9]+\.[0-9]+$ || ! $3 =~ ^[A-Z0-9]{10}$ ]]; then
    echo 'Usage: bash scripts/verify-distribution.sh Harbor.dmg VERSION TEAM_ID' >&2
    exit 2
fi
image=$(cd "$(dirname "$1")" && pwd -P)/$(basename "$1")
version=$2
team=$3
[[ -f $image && ! -L $image && $image == *.dmg ]]
scratch=$(mktemp -d /private/tmp/harbor-distribution.XXXXXXXX)
cleanup() {
    if [[ -n ${mounted:-} ]]; then hdiutil detach "$scratch/mount" || return 1; fi
    rm -rf -- "$scratch"
}
trap cleanup EXIT
cp "$image" "$scratch/Harbor.dmg"
cd "$scratch"
fail() { echo "$1" >&2; exit 1; }
verify_signature() {
    local target=$1 metadata
    codesign --verify --strict --verbose=2 "$target" || fail "No valid distribution signature on $target"
    metadata=$(codesign --display --verbose=4 "$target" 2>&1)
    grep -Fqx "TeamIdentifier=$team" <<<"$metadata" || fail "Wrong signing team for $target"
    grep -q '^Authority=Developer ID Application: ' <<<"$metadata" || fail "Developer ID Application required for $target"
    grep -q '^Timestamp=' <<<"$metadata" || fail "Missing secure timestamp for $target"
    if [[ $target != *.dmg ]]; then
        grep -Eq '^CodeDirectory .*flags=.*runtime' <<<"$metadata" || fail "Hardened runtime required for $target"
    fi
}

hdiutil verify Harbor.dmg
verify_signature Harbor.dmg
xcrun stapler validate Harbor.dmg
spctl --assess --type open --context context:primary-signature --verbose=2 Harbor.dmg
mkdir mount
hdiutil attach -nobrowse -readonly -mountpoint "$scratch/mount" Harbor.dmg
mounted=1
app=mount/Harbor.app
plist=$app/Contents/Info.plist
[[ -d $app && ! -L $app && -f $plist && ! -L $plist ]] || fail 'Missing production bundle'
[[ $(plutil -extract CFBundleIdentifier raw "$plist") == local.harbor.mac ]] || fail 'Wrong bundle identifier'
[[ $(plutil -extract CFBundleExecutable raw "$plist") == Harbor ]] || fail 'Wrong launcher'
[[ $(plutil -extract CFBundleShortVersionString raw "$plist") == "$version" ]] || fail 'Wrong release version'
for binary in "$app/Contents/MacOS/Harbor" "$app/Contents/Resources/harbor-service"; do
    [[ -x $binary && ! -L $binary ]] || fail "Missing $binary"
    lipo "$binary" -verify_arch arm64
done
codesign --verify --deep --strict "$app"
verify_signature "$app"
verify_signature "$app/Contents/Resources/harbor-service"
spctl --assess --type execute --verbose=2 "$app"
cmp -s "$image" Harbor.dmg || fail 'Image changed during verification'
shasum -a 256 Harbor.dmg
