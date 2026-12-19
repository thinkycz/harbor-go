import Foundation
import LocalAuthentication
import Security

private func requirement(_ identifier: String) throws -> SecRequirement {
  var rule: SecRequirement?
  let text = "identifier \"\(identifier)\" and certificate leaf = H\"\(harborSigner)\""
  guard SecRequirementCreateWithString(text as CFString, [], &rule) == errSecSuccess, let rule else {
    throw NSError(domain: NSOSStatusErrorDomain, code: Int(errSecAuthFailed))
  }
  return rule
}

#if HARBOR_KEYCHAIN_HELPER
@main
struct CredentialHelper {
  static func main() throws {
    let parent = getppid()
    var caller: SecCode?
    let attributes = [kSecGuestAttributePid as String: parent] as CFDictionary
    guard parent > 1, CommandLine.arguments.count == 4,
      SecCodeCopyGuestWithAttributes(nil, attributes, [], &caller) == errSecSuccess, let caller,
      SecCodeCheckValidity(caller, [], try requirement("local.harbor.mac")) == errSecSuccess,
      getppid() == parent else { exit(1) }

    let args = CommandLine.arguments
    let site = args[2] == "site"
    guard !args[3].isEmpty, args[3].utf8.count <= 1024, site || args[3].hasPrefix("production-") else { exit(1) }
    let item = SudoCredential(site: site, account: args[3])
    do {
      var result: Data
      switch args[1] {
      case "read":
        guard let value = try item.readSilently() else { exit(2) }
        result = value
      case "generate":
        result = try item.generatedPassword()
      case "save" where !site:
        var bytes = FileHandle.standardInput.readDataToEndOfFile()
        defer { bytes.resetBytes(in: 0..<bytes.count) }
        guard (1...1024).contains(bytes.count) else { exit(1) }
        try item.save(bytes)
        return
      case "forget" where !site:
        try item.forget()
        return
      default: exit(1)
      }
      defer { result.resetBytes(in: 0..<result.count) }
      guard getppid() == parent else { exit(1) }
      FileHandle.standardOutput.write(result)
    } catch { exit(1) }
  }
}
#else
struct SudoCredential {
  var site = false
  let account: String

  private func request(_ action: String, data: Data? = nil) throws -> Data? {
    let url = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/HarborKeychain")
    var code: SecStaticCode?
    let failure = NSError(domain: NSOSStatusErrorDomain, code: Int(errSecAuthFailed))
    guard SecStaticCodeCreateWithPath(url as CFURL, [], &code) == errSecSuccess, let code,
      SecStaticCodeCheckValidity(code, [], try requirement("local.harbor.keychain")) == errSecSuccess else {
      throw failure
    }
    let process = Process()
    let input = Pipe()
    let output = Pipe()
    process.executableURL = url
    process.arguments = [action, site ? "site" : "server", account]
    process.standardInput = input
    process.standardOutput = output
    process.standardError = FileHandle.nullDevice
    try process.run()
    if let data { try input.fileHandleForWriting.write(contentsOf: data) }
    input.fileHandleForWriting.closeFile()
    let result = output.fileHandleForReading.readDataToEndOfFile()
    process.waitUntilExit()
    guard process.terminationReason == .exit else { throw failure }
    if process.terminationStatus == 2 && action == "read" { return nil }
    guard process.terminationStatus == 0 else { throw failure }
    return result
  }

  func readSilently() throws -> Data? { try request("read") }
  func read(context: LAContext) throws -> Data? { try readSilently() }
  func siteSecret() throws -> Data { try generatedPassword() }
  func generatedPassword() throws -> Data {
    guard let value = try request("generate"), value.count == 64 else {
      throw NSError(domain: NSOSStatusErrorDomain, code: Int(errSecAuthFailed))
    }
    return value
  }
  func save(_ password: Data) throws { _ = try request("save", data: password) }
  func forget() throws { _ = try request("forget") }
}
#endif
