import Foundation
import PolynetProcess
import Security

/// Checks that an app is as it was signed, with every program in it.
public enum AppSignature {
  public struct Broken: Error, CustomStringConvertible {
    public let description: String
  }

  /// Checks the files of an app.
  public static func check(_ app: URL) throws { _ = try code(at: app) }

  /// Checks this program while it runs, and the whole app that it is a part of,
  /// with every other program in there. It has to be where it belongs, and be the
  /// one that the app was signed with. Returns where the app is.
  ///
  /// It also needs the hardened runtime without any exception. Otherwise, other
  /// programs of the user could load their code into it.
  public static func checkSelf(as own: AppProgram) throws -> URL {
    let app = try OwnProcess.app(as: own)
    var running: SecCode?
    try check(SecCodeCopySelf([], &running), "find itself")
    guard let running else { throw Broken(description: "cannot find itself") }
    try check(SecCodeCheckValidity(running, [], nil), "check itself")
    var itself: SecStaticCode?
    try check(SecCodeCopyStaticCode(running, [], &itself), "find its file")
    try check(app)
    guard let itself, try hash(of: itself) == hash(of: code(at: own.file(in: app))) else {
      throw Broken(description: "the program in the app is not the one that runs")
    }
    let information = try information(about: itself)
    let flags = SecCodeSignatureFlags(rawValue: information[kSecCodeInfoFlags] as? UInt32 ?? 0)
    guard flags.contains(.runtime) else { throw Broken(description: "the program has no hardened runtime") }
    guard information[kSecCodeInfoEntitlements] == nil else {
      let names = information[kSecCodeInfoEntitlementsDict] as? [String: Any] ?? [:]
      throw Broken(description: "the program has entitlements: \(names.keys.sorted().joined(separator: ", "))")
    }
    return app
  }

  private static func code(at app: URL) throws -> SecStaticCode {
    var code: SecStaticCode?
    try check(SecStaticCodeCreateWithPath(app as CFURL, [], &code), "read the app")
    guard let code else { throw Broken(description: "cannot read the app") }
    let flags = kSecCSCheckAllArchitectures | kSecCSCheckNestedCode | kSecCSStrictValidate | kSecCSRestrictSymlinks
    try check(SecStaticCodeCheckValidity(code, SecCSFlags(rawValue: flags), nil), "check the app")
    return code
  }

  private static func hash(of code: SecStaticCode) throws -> Data {
    guard let hash = try information(about: code)[kSecCodeInfoUnique] as? Data else {
      throw Broken(description: "the app is not signed")
    }
    return hash
  }

  private static func information(about code: SecStaticCode) throws -> [CFString: Any] {
    var information: CFDictionary?
    try check(SecCodeCopySigningInformation(code, [], &information), "read the signature")
    return information as? [CFString: Any] ?? [:]
  }

  private static func check(_ status: OSStatus, _ what: String) throws {
    guard status != errSecSuccess else { return }
    let text = SecCopyErrorMessageString(status, nil) as String? ?? ""
    throw Broken(description: "cannot \(what): \(text) (\(status))")
  }
}
