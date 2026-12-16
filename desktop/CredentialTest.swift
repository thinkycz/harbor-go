import Foundation
import Security
import LocalAuthentication

@main
struct CredentialTest {
  static func main() throws {
    let path = FileManager.default.temporaryDirectory.appendingPathComponent(
      UUID().uuidString + ".keychain")
    let pin = Array(UUID().uuidString.utf8)
    var keychain: SecKeychain?
    let result = pin.withUnsafeBytes { buf in
      SecKeychainCreate(path.path, UInt32(buf.count), buf.baseAddress, false, nil, &keychain)
    }
    guard result == errSecSuccess, let keychain else {
      fatalError("Cannot create isolated test keychain")
    }
    defer { SecKeychainDelete(keychain) }
    let item = SudoCredential(account: UUID().uuidString, store: keychain)
    let other = SudoCredential(account: UUID().uuidString, store: keychain)
    let first = Data(UUID().uuidString.utf8)
    let second = Data(UUID().uuidString.utf8)
    try item.save(first)
    let context = LAContext()
    defer { context.invalidate() }
    guard try item.read(context: context) == first, try other.read() == nil else { fatalError("Incorrect scope") }
    guard try item.readSilently() == first else { fatalError("Noninteractive read failed") }
    let generated = try other.generatedPassword()
    guard generated.count == 64, try other.generatedPassword() == generated, try item.read() == first else {
      fatalError("Bootstrap credentials must stay stable and scoped")
    }
    let site = SudoCredential(site: true, account: item.account, store: keychain)
    let secret = try site.siteSecret()
    try site.save(second)
    guard secret.count == 64, try site.siteSecret() == secret, try item.read() == first else {
      fatalError("Site secrets must be isolated and stable")
    }
    try item.save(second)
    guard try item.read() == second else { fatalError("Update failed") }
    try item.forget()
    guard try item.read() == nil else { fatalError("Deletion failed") }
    try item.save(first)
    guard SecKeychainLock(keychain) == errSecSuccess else { fatalError("Lock failed") }
    do {
      _ = try item.readSilently()
      fatalError("Read a locked keychain")
    } catch {
      precondition((error as NSError).code == Int(errSecInteractionNotAllowed))
    }
    print("PASS: isolated Keychain create, read, scope, replace and forget")
  }
}
