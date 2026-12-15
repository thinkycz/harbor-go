import Foundation
import Security
import LocalAuthentication

// Account references are scoped by the caller to a single profile and SSH endpoint.
// Tests pass their own isolated keychain and never fall back to the login keychain.
struct SudoCredential {
  #if HARBOR_PRODUCTION
    private let service = "local.harbor.sudo.v1"
    private let label = "Harbor · sudo"
  #else
    private let service = "local.harbor.dev.sudo.v1"
    private let label = "Harbor Dev · sudo"
  #endif
  let account: String
  var store: SecKeychain? = nil

  private var identity: [String: Any] {
    [
      kSecClass as String: kSecClassGenericPassword,
      kSecAttrService as String: service,
      kSecAttrAccount as String: account,
    ]
  }

  private var query: [String: Any] {
    var attrs = identity
    if let store = store { attrs[kSecMatchSearchList as String] = [store] }
    return attrs
  }

  func read(context: LAContext? = nil) throws -> Data? {
    var attrs = query
    if let context { attrs[kSecUseAuthenticationContext as String] = context }
    attrs[kSecReturnData as String] = true
    attrs[kSecMatchLimit as String] = kSecMatchLimitOne
    var item: CFTypeRef?
    let status = SecItemCopyMatching(attrs as CFDictionary, &item)
    if status == errSecItemNotFound { return nil }
    guard status == errSecSuccess, let bytes = item as? Data else { throw failure(status) }
    return bytes
  }

  func readSilently() throws -> Data? {
    let context = LAContext()
    context.interactionNotAllowed = true
    defer { context.invalidate() }
    return try read(context: context)
  }

  func save(_ password: Data) throws {
    var attrs = identity
    if let store = store { attrs[kSecUseKeychain as String] = store }
    attrs[kSecAttrLabel as String] = label
    attrs[kSecValueData as String] = password
    var status = SecItemAdd(attrs as CFDictionary, nil)
    if status == errSecDuplicateItem {
      status = SecItemUpdate(
        query as CFDictionary, [kSecValueData as String: password] as CFDictionary)
    }
    guard status == errSecSuccess else { throw failure(status) }
  }

  func forget() throws {
    let status = SecItemDelete(query as CFDictionary)
    guard status == errSecSuccess || status == errSecItemNotFound else { throw failure(status) }
  }

  private func failure(_ status: OSStatus) -> NSError {
    NSError(domain: NSOSStatusErrorDomain, code: Int(status))
  }
}
