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
  private var legacyService: String { site ? baseService.replacingOccurrences(of: ".sudo.", with: ".site.") : baseService }
  private var service: String {
    #if HARBOR_STABLE_SIGNING
      return legacyService.replacingOccurrences(of: ".v1", with: ".v2")
    #else
      return legacyService
    #endif
  }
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
    if let value = try lookup(query, context: context) { return value }
    guard service != legacyService else { return nil }

    // Old ad hoc ACLs can keep prompting even after a signing identity is pinned.
    var old = query
    old[kSecAttrService as String] = legacyService
    guard var value = try lookup(old, context: context) else { return nil }
    defer { value.resetBytes(in: 0..<value.count) }
    try insert(value)
    guard let verified = try lookup(query, context: context), verified == value else {
      throw failure(errSecAuthFailed)
    }
    old[kSecMatchLimit as String] = kSecMatchLimitOne
    try remove(old)
    return verified
  }

  private func lookup(_ query: [String: Any], context: LAContext?) throws -> Data? {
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

  private func insert(_ password: Data) throws {
    var attrs = identity
    if let store = store { attrs[kSecUseKeychain as String] = store }
    attrs[kSecAttrLabel as String] = label
    attrs[kSecValueData as String] = password
    let status = SecItemAdd(attrs as CFDictionary, nil)
    guard status == errSecSuccess else { throw failure(status) }
  }

  func save(_ password: Data) throws {
    do {
      try insert(password)
    } catch let error as NSError where error.domain == NSOSStatusErrorDomain && error.code == Int(errSecDuplicateItem) {
      if site { return }
      let status = SecItemUpdate(
        query as CFDictionary, [kSecValueData as String: password] as CFDictionary)
      guard status == errSecSuccess else { throw failure(status) }
    }
  }

  func forget() throws {
    if service != legacyService {
      var old = query
      old[kSecAttrService as String] = legacyService
      try remove(old)
    }
    try remove(query)
  }

  private func remove(_ query: [String: Any]) throws {
    let status = SecItemDelete(query as CFDictionary)
    guard status == errSecSuccess || status == errSecItemNotFound else { throw failure(status) }
  }

  private func failure(_ status: OSStatus) -> NSError {
    NSError(domain: NSOSStatusErrorDomain, code: Int(status))
  }
}
