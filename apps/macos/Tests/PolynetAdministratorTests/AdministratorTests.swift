import Foundation
import PolynetAPI
import PolynetAdministrator
import PolynetCommands
import PolynetModel
import PolynetProcess
import Testing

/// The program that asks for the password, as it is, except that it never asks:
/// what would show the dialog says here what it was given.
private enum Built {
  private static let folder: URL = {
    let folder = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)")
    try! FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    // It is for all tests.
    atexit { try? FileManager.default.removeItem(at: Built.folder) }
    return folder
  }()

  /// Instead of the polynet in the app.
  static let polynet = Result {
    let file = folder.appending(path: "polynet")
    try FileManager.default.copyItem(atPath: "/usr/bin/false", toPath: file.path)
    try sign(file)
    return file
  }

  static let program = Result { try build("administrator") }
  static let debugProgram = Result { try build("administrator-debug", ["-D", "DEBUG"]) }

  private static func build(_ name: String, _ options: [String] = []) throws -> URL {
    let program = folder.appending(path: name)
    let digest = try sha256(of: polynet.get())
    try compile(
      ["Administrator/main.swift"]
        + ["AdministratorRequest", "ServiceCommand", "Shell"].map { "Sources/PolynetCommands/\($0).swift" }
        + ["Account", "OwnProcess"].map { "Sources/PolynetProcess/\($0).swift" }
        + ["AppSignature", "Generated/AskTexts", "Reason", "RootCommand"]
        .map { "Sources/PolynetAdministrator/\($0).swift" },
      [
        "ShellScript.swift": shellScript,
        "BundledProgram.swift": "enum BundledProgram { static let digest = \"\(digest)\" }",
      ], to: program, options)
    // Whatever goes wrong, no test shows the dialog.
    try #require(try Data(contentsOf: program).range(of: Data("administrator privileges".utf8)) == nil)
    return program
  }

  /// What the user does depends on the command.
  private static let shellScript = """
    import AppKit

    @MainActor enum ShellScript {
      enum Failure: Error { case cancelled, failed(String) }

      static func run(_ command: String, asAdministratorFor reason: String?) throws(Failure) -> String {
        if command.contains(" 'start' ") { throw .cancelled }
        if command.contains(" '--purge' ") { throw .failed("no") }
        if command.contains(" 'uninstall' ") {
          // The dialog is open, but not forever.
          sleep(15)
          throw .failed("nobody has closed the input")
        }
        if command.contains(" '--operator' ") { return "{\\"ok\\":true}\\r\\rexit 0" }
        let variables = ProcessInfo.processInfo.environment.count
        return [
          "asked", reason ?? "", command, "variables \\(variables)", FileManager.default.currentDirectoryPath,
          "policy \\(NSApplication.shared.activationPolicy().rawValue)",
        ].joined(separator: "\\n")
      }
    }
    """
}

