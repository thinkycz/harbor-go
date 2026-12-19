import Foundation
import Security

@main
struct CredentialUpgradeTest {
  static func main() throws {
    let path = CommandLine.arguments[1]
    var store: SecKeychain?
    guard SecKeychainOpen(path, &store) == errSecSuccess, let store else {
      fatalError("Missing disposable test keychain")
    }
    let item = SudoCredential(account: "upgrade-test", store: store)
    let expected = Data("synthetic-test-value".utf8)
    let site = SudoCredential(site: true, account: "upgrade-test", store: store)
    let siteValue = Data("synthetic-site-secret".utf8)
    #if FIRST_BUILD
      try site.save(siteValue)
      try item.save(expected)
    #else
      guard try item.readSilently() == expected else { fatalError("Cannot reuse credential") }
      guard try site.readSilently() == siteValue else { fatalError("Site secret changed") }
      #if FINAL_BUILD
        try item.forget()
        guard try item.readSilently() == nil, try site.readSilently() == siteValue else { fatalError("Incorrect revocation") }
      #endif
      print("PASS: signed upgrade read the original server and site items")
    #endif
  }
}
