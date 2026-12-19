#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
dir=$(mktemp -d /private/tmp/harbor-sign.XXXXXXXX)
keychain="$dir/test.keychain"
pin=$(uuidgen)
security create-keychain -p "$pin" "$keychain"
trap 'security delete-keychain "$keychain"; rm -r "$dir"' EXIT
security unlock-keychain -p "$pin" "$keychain"
for version in first second third; do
    HOME="$dir" bash scripts/local-signing.sh --test
    identity=$(cat "$dir/Library/Application Support/Harbor Signing/identity")
    case $version in
        first) flags=(-D FIRST_BUILD) ;;
        second) flags=(-D HARBOR_STABLE_SIGNING) ;;
        third) flags=(-D HARBOR_STABLE_SIGNING -D FINAL_BUILD) ;;
    esac
    swiftc -swift-version 5 -suppress-warnings "${flags[@]}" \
        desktop/Credential.swift desktop/CredentialUpgradeTest.swift -o "$dir/$version"
    codesign --force --sign "$identity" --keychain "$keychain" --timestamp=none --options runtime \
        --identifier local.harbor.upgrade-test "$dir/$version"
    codesign -d -r- "$dir/$version" > "$dir/$version.req"
    # Install each build at the same path, replacing the executable atomically.
    cp "$dir/$version" "$dir/new"
    mv "$dir/new" "$dir/installed"
    "$dir/installed" "$keychain"
done
if cmp -s "$dir/first" "$dir/second"; then exit 1; fi
grep -q 'certificate leaf' "$dir/first.req"
cmp "$dir/first.req" "$dir/second.req"
cmp "$dir/second.req" "$dir/third.req"
if cmp -s "$dir/second" "$dir/third"; then exit 1; fi

# Exercise the real caller checks and pipes without touching any login items.
app="$dir/Test.app"
helper="$app/Contents/Helpers/HarborKeychain"
mkdir -p "$app/Contents/Helpers" "$app/Contents/MacOS"
printf 'let harborSigner = "%s"\n' "$identity" > "$dir/Signer.swift"
cat > "$dir/Fixture.swift" <<'SWIFT'
import Foundation
#if HARBOR_KEYCHAIN_HELPER
struct SudoCredential {
    let site: Bool
    let account: String
    func readSilently() throws -> Data? { Data(account.utf8) }
    func generatedPassword() throws -> Data { fatalError() }
    func save(_ password: Data) throws { fatalError() }
    func forget() throws { fatalError() }
}
#else
@main struct Client {
    static func main() throws {
        let account = "production-test"
        guard try SudoCredential(account: account).readSilently() == Data(account.utf8) else { exit(1) }
    }
}
#endif
SWIFT
sources=(desktop/CredentialBridge.swift "$dir/Signer.swift" "$dir/Fixture.swift")
sign=(--force --sign "$identity" --keychain "$keychain" --timestamp=none --options runtime)
swiftc -swift-version 5 -D HARBOR_KEYCHAIN_HELPER "${sources[@]}" -o "$helper"
codesign "${sign[@]}" --identifier local.harbor.keychain "$helper"
if "$helper" read server production-test; then exit 1; else [[ $? == 1 ]]; fi
swiftc -swift-version 5 "${sources[@]}" -o "$app/Contents/MacOS/Test"
codesign "${sign[@]}" --identifier local.harbor.mac "$app/Contents/MacOS/Test"
"$app/Contents/MacOS/Test"
echo "PASS: credential helper rejected a direct call and served its signed client"