/// An app with everything in it that the real one has, and signed like it.
private final class BuiltApp {
  private let folder = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)")
  var app: URL { folder.appending(path: "Polynet.app") }
  var administrator: URL { app.appending(path: "Contents/Helpers/Polynet.app") }

  /// With other options for the program that asks for the password, or in another
  /// place.
  init(
    _ program: Result<URL, any Error> = Built.program, options: [String] = ["--options", "runtime"],
    at place: String = "Contents/Helpers/Polynet.app"
  ) throws {
    let files = FileManager.default
    let framework = "Contents/Frameworks/Sparkle.framework"
    for name in ["Contents/MacOS", "Contents/Resources", "Contents/Helpers", framework + "/Versions/B/Resources"] {
      try files.createDirectory(at: app.appending(path: name), withIntermediateDirectories: true)
    }
    try files.copyItem(atPath: "/usr/bin/true", toPath: file(framework + "/Versions/B/Sparkle").path)
    try write(["CFBundleExecutable": "Sparkle", "CFBundleIdentifier": "io.example.framework"], to: framework + "/Versions/B/Resources/Info.plist")
    for (link, target) in [("Versions/Current", "B"), ("Sparkle", "Versions/Current/Sparkle"), ("Resources", "Versions/Current/Resources")] {
      try files.createSymbolicLink(atPath: file(framework + "/" + link).path, withDestinationPath: target)
    }
    try sign(file(framework))

    try files.copyItem(atPath: "/usr/bin/true", toPath: file("Contents/MacOS/Polynet").path)
    try write(["CFBundleExecutable": "Polynet", "CFBundleIdentifier": "io.example.test"], to: "Contents/Info.plist")
    try Data("yellow".utf8).write(to: file("Contents/Resources/icon"))
    try files.copyItem(at: Built.polynet.get(), to: file("Contents/Helpers/polynet"))

    // With the Info.plist of the real one.
    try files.createDirectory(at: file(place + "/Contents/MacOS"), withIntermediateDirectories: true)
    try files.copyItem(at: program.get(), to: file(place + "/Contents/MacOS/Polynet"))
    let plist = URL(filePath: #filePath).appending(path: "../../../Administrator/Info.plist").standardized
    let text = try String(contentsOf: plist, encoding: .utf8)
    try Data(
      text.replacing("$(EXECUTABLE_NAME)", with: "Polynet")
        .replacing("$(PRODUCT_BUNDLE_IDENTIFIER)", with: "io.example.administrator").utf8
    ).write(to: file(place + "/Contents/Info.plist"))
    try sign(file(place), options)
    try sign(app)
  }

  deinit { try? FileManager.default.removeItem(at: folder) }

  func file(_ name: String) -> URL { app.appending(path: name) }

  func write(_ information: [String: String], to name: String) throws {
    try PropertyListSerialization.data(fromPropertyList: information, format: .xml, options: 0).write(to: file(name))
  }

  func change(_ name: String) throws {
    var data = try Data(contentsOf: file(name))
    data[data.count / 2] ^= 1
    try data.write(to: file(name))
  }

  /// Starts it like any other program could.
  func run(
    _ arguments: [String], at place: String = AppProgram.administrator.rawValue
  ) throws -> (code: Int32, text: String) {
    let process = Process()
    process.executableURL = file(place)
    process.arguments = arguments
    process.environment = ["EVIL": "1", "CFProcessPath": "/System/Applications/Calculator.app/Contents/MacOS/Calculator"]
    process.currentDirectoryURL = folder
    // Open, or else it gives up.
    let (input, output) = (Pipe(), Pipe())
    (process.standardInput, process.standardOutput, process.standardError) = (input, output, FileHandle.nullDevice)
    let text = try limited(folder.path) {
      try process.run()
      let text = String(decoding: try output.fileHandleForReading.readToEnd() ?? Data(), as: UTF8.self)
      process.waitUntilExit()
      return text
    }
    #expect(process.terminationReason == .exit)
    return (process.terminationStatus, text)
  }

  func ask(_ command: ServiceCommand = .update, at place: String = AppProgram.administrator.rawValue) throws -> (
    code: Int32, text: String
  ) { try run(AdministratorRequest(command).arguments, at: place) }

  /// Nobody was asked, because of this.
  func expectRefusal(_ reason: String, at place: String = AppProgram.administrator.rawValue, _ location: SourceLocation = #_sourceLocation) throws {
    let (code, text) = try ask(at: place)
    #expect(code == AdministratorRequest.Answer.changed.rawValue, sourceLocation: location)
    #expect(text.contains(reason), "\(text)", sourceLocation: location)
    #expect(!text.contains("asked"), sourceLocation: location)
  }
}

@Suite struct AdministratorTests {
  @Test func asksForWhatItKnowsItself() throws {
    let app = try BuiltApp()
    let request = AdministratorRequest(.update)
    let (code, text) = try app.run(request.arguments)
    #expect(code == 0)
    let lines = text.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
    #expect(lines.first == "asked")
    #expect(lines.dropFirst().first == ServiceCommand.update.reason(isAdministrator: true, languages: languages(of: app.app)))
    let command = RootCommand(
      program: app.file("Contents/Helpers/polynet").path, digest: try sha256(of: try Built.polynet.get()),
      folder: request.folder, arguments: ["install", "--json"])
    #expect(text.contains("\n" + command.line + "\n"))
    // Nothing of the caller, and neither in the Dock nor in front.
    #expect(lines.suffix(3) == ["variables 0", "/", "policy 2"])
  }

