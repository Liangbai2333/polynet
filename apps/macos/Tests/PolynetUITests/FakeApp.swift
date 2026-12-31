import AppKit
import PolynetFixtures
import SwiftUI
import Synchronization
import Testing

@testable import PolynetModel
@testable import PolynetUI

/// What the app has while the service comes and goes, and everything that it
/// shows meanwhile.
@MainActor
final class App {
  let mac: FakeMac
  let store: AppStore
  let service: Service
  let navigator: Navigator
  private(set) var history: [Shown] = []
  private(set) var notices: [ServiceNotice?] = []

  private var tasks: [Task<Void, Never>] = []
  private var windows: [NSWindow] = []

  convenience init(
    isInstalled: Bool = false, isRunning: Bool? = nil, networks: [Network] = [], patience: Duration = .seconds(5)
  ) async throws {
    let mac = FakeMac(
      isInstalled: isInstalled, isRunning: isRunning ?? isInstalled, status: Fixtures.status(networks))
    var pace = Service.Pace()
    pace.start = patience
    try await self.init(on: mac, pace: pace)
  }

  /// Opens the app on this Mac, on which it may have been open before.
  init(
    on mac: FakeMac, version: String = "v0.2.0", memory: FakeMemory = FakeMemory(), sheet: Sheet? = nil,
    pace: Service.Pace = Service.Pace()
  ) async throws {
    self.mac = mac
    navigator = Navigator(sheet: sheet)
    store = AppStore(daemon: mac, retryDelay: .milliseconds(1), patience: .milliseconds(30))
    service = Service(store: store, manager: mac, bundledVersion: version, pace: pace)
    watch()
    tasks = [
      Task { [store] in await store.run() },
      Task { [service] in await service.followSwitch() },
      Task { [service, navigator] in await service.updateAutomatically(memory: memory) { navigator.sheet != nil } },
    ]
    try await eventually { store.connection != .connecting }
    // The first is that nothing is known yet.
    try await eventually { history.count > 1 }
    history.removeFirst()
  }

  func stop() {
    for task in tasks { task.cancel() }
    for window in windows { window.contentView = nil }
  }

  /// Everything that the window and the panel would show from now on.
  private func watch() {
    let (shown, notice) = withObservationTracking {
      (Shown(store, service), ServiceNotice(service))
    } onChange: { [weak self] in
      Task { @MainActor in self?.watch() }
    }
    if shown != history.last { history.append(shown) }
    if notice != notices.last { notices.append(notice) }
  }

  func join(_ joining: Joining) -> Task<Joining.Outcome, Never> {
    if navigator.sheet == nil { navigator.sheet = .join(joining.form.kind) }
    return Task { await joining.run(in: store, service, navigator) { _ in true } }
  }

  /// Until the user is asked for the password.
  func question(_ count: Int = 1) async throws {
    try await eventually { mac.commands.count == count && service.isBusy }
  }

  /// Until the command runs.
  func enterPassword() async throws {
    mac.enterPassword()
    try await eventually { if case .running = service.activity { true } else { false } }
  }

  /// A window that is not on the screen, with this in it.
  func open(_ view: some View) -> NSWindow {
    let host = NSHostingView(rootView: view.environment(store).environment(service).environment(navigator))
    let window = NSWindow(
      contentRect: CGRect(x: 0, y: 0, width: 780, height: 520), styleMask: .borderless, backing: .buffered,
      defer: false)
    window.isReleasedWhenClosed = false
    window.contentView = host
    host.layoutSubtreeIfNeeded()
    windows.append(window)
    return window
  }

  func close(_ window: NSWindow) { window.contentView = nil }
}

@MainActor
func eventually(_ condition: () -> Bool, _ location: SourceLocation = #_sourceLocation) async throws {
  let end = ContinuousClock.now + .seconds(10)
  while !condition() {
    try #require(ContinuousClock.now < end, "never happened", sourceLocation: location)
    try await Task.sleep(for: .milliseconds(1))
  }
}

/// What the app remembers, also for the next one.
final class FakeMemory: UpdateMemory {
  private let version = Mutex<String?>(nil)

  var versionThatRan: String? {
    get { version.withLock { $0 } }
    set { version.withLock { $0 = newValue } }
  }
}
