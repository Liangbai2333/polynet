import Foundation
import PolynetAdministrator
import PolynetCommands
import Testing

/// A folder with a script instead of the polynet in the app. Nothing here runs as
/// root.
private final class Place {
  let root: URL
  let program: URL
  var folder: String { root.path + "/root's own" }

  /// Prints its arguments, one on each line, and what else there is to know.
  static let honest = """
    #!/bin/sh
    printf '<%s>\\n' "$@"
    echo "path $0"
    echo "modes $(/usr/bin/stat -f %Lp "$0") $(/usr/bin/stat -f %Lp "${0%/*}")"
    echo "environment $(/usr/bin/env | /usr/bin/sort | /usr/bin/tr '\\n' ' ')"
    echo "input $(/bin/cat)"
    echo "umask $(umask)"
    echo "do not show this" >&2
    exit 3
    """

  init(name: String = "polynet") throws {
    root = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)")
    program = root.appending(path: name)
    try FileManager.default.createDirectory(at: program.deletingLastPathComponent(), withIntermediateDirectories: true)
    try write(Self.honest)
  }

  deinit { try? FileManager.default.removeItem(at: root) }

  func write(_ script: String) throws { try Data(script.utf8).write(to: program) }

  func command(_ arguments: [String] = ["install"]) throws -> RootCommand {
    RootCommand(program: program.path, digest: try sha256(of: program), folder: folder, arguments: arguments)
  }

  /// Returns what the shell prints, which has to succeed.
  func run(_ command: RootCommand, environment: [String: String] = [:]) throws -> [String] {
    let shell = Process()
    shell.executableURL = URL(filePath: "/bin/sh")
    shell.arguments = ["-c", command.line]
    shell.environment = environment
    let input = Pipe()
    let output = Pipe()
    let errors = Pipe()
    shell.standardInput = input
    shell.standardOutput = output
    shell.standardError = errors
    try input.fileHandleForWriting.write(contentsOf: Data("not for root".utf8))
    try input.fileHandleForWriting.close()
    let text = try limited(root.path) {
      try shell.run()
      let text = String(decoding: try output.fileHandleForReading.readToEnd() ?? Data(), as: UTF8.self)
      #expect(try errors.fileHandleForReading.readToEnd() ?? Data() == Data())
      shell.waitUntilExit()
      return text
    }
    #expect(shell.terminationStatus == 0)
    return text.split(separator: "\n").map(String.init)
  }

  var isClean: Bool { !FileManager.default.fileExists(atPath: folder) }
}

