import Foundation
import Testing

/// Waits for processes that a test has started. All of them have its folder in
/// their arguments, "/private/tmp/polynet-test-ID". A test that hangs has failed,
/// and nobody waits for it: this ends them after a minute.
func limited<T>(_ arguments: String, _ location: SourceLocation = #_sourceLocation, _ body: () throws -> T) throws -> T {
  let folder = String(try #require(arguments.firstMatch(of: /polynet-test-[0-9A-F-]{36}/), sourceLocation: location).0)
  let end = DispatchWorkItem {
    _ = try? Process.run(URL(filePath: "/usr/bin/pkill"), arguments: ["-KILL", "-f", folder])
  }
  let limit = 60
  let start = ContinuousClock.now
  DispatchQueue.global().asyncAfter(deadline: .now() + .seconds(limit), execute: end)
  defer {
    end.cancel()
    #expect(.now - start < .seconds(limit), "it had to be ended", sourceLocation: location)
  }
  return try body()
}

/// Returns what a program prints. It has to succeed.
@discardableResult
func output(of program: String, _ arguments: [String], environment: [String: String]? = nil) throws -> String {
  let process = Process()
  process.executableURL = URL(filePath: program)
  process.arguments = arguments
  if let environment { process.environment = environment }
  let output = Pipe()
  process.standardOutput = output
  process.standardError = FileHandle.nullDevice
  let text = try limited(([program] + arguments).joined(separator: " ")) {
    try process.run()
    let text = String(decoding: try output.fileHandleForReading.readToEnd() ?? Data(), as: UTF8.self)
    process.waitUntilExit()
    return text
  }
  try #require(process.terminationStatus == 0, "\(program) \(arguments)")
  return text
}

/// Signs a program or an app without a certificate, as Xcode does.
func sign(_ file: URL, _ options: [String] = []) throws {
  try output(of: "/usr/bin/codesign", ["--force", "--sign", "-"] + options + [file.path])
}

/// Compiles sources of the app, by their paths in the package, and others into
/// one program. All of it is one module here.
func compile(_ paths: [String], _ others: [String: String], to program: URL, _ options: [String] = []) throws {
  let files = FileManager.default
  let package = URL(filePath: #filePath).appending(path: "../../..").standardized
  let folder = program.deletingLastPathComponent().appending(path: "sources-\(UUID().uuidString)")
  try files.createDirectory(at: folder, withIntermediateDirectories: true)
  defer { try? files.removeItem(at: folder) }
  var sources = others
  for path in paths {
    let text = try String(contentsOf: package.appending(path: path), encoding: .utf8)
    let name = path.split(separator: "/").last.map(String.init)!
    sources[name] = text.split(separator: "\n", omittingEmptySubsequences: false)
      .filter { !$0.hasPrefix("import Polynet") }.joined(separator: "\n")
  }
  for (name, text) in sources { try Data(text.utf8).write(to: folder.appending(path: name)) }
  try output(
    of: "/usr/bin/xcrun",
    ["swiftc", "-swift-version", "6", "-o", program.path] + options + sources.keys.sorted().map { folder.path + "/" + $0 })
}