  /// The app gets the same from it as it would get with the real dialog.
  @Test func answers() throws {
    let app = try BuiltApp()
    func ask(_ command: ServiceCommand) throws -> ServiceOutcome {
      try limited(app.app.path) { AdministratorRequest(command).ask(input: Pipe()) { app.app } }
    }
    #expect(try ask(.install) == .done(warnings: []))
    #expect(try ask(.start) == .cancelled)
    #expect(try ask(.uninstall(deletesData: true)) == .failed(ServiceFailure(.noResult, detail: "no")))
    try app.change("Contents/Resources/icon")
    guard case .failed(let failure) = try ask(.install) else { return #expect(Bool(false)) }
    #expect(failure.reason == .programChanged)
    #expect(failure.detail.hasPrefix("cannot check the app: "))
  }

  /// The user does not want it any more while the dialog is open.
  @Test func theInputCloses() async throws {
    let app = try BuiltApp()
    let input = Pipe()
    let url = app.app
    let outcome = Task.detached {
      try limited(url.path) { AdministratorRequest(.uninstall(deletesData: false)).ask(input: input) { url } }
    }
    try await Task.sleep(for: .seconds(1))
    try input.fileHandleForWriting.close()
    #expect(try await outcome.value == .cancelled)
  }

  @Test func nothingElseCanBeAskedFor() throws {
    let app = try BuiltApp()
    for arguments in [[], ["daemon", UUID().uuidString], ["install", "x"], ["install", UUID().uuidString, "x"]] {
      let (code, text) = try app.run(arguments)
      #expect(code == EX_USAGE)
      #expect(text == "")
    }
  }

  @Test func aDebugBuildAsksForNothing() throws {
    let (code, text) = try BuiltApp(Built.debugProgram).ask()
    #expect(code == AdministratorRequest.Answer.failed.rawValue)
    #expect(text == "a debug build does not change the service")
  }

  // MARK: Something is wrong with the app

  @Test(arguments: [
    "Contents/MacOS/Polynet", "Contents/Helpers/polynet", "Contents/Resources/icon", "Contents/Info.plist",
    "Contents/Frameworks/Sparkle.framework/Versions/B/Sparkle",
    "Contents/Frameworks/Sparkle.framework/Versions/B/Resources/Info.plist",
    "Contents/Helpers/Polynet.app/Contents/Info.plist",
  ])
  func aFileInTheAppWasChanged(_ name: String) throws {
    let app = try BuiltApp()
    try app.change(name)
    try app.expectRefusal("cannot check ")
  }

  /// Both are signed, but not for each other.
  @Test func itIsFromAnotherApp() throws {
    let app = try BuiltApp()
    try sign(app.administrator, ["--options", "runtime", "--identifier", "io.example.other"])
    try app.expectRefusal("cannot check the app")
  }

  /// Somebody has signed the whole app again.
  @Test func anotherPolynet() throws {
    let app = try BuiltApp()
    let polynet = app.file("Contents/Helpers/polynet")
    try FileManager.default.removeItem(at: polynet)
    try FileManager.default.copyItem(atPath: "/bin/echo", toPath: polynet.path)
    try sign(polynet)
    try sign(app.app)
    try app.expectRefusal("the polynet in the app is another one")
  }

  // MARK: Something is wrong with the program itself

  @Test func withoutTheHardenedRuntime() throws {
    try BuiltApp(options: []).expectRefusal("the program has no hardened runtime")
  }

  @Test(arguments: [
    "com.apple.security.cs.disable-library-validation", "com.apple.security.cs.allow-dyld-environment-variables",
    "com.apple.security.cs.allow-unsigned-executable-memory", "com.apple.security.get-task-allow",
  ])
  func withAnException(_ name: String) throws {
    let file = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString).plist")
    defer { try? FileManager.default.removeItem(at: file) }
    try PropertyListSerialization.data(fromPropertyList: [name: true], format: .xml, options: 0).write(to: file)
    try BuiltApp(options: ["--options", "runtime", "--entitlements", file.path])
      .expectRefusal("the program has entitlements: \(name)")
  }

  /// With an app around it that is as it was signed.
  @Test(arguments: ["Contents/Helpers/Other.app", "Contents/PlugIns/Polynet.app", "Contents/Helpers/More/Polynet.app"])
  func inAnotherPlace(_ place: String) throws {
    let app = try BuiltApp(at: place)
    try AppSignature.check(app.app)
    try app.expectRefusal("the program is not at ", at: place + "/Contents/MacOS/Polynet")
  }

  /// Without the app.
  @Test func alone() throws {
    let app = try BuiltApp()
    let copy = app.app.deletingLastPathComponent().appending(path: "Contents/Helpers/Polynet.app")
    try FileManager.default.createDirectory(at: copy.deletingLastPathComponent(), withIntermediateDirectories: true)
    try FileManager.default.copyItem(at: app.administrator, to: copy)
    try app.expectRefusal("cannot ", at: "../" + AppProgram.administrator.rawValue)
  }

  /// The kernel knows where it is, whatever it was called.
  @Test func throughALink() throws {
    let app = try BuiltApp()
    let link = app.app.deletingLastPathComponent().appending(path: "link")
    try FileManager.default.createSymbolicLink(at: link, withDestinationURL: AppProgram.administrator.file(in: app.app))
    #expect(try app.ask(at: "../link").text.hasPrefix("asked\n"))
  }
}