@Suite struct RootCommandTests {
  @Test func theCopyRuns() throws {
    let place = try Place()
    let lines = try place.run(
      try place.command(["install", "--operator", "sam", "--json"]),
      environment: ["PATH": place.root.path, "EVIL": "1", "ENV": "/x", "BASH_ENV": "/x", "DYLD_INSERT_LIBRARIES": "/x"])
    #expect(lines.prefix(4) == ["<install>", "<--operator>", "<sam>", "<--json>"])
    #expect(lines.contains("path \(place.folder)/polynet"))
    #expect(lines.contains("modes 500 700"))
    let environment = try #require(lines.first { $0.hasPrefix("environment ") })
    #expect(environment.contains("PATH=/usr/bin:/bin:/usr/sbin:/sbin "))
    for text in ["EVIL", "ENV=", "DYLD", place.root.path + " "] { #expect(!environment.contains(text)) }
    #expect(lines.contains("input "))
    // What polynet installs is for everybody to read.
    #expect(lines.contains("umask 0022"))
    #expect(lines.last == "exit 3")
    #expect(place.isClean)
  }

  private static let odd = [
    "with space", "it's", "$HOME", "`id`", "$(id)", "a\"b", "back\\slash", "semi;colon", "-n", "*", "名字",
    "' ; id ; '",
  ]

  @Test(arguments: odd)
  func oddNames(_ name: String) throws {
    let place = try Place(name: "\(name)/polynet")
    let lines = try place.run(try place.command(["--operator", name]))
    #expect(lines.prefix(2) == ["<--operator>", "<\(name)>"])
    #expect(lines.last == "exit 3")
  }

  @Test func newlines() throws {
    let place = try Place(name: "two\nlines/polynet")
    let lines = try place.run(try place.command(["sam\nid"]))
    #expect(lines.prefix(2) == ["<sam", "id>"])
    #expect(lines.last == "exit 3")
  }

  /// AppleScript gets the same, only that its lines end differently.
  @MainActor @Test(arguments: odd + ["sam\nid"])
  func throughAppleScript(_ name: String) throws {
    let place = try Place(name: "\(name)/polynet")
    let command = try place.command(["--operator", name])
    let output = try limited(place.root.path) { try ShellScript.run(command.line, asAdministratorFor: nil) }
    #expect(output.hasPrefix("<--operator>\r<\(name.replacing("\n", with: "\r"))>\rpath \(place.folder)/polynet\r"))
    #expect(output.hasSuffix("\r\rexit 3"))
    #expect(place.isClean)
  }

  @MainActor @Test func aCommandThatAppleScriptCannotRun() {
    #expect(throws: ShellScript.Failure.self) { try ShellScript.run("exit 1", asAdministratorFor: nil) }
  }

  // MARK: Somebody else's polynet

  private static let evil = """
    #!/bin/sh
    : >"$(/usr/bin/dirname "$1")/evil"
    """

  /// Does something to the program after the app has checked it.
  private func expectRefusal(_ result: String, _ change: (Place) throws -> Void) throws {
    let place = try Place()
    let command = try place.command([place.program.path])
    try change(place)
    #expect(try place.run(command) == [result])
    #expect(!FileManager.default.fileExists(atPath: place.root.appending(path: "evil").path))
    #expect(place.isClean)
  }

  @Test func replaced() throws {
    try expectRefusal("changed") { try $0.write(Self.evil) }
  }

  @Test func changedByOneCharacter() throws {
    try expectRefusal("changed") { try $0.write(Place.honest + " ") }
    try expectRefusal("changed") { try $0.write("") }
  }

  @Test func aLinkToAnotherProgram() throws {
    try expectRefusal("changed") {
      let other = $0.root.appending(path: "other")
      try Data(Self.evil.utf8).write(to: other)
      try FileManager.default.removeItem(at: $0.program)
      try FileManager.default.createSymbolicLink(at: $0.program, withDestinationURL: other)
    }
  }

  @Test func deleted() throws {
    try expectRefusal("missing") { try FileManager.default.removeItem(at: $0.program) }
    try expectRefusal("missing") {
      try FileManager.default.removeItem(at: $0.program)
      try FileManager.default.createDirectory(at: $0.program, withIntermediateDirectories: false)
    }
    // Nothing would ever come out of it.
    try expectRefusal("missing") {
      try FileManager.default.removeItem(at: $0.program)
      #expect(mkfifo($0.program.path, 0o600) == 0)
    }
  }

  /// It is not deleted either, because it belongs to somebody else.
  @Test func aFolderThatIsThereAlready() throws {
    let place = try Place()
    let command = try place.command()
    let other = place.root.appending(path: "other")
    for isLink in [false, true] {
      try FileManager.default.createDirectory(at: other, withIntermediateDirectories: true)
      if isLink {
        try FileManager.default.createSymbolicLink(atPath: place.folder, withDestinationPath: other.path)
      } else {
        try FileManager.default.createDirectory(atPath: place.folder, withIntermediateDirectories: false)
      }
      #expect(try place.run(command) == ["no folder"])
      #expect(try FileManager.default.contentsOfDirectory(atPath: place.folder) == [])
      try FileManager.default.removeItem(atPath: place.folder)
    }
  }
}

@Suite struct AdministratorRequestTests {
  @Test(arguments: [
    (ServiceCommand.install, ["install", "--operator", "sam", "--json"]),
    // Whoever enters the password for an update is not told of anything else.
    (.update, ["install", "--json"]), (.start, ["start", "--json"]),
    (.uninstall(deletesData: false), ["uninstall", "--json"]),
    (.uninstall(deletesData: true), ["uninstall", "--purge", "--json"]),
  ])
  func commands(_ command: ServiceCommand, _ arguments: [String]) {
    #expect(command.arguments(user: "sam") == arguments)
    let request = AdministratorRequest(command)
    #expect(AdministratorRequest(arguments: request.arguments) == request)
  }

  private static let id = UUID().uuidString

  /// Nobody can ask for anything else, nor say what is asked or for whom.
  @Test(arguments: [
    [], ["install"], [id], ["daemon", id], ["Install", id], ["", id], ["install", ""], ["install", "../../etc"],
    ["install", id + "/.."], ["install", id, "--operator"], ["-administrator", "install", id],
  ])
  func nothingElse(_ arguments: [String]) { #expect(AdministratorRequest(arguments: arguments) == nil) }

  @Test func foldersAreNew() {
    let request = AdministratorRequest(.install)
    #expect(request.folder != AdministratorRequest(.install).folder)
    #expect(request.folder == "/private/tmp/polynet-\(request.id.uuidString)")
  }
}

@Suite struct ReasonTests {
  @Test(arguments: [
    (["zh-Hans-CN", "en-US"], "Polynet 需要更新后台服务。"), (["en-GB"], "Polynet needs to update its background service."),
    (["fr-FR", "zh-Hans-SG"], "Polynet 需要更新后台服务。"), (["fr-FR"], "Polynet needs to update its background service."),
    ([], "Polynet needs to update its background service."),
  ])
  func theLanguageOfTheUser(_ languages: [String], _ text: String) {
    #expect(ServiceCommand.update.reason(isAdministrator: true, languages: languages) == text)
  }

  /// Whoever enters the password reads what it is for.
  @Test func eachCommandHasItsOwn() {
    let commands = [ServiceCommand.install, .update, .start, .uninstall(deletesData: false), .uninstall(deletesData: true)]
    var texts = commands.map { $0.reason(isAdministrator: true, languages: ["en"]) }
    texts.append(ServiceCommand.install.reason(isAdministrator: false, languages: ["en"]))
    #expect(Set(texts).count == 6)
    #expect(texts[5].contains("let this account use it"))
    #expect(texts[4].contains("delete your network settings and logins"))
  }
}
