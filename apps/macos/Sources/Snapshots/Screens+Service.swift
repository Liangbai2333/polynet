import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

/// The menu bar panel and everything about the background service.
extension Screens {
  @MainActor static var service: [Screen] {
    typealias F = Fixtures
    var old = F.status()
    old.version = "v0.1.0"
    var failedBefore = old
    failedBefore.failedUpdate = FailedUpdate(
      version: "v0.2.0", problems: [Problem(code: "service_start_failed")], detail: "It did not answer.")
    let interrupted = ServiceFailure(.interrupted, detail: "", state: .running)
    let busy = ServiceFailure(.problems([Problem(code: Problem.serviceBusy)]), detail: "", state: .running)
    let unknown = ServiceFailure(.noResult, detail: "Its result is not known.", state: .unknown)
    let failed = Service.Activity.failed(.update, F.startFailed(.running))
    let changed = ServiceFailure(.programChanged, detail: "changed")
    let refused = ServiceFailure(
      .problems([Problem(code: "service_refused", params: ["detail": "Bootstrap failed: 5"])]),
      detail: "Bootstrap failed: 5", state: .notInstalled)
    let left = ServiceFailure(
      .problems([Problem(code: "data_not_deleted", params: ["path": "/Library/Application Support/Polynet"])]),
      detail: "permission denied", state: .notInstalled)
    let devices = ["home", "corp"].map { Problem(code: "device_not_removed", params: ["network": $0]) }
    return [
      .panel("1.1-usual"),
      .panel("1.2-paused", FakeDaemon(status: F.status([F.home, F.corp, F.Other.labPaused]))),
      .panel(
        "1.3-cannot-connect",
        FakeDaemon(status: F.status([F.home, F.corp, F.lab, F.Other.workshopCannotConnect]))),
      .panel("1.4-login", FakeDaemon(status: F.status([F.home, F.Other.corpLoginExpired, F.lab]))),
      .panel("1.5-offline", FakeDaemon(status: F.offline)),
      .panel("1.6-search", query: "na"),
      .panel("1.7-search-nothing", query: "printer"),
      .panel("1.8-many", FakeDaemon(status: F.status(F.manyNetworks))),
      .panel("1.x-servers", FakeDaemon(status: F.status([F.Other.servers]))),
      .panel("1.x-servers-search", FakeDaemon(status: F.status([F.Other.servers])), query: "us"),
      .panel("1.9-updating", activity: .running(.update)),
      .panel("7.1-first-use", connection: .lost(.unreachable), isInstalled: false),
      .panel("7.3-stopped-panel", connection: .lost(.unreachable)),
      .window("7.4-stopped", connection: .lost(.unreachable)),
      .window("7.11-turned-off", connection: .lost(.unreachable), isTurnedOff: true),
      .panel("7.11-turned-off-panel", connection: .lost(.unreachable), isTurnedOff: true),
      .window("7.12-turned-off-running", isTurnedOff: true),
      .window("7.12-turned-off-many", FakeDaemon(status: F.status(F.manyNetworks)), isTurnedOff: true),
      .panel("7.5-not-allowed-panel", connection: .lost(.notAllowed)),
      .window("7.6-not-allowed", connection: .lost(.notAllowed)),
      .window("7.6-not-allowed-long-name", connection: .lost(.notAllowed), userName: "Samantha Smith-O'Brien of the Office"),
      .window("7.6-not-allowed-without-command", connection: .lost(.notAllowed), userName: ""),
      .window("7.10-misconfigured", connection: .lost(.misconfigured(F.mistakes))),
      .window("7.10-misconfigured-once", connection: .lost(.misconfigured(Array(F.mistakes.prefix(1))))),
      .panel("7.10-misconfigured-panel", connection: .lost(.misconfigured(F.mistakes))),
      .screen("7.8-choice-standard-account", size: MainWindow.size, isInstalled: false) {
        WelcomePage(installsService: true, isAdministrator: false, isChoosing: true)
          .background(Color(nsColor: .textBackgroundColor))
      },
      .window("8.1-installing", connection: .lost(.unreachable), activity: .running(.install)),
      .panel("8.1-installing-panel", connection: .lost(.unreachable), activity: .running(.install)),
      .window(
        "8.2-install-failed", connection: .lost(.unreachable),
        activity: .failed(.install, F.startFailed(.notInstalled))),
      .panel(
        "8.2-install-failed-panel", connection: .lost(.unreachable),
        activity: .failed(.install, F.startFailed(.notInstalled))),
      .window("8.2-install-refused", connection: .lost(.unreachable), activity: .failed(.install, refused)),
      .window("8.2-app-changed", connection: .lost(.unreachable), activity: .failed(.install, changed)),
      .window("8.3-update", FakeDaemon(status: old)),
      .window("8.3-update-failed-before", FakeDaemon(status: failedBefore)),
      .window("8.4-updating", FakeDaemon(status: old), activity: .running(.update)),
      .window("8.5-update-failed", FakeDaemon(status: old), activity: failed),
      .window("8.5-update-interrupted", FakeDaemon(status: old), activity: .failed(.update, interrupted)),
      .window("8.5-update-busy", FakeDaemon(status: old), activity: .failed(.update, busy)),
      .uninstall("8.7-uninstall"),
      .uninstall(
        "8.7-uninstall-failed",
        activity: .failed(
          .uninstall(deletesData: false), ServiceFailure(.problems([Problem(code: "service_busy")]), detail: "busy"))),
      .uninstall("8.8-uninstalling", activity: .running(.uninstall(deletesData: false))),
      .uninstalled("8.9-uninstalled", .uninstalled(deletedData: false, warnings: [], failure: nil)),
      .uninstalled("8.9-uninstalled-with-data", .uninstalled(deletedData: true, warnings: devices, failure: nil)),
      .uninstalled("8.9-data-is-left", .uninstalled(deletedData: false, warnings: [], failure: left)),
      .panel(
        "8.9-uninstalled-panel", connection: .lost(.unreachable),
        activity: .uninstalled(deletedData: false, warnings: [], failure: nil), isInstalled: false),
      .window("8.10-outdated", connection: .lost(.outdated)),
      .window("8.11-updating-page", connection: .lost(.outdated), activity: .running(.update)),
      .panel("8.12-outdated-panel", connection: .lost(.outdated)),
      .window("8.13-starting", connection: .lost(.unreachable), activity: .running(.start)),
      .window("8.14-update-failed-page", connection: .lost(.outdated), activity: failed),
      .window(
        "8.14-update-failed-stopped", connection: .lost(.unreachable),
        activity: .failed(.update, F.startFailed(.stopped))),
      .window("8.14-update-unknown", connection: .lost(.unreachable), activity: .failed(.update, unknown)),
      .panel("8.15-error-panel", connection: .lost(.failed("internalError: The stream was reset."))),
      .window("8.16-many", FakeDaemon(status: F.status(F.manyNetworks))),
      .window("8.17-start-failed", connection: .lost(.unreachable), activity: .failed(.start, F.startFailed(.failing))),
      .panel(
        "8.17-start-failed-panel", connection: .lost(.unreachable), activity: .failed(.start, F.startFailed(.failing))),
    ]
  }
}

extension Screen {
  static func panel(
    _ name: String, _ daemon: FakeDaemon = FakeDaemon(), connection: AppStore.Connection? = nil,
    activity: Service.Activity = .idle, isInstalled: Bool = true, isTurnedOff: Bool = false, query: String = ""
  ) -> Screen {
    screen(
      name, daemon, connection: connection, activity: activity, isInstalled: isInstalled, isTurnedOff: isTurnedOff
    ) {
      PanelView(query: query) {}
    }
  }

  static func uninstall(_ name: String, activity: Service.Activity = .idle) -> Screen {
    // The sheet forgets what went wrong when it closes.
    screen(name) {
      Fresh {
        SheetContent(sheet: .uninstall)
          .background(Color(nsColor: .windowBackgroundColor))
          .environment(
            Service(
              store: AppStore(daemon: FakeDaemon()), manager: FakeServiceManager(), bundledVersion: "v0.2.0",
              activity: activity))
      }
    }
  }

  static func uninstalled(_ name: String, _ activity: Service.Activity) -> Screen {
    screen(name, size: MainWindow.size, connection: .lost(.unreachable), activity: activity, isInstalled: false) {
      MainWindow()
    }
  }
}
