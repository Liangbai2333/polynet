import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

/// How far an app has got with its updates. Without one it has none.
@MainActor
struct Update {
  var updater = FakeAppUpdater()
  var memory = FakeAppUpdateMemory(checksAutomatically: true)
  var isStarted = false

  static func available(_ version: String = "0.3.0", place: AppPlace = .replaceable) -> Update {
    Update(updater: FakeAppUpdater(place: place), memory: FakeAppUpdateMemory(newestVersion: version))
  }

  static func started(_ step: AppUpdate.Step?) -> Update {
    Update(updater: FakeAppUpdater(step: step), memory: FakeAppUpdateMemory(newestVersion: "0.3.0"), isStarted: true)
  }

  func model(_ store: AppStore, _ service: Service, _ navigator: Navigator) -> AppUpdate {
    let update = AppUpdate(of: "0.2.0", by: updater, memory: memory, store: store, service: service) {
      navigator.sheet != nil
    }
    if isStarted { Task { await update.install() } }
    return update
  }
}

/// What the app says about its own version.
extension Screens {
  @MainActor static var updates: [Screen] {
    typealias F = Fixtures
    var old = F.status()
    old.version = "v0.1.0"
    let many = FakeDaemon(status: F.status(F.manyNetworks))
    return [
      .window("9.1-question", update: Update(memory: FakeAppUpdateMemory())),
      .window("9.2-available", update: .available()),
      .window("9.2-available-many", many, update: .available("10.20.30")),
      .window("9.3-cannot-be-replaced", update: .available(place: .fixed)),
      .window("9.4-not-moved", update: .available(place: .notMoved)),
      .window("9.5-downloading-begins", update: .started(.downloading(nil))),
      .window("9.5-downloading", update: .started(.downloading(0.4))),
      .window("9.6-installing", update: .started(.installing)),
      .window("9.7-failed", update: .started(nil)),
      .window("9.8-service-first", FakeDaemon(status: old), update: .available()),
      .window("9.9-stopped", connection: .lost(.unreachable), update: .available()),
      .window("9.9-welcome", FakeDaemon(status: F.status([])), update: .available()),
      .window("9.9-welcome-does-not-ask", FakeDaemon(status: F.status([])), update: Update(memory: FakeAppUpdateMemory())),
      .window("9.9-busy", activity: .running(.start), update: .available()),
    ]
  }
}
