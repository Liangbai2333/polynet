import Foundation
import PolynetAdministrator
import Testing

/// With a small app that is signed like the real one.
@Suite struct AppSignatureTests {
  private let app = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)/Polynet.app")
  private var contents: URL { app.appending(path: "Contents") }

  private func withApp(_ change: () throws -> Void) throws {
    let files = FileManager.default
    defer { try? files.removeItem(at: app.deletingLastPathComponent()) }
    for folder in ["MacOS", "Helpers", "Resources"] {
      try files.createDirectory(at: contents.appending(path: folder), withIntermediateDirectories: true)
    }
    let information = ["CFBundleExecutable": "Polynet", "CFBundleIdentifier": "io.example.test"]
    try PropertyListSerialization.data(fromPropertyList: information, format: .xml, options: 0)
      .write(to: contents.appending(path: "Info.plist"))
    try files.copyItem(atPath: "/usr/bin/true", toPath: contents.path + "/MacOS/Polynet")
    try files.copyItem(atPath: "/usr/bin/false", toPath: contents.path + "/Helpers/polynet")
    try Data("yellow".utf8).write(to: contents.appending(path: "Resources/icon"))
    try sign(contents.appending(path: "Helpers/polynet"))
    try sign(app)
    try change()
  }

  @Test func complete() throws {
    try withApp { try AppSignature.check(app) }
  }

  @Test(arguments: ["Helpers/polynet", "MacOS/Polynet", "Resources/icon", "Info.plist"])
  func aFileThatWasChanged(_ name: String) throws {
    try withApp {
      let file = contents.appending(path: name)
      var data = try Data(contentsOf: file)
      data[data.count / 2] ^= 1
      try data.write(to: file)
      #expect(throws: AppSignature.Broken.self) { try AppSignature.check(app) }
    }
  }

  /// Signed again, so it is only wrong as a part of this app.
  @Test func anotherProgramInTheApp() throws {
    try withApp {
      let program = contents.appending(path: "Helpers/polynet")
      try FileManager.default.removeItem(at: program)
      try FileManager.default.copyItem(atPath: "/bin/echo", toPath: program.path)
      try sign(program)
      #expect(throws: AppSignature.Broken.self) { try AppSignature.check(app) }
    }
  }

  @Test func aProgramThatWasDeleted() throws {
    try withApp {
      try FileManager.default.removeItem(at: contents.appending(path: "Helpers/polynet"))
      #expect(throws: AppSignature.Broken.self) { try AppSignature.check(app) }
    }
  }
}
