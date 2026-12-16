import Foundation
import Security
import LocalAuthentication

// Account references are scoped by the caller to a single profile and SSH endpoint.
// Tests pass their own isolated keychain and never fall back to the login keychain.
struct SudoCredential {
  #if HARBOR_PRODUCTION
    private let baseService = "local.harbor.sudo.v1"
    private let baseLabel = "Harbor · sudo"
  #else
    private let baseService = "local.harbor.dev.sudo.v1"
    private let baseLabel = "Harbor Dev · sudo"
  #endif
  var site = false
  private var service: String { site ? baseService.replacingOccurrences(of: ".sudo.", with: ".site.") : baseService }
  private var label: String { site ? "Harbor · " + account : baseLabel }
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
    // A locked file-based keychain can prompt despite LAContext.interactionNotAllowed.
    var state: SecKeychainStatus = 0
    let status = SecKeychainGetStatus(store, &state)
    guard status == errSecSuccess else { throw failure(status) }
    guard state & UInt32(kSecUnlockStateStatus) != 0 else { throw failure(errSecInteractionNotAllowed) }
    let context = LAContext()
    context.interactionNotAllowed = true
    defer { context.invalidate() }
    return try read(context: context)
  }

  func siteSecret() throws -> Data {
    guard site else { throw failure(errSecParam) }
    return try generatedPassword()
  }

  func generatedPassword() throws -> Data {
    if let existing = try readSilently() { return existing }
    var random = [UInt8](repeating: 0, count: 32)
    guard SecRandomCopyBytes(kSecRandomDefault, random.count, &random) == errSecSuccess else {
      throw failure(errSecNotAvailable)
    }
    let value = Data(random.map { String(format: "%02x", $0) }.joined().utf8)
    try save(value)
    guard let saved = try readSilently() else { throw failure(errSecItemNotFound) }
    return saved
  }

  func save(_ password: Data) throws {
    var attrs = identity
    if let store = store { attrs[kSecUseKeychain as String] = store }
    attrs[kSecAttrLabel as String] = label
    attrs[kSecValueData as String] = password
    var status = SecItemAdd(attrs as CFDictionary, nil)
    if site && status == errSecDuplicateItem { return }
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
