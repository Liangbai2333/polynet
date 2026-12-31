import Foundation
import PolynetModel
import Testing

@testable import PolynetAPI

@Suite struct AppPlaceTests {
  private let folder = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)")

  /// Where an app is that only has a folder. The test may take away the right to
  /// change things.
  private func place(
    at path: String, for user: uid_t = geteuid(), _ change: (URL) -> Int32 = { _ in 0 }
  ) throws -> AppPlace {
    let files = FileManager.default
    let app = folder.appending(path: path)
    defer {
      for file in [folder, app.deletingLastPathComponent(), app] { chmod(file.path, 0o755) }
      try? files.removeItem(at: folder)
    }
    try files.createDirectory(at: app, withIntermediateDirectories: true)
    try #require(change(app) == 0)
    return AppPlace(of: app, for: user)
  }

  @Test func theUserCanChangeIt() throws {
    #expect(try place(at: "Applications/Polynet.app") == .replaceable)
  }

  @Test func theUserCannotChangeItsFolder() throws {
    let place = try place(at: "Applications/Polynet.app") { chmod($0.deletingLastPathComponent().path, 0o555) }
    #expect(place == .fixed)
  }

  @Test func theUserCannotChangeTheApp() throws {
    let place = try place(at: "Applications/Polynet.app") { chmod($0.path, 0o555) }
    #expect(place == .fixed)
  }

  /// Even if this user may write to it: Sparkle would want to give it back.
  @Test func itIsSomebodyElses() throws {
    #expect(try place(at: "Applications/Polynet.app", for: geteuid() + 1) == .fixed)
  }

  /// Sparkle's installer would run as root as well.
  @Test func theUserIsRoot() throws {
    #expect(try place(at: "Applications/Polynet.app", for: 0) == .fixed)
    #expect(try place(at: "AppTranslocation/0A1B/d/Polynet.app", for: 0) == .fixed)
  }

  @Test func itWasNeverMoved() throws {
    #expect(try place(at: "AppTranslocation/0A1B/d/Polynet.app") == .notMoved)
    // Like a disk image, the volume of the system cannot be changed.
    #expect(AppPlace(of: URL(filePath: "/System/Applications/Calculator.app")) == .notMoved)
  }

  @Test func itIsGone() { #expect(AppPlace(of: folder.appending(path: "Polynet.app")) == .fixed) }
}
