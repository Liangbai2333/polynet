import Foundation
import PolynetCommands
import Testing

/// What an administrator pastes into Terminal, which must not do anything else.
@Suite struct ShellTests {
  private static let names = [
    "sam", "sam.smith-2_b", "Sam Smith", "O'Brien", "''", "sam\"s", #"OFFICE\sam"#, #"sam\"#, #"OFFICE\Sam Smith"#, "李雷", "李 雷",
    "$HOME", "$(touch x)", "`touch x`", "a;touch x", "a&touch x", "a|touch x", "a>x", "a' ; touch x ; '", "a\" ; touch x ; \"",
    "~", "*", "!!", "a!b", "#a", "-a", "{a,b}", "[a]", "=ls", "a\u{00a0}b",
  ]

  /// Interactive, as when it is pasted: these also replace what begins with "!".
  /// One shell runs all commands, and apart from the threads of the other tests,
  /// some of which measure time.
  @Test(arguments: [["/bin/zsh", "-f", "-i"], ["/bin/bash", "--norc", "--noprofile", "-i"]])
  func theShellTakesTheNameAsItIs(_ shell: [String]) async throws {
    let folder = FileManager.default.temporaryDirectory.appending(path: "polynet-\(UUID().uuidString)")
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: folder) }
    let commands = try Self.names.map { try #require(Shell.commandToAllow(user: $0)) }
    let script = "sudo() { printf '<%s>' \"$@\"; echo; }\n" + commands.joined(separator: "\n") + "\nexit\n"
    let said = try await withCheckedThrowingContinuation { continuation in
      DispatchQueue.global().async { continuation.resume(with: Result { try Self.run(shell, script, in: folder) }) }
    }
    for (name, command) in zip(Self.names, commands) {
      #expect(said.contains("<polynet><install><--operator><\(name)>\n"), "\(command)")
    }
    #expect(said.split(separator: "<polynet>").count == Self.names.count + (said.hasPrefix("<polynet>") ? 0 : 1))
    #expect(try FileManager.default.contentsOfDirectory(atPath: folder.path).filter { !$0.hasPrefix(".") }.isEmpty)
  }

  /// What the shell prints.
  private static func run(_ shell: [String], _ script: String, in folder: URL) throws -> String {
    let process = Process()
    process.executableURL = URL(filePath: shell[0])
    process.arguments = Array(shell.dropFirst())
    process.currentDirectoryURL = folder
    process.environment = [
      "HOME": folder.path, "PATH": "/usr/bin:/bin", "LC_ALL": "en_US.UTF-8", "HISTFILE": "/dev/null",
    ]
    let (input, output) = (Pipe(), Pipe())
    (process.standardInput, process.standardOutput, process.standardError) = (input, output, FileHandle.nullDevice)
    try process.run()
    try input.fileHandleForWriting.write(contentsOf: Data(script.utf8))
    try input.fileHandleForWriting.close()
    let said = String(decoding: try output.fileHandleForReading.readToEnd() ?? Data(), as: UTF8.self)
    process.waitUntilExit()
    return said
  }

  @Test func quotesOnlyWhereTheyAreNeeded() {
    #expect(Shell.commandToAllow(user: "sam.smith-2_b") == "sudo polynet install --operator sam.smith-2_b")
    #expect(Shell.commandToAllow(user: "O'Brien") == #"sudo polynet install --operator 'O'\''Brien'"#)
  }

  /// Nobody can see what these do, or a terminal takes them for a key.
  @Test(arguments: ["", "a\nb", "a\rtouch x\r", "a\u{1b}[31m", "a\u{7f}", "a\u{202e}b", "a\u{200b}b", "a\u{2028}b"])
  func namesWithoutACommand(_ name: String) { #expect(Shell.commandToAllow(user: name) == nil) }
}
