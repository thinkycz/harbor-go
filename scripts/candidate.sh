#!/bin/bash
# Build the committed tree only. This command never publishes or installs over a live app.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
revision=$(git rev-parse --verify HEAD)
mkdir -p dist/candidates
output=$(mktemp -d "$PWD/dist/candidates/${revision:0:10}.XXXXXXXX")
scratch=$(mktemp -d /private/tmp/harbor-check.XXXXXXXX)
cleanup() {
    if [[ -n ${mounted:-} ]]; then hdiutil detach "$scratch/mount" || return 1; fi
    rm -rf -- "$scratch"
}
trap cleanup EXIT
mkdir "$scratch"/{src,mount,Applications}
git archive "$revision" | tar -xf - -C "$scratch/src"
cd "$scratch/src"
export HARBOR_MODE=lab HARBOR_DATA_DIR="$scratch/profile" HARBOR_SIGN_IDENTITY=-
unset HARBOR_SMOKE_SERVER HARBOR_SSH_CONFIG HARBOR_DESKTOP HARBOR_CREATE_PROFILE
npm ci
bash scripts/verify.sh
node scripts/check-ui.mjs
bash scripts/acceptance.sh codex
bash scripts/acceptance.sh app
bash scripts/desktop.sh --dmg
bash scripts/desktop.sh --production --dmg
for name in "Harbor Dev" Harbor; do
    image="dist/${name// /-}.dmg"
    hdiutil attach -nobrowse -readonly -mountpoint "$scratch/mount" "$image"
    mounted=1
    app="$scratch/Applications/$name.app"
    ditto "$scratch/mount/$name.app" "$app"
    hdiutil detach "$scratch/mount"
    unset mounted
    codesign --verify --deep --strict "$app"
    launcher="$app/Contents/MacOS/${name// /}"
    [[ $(lipo -archs "$launcher") == arm64 ]]
    "$launcher" --smoke-test
    "$launcher" --smoke-test
    codesign --verify --deep --strict "$app"
    cp "$image" "$output/"
done
cd "$output"
printf 'Commit %s\nmacOS arm64 · ad hoc signature · local testing only\n' "$revision" > BUILD.txt
shasum -a 256 Harbor*.dmg > SHA256SUMS
shasum -a 256 -c SHA256SUMS
echo "$output"
