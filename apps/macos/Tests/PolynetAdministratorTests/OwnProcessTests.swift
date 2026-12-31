import Darwin.crt_externs
import Foundation
import PolynetProcess
import Testing

/// The environment as the next program gets it.
private var environment: [String] {
  var texts: [String] = []
  var next = _NSGetEnviron().pointee!
  while let text = next.pointee {
    texts.append(String(cString: text))
    next += 1
  }
  return texts
}

@Suite struct OwnProcessTests {
  /// In a process of its own, because the other tests need theirs.
  @Test func nothingOfTheCallerIsLeft() async {
    await #expect(processExitsWith: .success) {
      let odd: [[UInt8]] = [
        Array("EVIL=1".utf8), Array("EVIL=2".utf8), Array("DYLD_INSERT_LIBRARIES=/x".utf8), Array("EMPTY=".utf8),
        // Not text, no equals sign, no name.
        Array("VALUE=".utf8) + [0xff], [0x42, 0xff] + Array("AD=1".utf8), Array("nothing".utf8), Array("=1".utf8),
        [],
      ]
      let texts = UnsafeMutablePointer<UnsafeMutablePointer<CChar>?>.allocate(capacity: odd.count + 1)
      for (index, text) in odd.enumerated() { texts[index] = strdup(text.map(CChar.init(bitPattern:)) + [0]) }
      texts[odd.count] = nil
      _NSGetEnviron().pointee = texts
      #expect(environment.count == odd.count)
      #expect(chdir("/usr/bin") == 0)

      OwnProcess.forgetCaller()
      #expect(environment == [])
      #expect(FileManager.default.currentDirectoryPath == "/")
      // It can have a new one.
      setenv("GOOD", "1", 1)
      #expect(environment == ["GOOD=1"])
    }
  }
}

/// With a small app that says what it finds out about itself.
@Suite struct OwnAppTests {
  private static let source = """
    import Foundation

    print(Bundle.main.bundlePath)
    do {
      print(try OwnProcess.program().path)
      print(try OwnProcess.app().path)
      print(try AppSignature.checkSelf(as: .app).path)
    } catch {
      print(error)
    }
    """

  /// Returns the lines that the app prints, and where it was.
  private func run(
    options: [String], environment: [String: String] = [:]
  ) throws -> (lines: [String], app: String) {
    let folder = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)")
    let app = folder.appending(path: "Polynet.app")
    defer { try? FileManager.default.removeItem(at: folder) }
    let contents = app.appending(path: "Contents")
    try FileManager.default.createDirectory(at: contents.appending(path: "MacOS"), withIntermediateDirectories: true)
    let information = ["CFBundleExecutable": "Polynet", "CFBundleIdentifier": "io.example.test"]
    try PropertyListSerialization.data(fromPropertyList: information, format: .xml, options: 0)
      .write(to: contents.appending(path: "Info.plist"))
    let program = folder.appending(path: "Polynet")
    try compile(
      ["Sources/PolynetProcess/OwnProcess.swift", "Sources/PolynetAdministrator/AppSignature.swift"],
      ["main.swift": Self.source], to: program)
    try FileManager.default.moveItem(at: program, to: contents.appending(path: "MacOS/Polynet"))
    try sign(app, options)
    let text = try output(of: contents.path + "/MacOS/Polynet", [], environment: environment)
    return (text.split(separator: "\n").map(String.init), app.path)
  }

  @Test func hardened() throws {
    let (lines, app) = try run(options: ["--options", "runtime"])
    #expect(lines.dropFirst() == [app + "/Contents/MacOS/Polynet", app, app])
  }

  /// Then any library can be loaded into it, and the variables of the loader and
  /// of CoreFoundation have an effect.
  @Test func notHardened() throws {
    let other = "/System/Applications/Calculator.app"
    let (lines, app) = try run(
      options: [], environment: ["CFProcessPath": other + "/Contents/MacOS/Calculator"])
    // Or else this shows nothing.
    #expect(lines.first == other)
    #expect(lines.dropFirst() == [app + "/Contents/MacOS/Polynet", app, "the program has no hardened runtime"])
  }
}
