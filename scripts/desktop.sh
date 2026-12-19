#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
name="Harbor Dev"
launcher=HarborDev
service=harbor-dev
flags=(-swift-version 5 -target arm64-apple-macos14 -O)
if [[ ${1:-} == --production ]]; then
    shift
    name=Harbor
    launcher=Harbor
    service=harbor-service
    flags+=(-D HARBOR_PRODUCTION)
    npm run build
    mkdir -p dist
    go build -tags packaged -ldflags "-X main.distribution=production" -o "dist/$service" .
else
    npm run package
fi
app="dist/$name.app"
mkdir -p "$app/Contents/"{MacOS,Resources}
cp desktop/Info.plist "$app/Contents/"
if [[ $name == Harbor ]]; then
    plutil -replace CFBundleIdentifier -string local.harbor.mac "$app/Contents/Info.plist"
    plutil -replace CFBundleName -string Harbor "$app/Contents/Info.plist"
    plutil -replace CFBundleExecutable -string Harbor "$app/Contents/Info.plist"
fi
icons=$(mktemp -d)
trap 'rm -r "$icons"' EXIT
mkdir "$icons/Harbor.iconset"
swift desktop/Icon.swift "$icons/Harbor.iconset"
iconutil -c icns "$icons/Harbor.iconset" -o "$app/Contents/Resources/Harbor.icns"
cp "dist/$service" "$app/Contents/Resources/"
identity="${HARBOR_SIGN_IDENTITY:--}"
pin="$HOME/Library/Application Support/Harbor Signing/identity"
local_sign=()
if [[ $name == Harbor && -z ${HARBOR_SIGN_IDENTITY:-} && ${HARBOR_MODE:-} != lab && -f $pin ]]; then
    identity=$(cat "$pin")
    [[ $identity =~ ^[[:xdigit:]]{40}$ ]] || { echo "Invalid Harbor signing identity pin." >&2; exit 1; }
    flags+=(-D HARBOR_STABLE_SIGNING)
    local_sign=(--keychain "$HOME/Library/Keychains/login.keychain-db" --timestamp=none)
fi
if [[ $identity != - && ! $identity =~ ^[[:xdigit:]]{40}$ ]]; then
    echo 'Choose the certificate fingerprint of a valid signing identity.' >&2
    exit 1
fi
sign=(--force --sign "$identity")
if (( ${#local_sign[@]} )); then
    sign+=(--options runtime "${local_sign[@]}")
elif [[ $identity != - ]]; then
    sign+=(--options runtime --timestamp)
fi
helper="$app/Contents/Helpers/HarborKeychain"
if (( ${#local_sign[@]} )); then
    mkdir -p "$app/Contents/Helpers"
    printf 'let harborSigner = "%s"\n' "$identity" > "$icons/Signer.swift"
    swiftc "${flags[@]}" -D HARBOR_KEYCHAIN_HELPER desktop/Credential.swift desktop/CredentialBridge.swift "$icons/Signer.swift" -o "$helper"
    codesign "${sign[@]}" --identifier local.harbor.keychain "$helper"
    swiftc "${flags[@]}" desktop/CredentialBridge.swift "$icons/Signer.swift" desktop/main.swift -o "$app/Contents/MacOS/$launcher"
else
    if [[ -f $helper ]]; then rm "$helper"; fi
    swiftc "${flags[@]}" desktop/Credential.swift desktop/main.swift -o "$app/Contents/MacOS/$launcher"
fi
codesign "${sign[@]}" "$app/Contents/Resources/$service"
codesign "${sign[@]}" "$app"
codesign --verify --deep --strict "$app"
if (( ${#local_sign[@]} )); then
    codesign --verify -R="identifier \"local.harbor.mac\" and certificate leaf = H\"$identity\"" "$app"
fi
if [[ ${1:-} == --dmg ]]; then
    mkdir "$icons/installer"
    ditto "$app" "$icons/installer/$name.app"
    ln -s /Applications "$icons/installer/Applications"
    hdiutil create -ov -format UDZO -volname "$name" -srcfolder "$icons/installer" "dist/${name// /-}.dmg"
    if (( ${#local_sign[@]} )); then
        codesign --force "${local_sign[@]}" --sign "$identity" "dist/${name// /-}.dmg"
    elif [[ $identity != - ]]; then
        codesign --force --timestamp --sign "$identity" "dist/${name// /-}.dmg"
    fi
    hdiutil verify "dist/${name// /-}.dmg"
fi
