import Foundation
import PolynetModel

/// Finds this version and never gets further with it than to a step.
@MainActor
public final class FakeAppUpdater: AppUpdater {
  public var place: AppPlace
  private let version: String?
  private let step: AppUpdate.Step?

  public init(version: String? = nil, place: AppPlace = .replaceable, step: AppUpdate.Step? = nil) {
    self.version = version
    self.place = place
    self.step = step
  }

  public func newestVersion() async throws -> String? { version }

  public func install(
    progress: @escaping (AppUpdate.Step) -> Void, untilItMayQuit: @escaping () async -> Void
  ) async -> String {
    guard let step else { return "SUSparkleErrorDomain 2001: The connection was lost." }
    progress(step)
    try? await Task.sleep(for: .seconds(3600))
    return ""
  }
}

/// Forgets everything with the app.
public final class FakeAppUpdateMemory: AppUpdateMemory, @unchecked Sendable {
  public var checksAutomatically: Bool?
  public var lastCheck: Date?
  public var newestVersion: String?

  public init(checksAutomatically: Bool? = nil, newestVersion: String? = nil) {
    self.checksAutomatically = checksAutomatically
    self.newestVersion = newestVersion
  }
}
