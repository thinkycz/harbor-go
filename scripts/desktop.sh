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
swiftc "${flags[@]}" desktop/Credential.swift desktop/main.swift -o "$app/Contents/MacOS/$launcher"
identity="${HARBOR_SIGN_IDENTITY:--}"
if [[ $identity != - && ! $identity =~ ^[[:xdigit:]]{40}$ ]]; then
    echo 'Choose the certificate fingerprint of a valid signing identity.' >&2
    exit 1
fi
codesign --force --sign "$identity" "$app/Contents/Resources/$service"
codesign --force --sign "$identity" "$app"
codesign --verify --deep --strict "$app"
if [[ ${1:-} == --dmg ]]; then
    hdiutil create -ov -format UDZO -volname "$name" -srcfolder "$app" "dist/${name// /-}.dmg"
    hdiutil verify "dist/${name// /-}.dmg"
fi
