import PolynetCommands
import PolynetFixtures
import SwiftUI
import Testing

@testable import PolynetModel
@testable import PolynetUI

private let installing = Shown.service(.installing)
private let failure = Fixtures.startFailed(.notInstalled)

@MainActor
@Suite(.timeLimit(.minutes(1))) struct InstallingTests {
  @Test func aNetworkIsJoinedAfterTheInstallation() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()
    // Nothing changes on the screen while the user is asked.
    #expect(Shown(app.store, app.service) == .welcome)
    try await app.enterPassword()
    #expect(app.mac.calls.isEmpty)
    // It runs, but it is not known yet that this account may use it.
    app.mac.startDaemon(refusal: .notAllowed)
    try await eventually { app.store.connection == .lost(.notAllowed) }
    app.mac.startDaemon()
    try await eventually { app.store.status != nil }
    #expect(app.mac.calls.isEmpty)
    app.mac.finish()

    #expect(await outcome.value == .joined("workshop"))
    #expect(app.mac.commands == [.install])
    #expect(app.mac.calls == ["add workshop"])
    #expect(app.navigator.page == .network("workshop"))
    #expect(app.navigator.sheet == nil)
    // Or the next sheet would open with this form, which is done.
    #expect(app.service.joining == nil)
    #expect(joining.form.secret.isEmpty)
    #expect(app.service.activity == .idle)
    try await eventually { if case .networks = app.history.last { true } else { false } }
    #expect(app.history.count == 3, "\(app.history)")
    #expect(app.history.prefix(2) == [.welcome, installing])
  }

  /// The page to log in on opens over the window, which has nothing else to show.
  @Test func aTailnetNeedsItsSheetAfterTheInstallation() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.tailscaleForm("friends"))
    let outcome = app.join(joining)
    try await app.question()
    try await app.enterPassword()
    #expect(Shown(app.store, app.service).hidesSheets)
    app.mac.startDaemon()
    app.mac.finish()
    try await eventually { app.mac.calls == ["add friends", "login friends"] }
    #expect(app.service.activity == .idle)
    #expect(!Shown(app.store, app.service).hidesSheets)
    #expect(app.navigator.sheet == .join(.tailscale))
    #expect(app.service.joining === joining)
    joining.cancel()
    #expect(await outcome.value == .cancelled(nil))
    #expect(app.navigator.sheet == nil)
    #expect(app.service.joining == nil)
  }

  @Test func nothingIsInstalledForAFormWithAMistake() async throws {
    let app = try await App()
    defer { app.stop() }
    #expect(await app.join(Joining(Fixtures.tailscaleForm("-"))).value == .refused)
    #expect(app.mac.commands.isEmpty)
  }

  @Test func nothingIsInstalledTwice() async throws {
    let app = try await App(isInstalled: true)
    defer { app.stop() }
    #expect(await app.join(Joining(Fixtures.easyTierForm)).value == .joined("workshop"))
    #expect(app.mac.commands.isEmpty)
  }

  @Test func theFormStaysWithoutAPassword() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()
    app.mac.cancelPassword()
    #expect(await outcome.value == .notInstalled)
    #expect(app.history == [.welcome])
    #expect(app.navigator.sheet == .join(.easyTier))
    #expect(app.navigator.failure == nil)
    #expect(app.service.activity == .idle)
    #expect(app.service.joining === joining)
    #expect(joining.form == Fixtures.easyTierForm)
    guard case .form = joining.step else { return #expect(Bool(false), "the form does not come back") }
    #expect(app.mac.calls.isEmpty)

    // And it can be sent again.
    let next = app.join(joining)
    try await app.question(2)
    try await app.enterPassword()
    app.mac.startDaemon()
    app.mac.finish()
    #expect(await next.value == .joined("workshop"))
  }

  /// The button of the form, not the one of the password dialog.
  @Test func cancellingTakesTheQuestionAway() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()
    joining.cancel()
    #expect(await outcome.value == .cancelled(nil))
    #expect(app.navigator.sheet == nil)
    #expect(!app.service.isBusy)
    #expect(app.mac.calls.isEmpty)
    #expect(app.service.joining == nil)
    #expect(joining.form.secret.isEmpty)
  }

  @Test func afterAnInstallationThatFailedTheFormIsStillThere() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()
    try await app.enterPassword()
    app.mac.finish(.failed(failure))
    #expect(await outcome.value == .notInstalled)
    #expect(Shown(app.store, app.service) == .service(.installFailed(failure)))
    #expect(app.service.joining === joining)
    #expect(joining.form == Fixtures.easyTierForm)
    #expect(app.mac.calls.isEmpty)

    // Back to the form.
    app.service.dismissFailure()
    #expect(Shown(app.store, app.service) == .welcome)
    #expect(app.navigator.sheet == .join(.easyTier))
    #expect(app.service.joining === joining)

    // Or once more.
    let next = app.join(joining)
    try await app.question(2)
    try await app.enterPassword()
    app.mac.startDaemon()
    app.mac.finish()
    #expect(await next.value == .joined("workshop"))
  }

  /// An administrator has run the command that the page shows.
  @Test func anAccountThatIsAllowedLater() async throws {
    let app = try await App(isInstalled: true, isRunning: false, networks: [Fixtures.home])
    defer { app.stop() }
    app.mac.startDaemon(refusal: .notAllowed)
    try await eventually { app.history.last == .service(.notAllowed) }
    #expect(app.service.commandToAllow == "sudo polynet install --operator sam")
    app.mac.startDaemon()
    try await eventually { if case .networks = app.history.last { true } else { false } }
  }

  /// Somebody turns the service off in System Settings, and on again.
  @Test func aServiceThatIsTurnedOff() async throws {
    let app = try await App(isInstalled: true, networks: [Fixtures.home])
    defer { app.stop() }
    app.mac.turn(on: false)
    try await eventually { app.history.last == .service(.turnedOff) }
    // It does not look all the time.
    let looks = app.mac.looks
    try await Task.sleep(for: .milliseconds(50))
    #expect(app.mac.looks == looks)
    app.mac.turn(on: true)
    try await eventually { if case .networks = app.history.last { true } else { false } }
    try await eventually { !app.service.isTurnedOff }
    #expect(ServiceNotice(app.service) == nil)
  }

  /// The service was started by hand after that, so it runs.
  @Test func aServiceThatRunsAlthoughItIsTurnedOff() async throws {
    let app = try await App(isInstalled: true, networks: [Fixtures.home])
    defer { app.stop() }
    app.mac.turn(on: false)
    try await eventually { app.history.last == .service(.turnedOff) }
    app.mac.startDaemon()
    try await eventually { ServiceNotice(app.service) == .turnedOff && app.store.status != nil }
    // The user comes back from System Settings.
    app.mac.turn(on: true)
    app.service.lookWhetherTurnedOff()
    #expect(ServiceNotice(app.service) == nil)
  }

  enum Retry: CaseIterable {
    /// With the button of the page that says what went wrong.
    case page
    /// The user has gone back to the form.
    case form
    case afterAnUpdate
  }

  /// The service is there, but installing it did not do everything. Only another
  /// installation does the rest, not an update.
  @Test(arguments: Retry.allCases)
  func anAccountThatCouldNotBeAllowedIsInstalledForAgain(_ retry: Retry) async throws {
    let app = try await App(patience: .milliseconds(100))
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()
    try await app.enterPassword()
    app.mac.startDaemon(refusal: .notAllowed)
    let failure = ServiceFailure(.problems([Problem(code: "operator_not_added")]), detail: "", state: .running)
    app.mac.finish(.failed(failure))
    #expect(await outcome.value == .notInstalled)
    try await eventually { app.store.connection == .lost(.notAllowed) }
    #expect(Shown(app.store, app.service) == .service(.installFailed(failure)))

    var commands = [ServiceCommand.install]
    if retry != .page { app.service.dismissFailure() }
    if retry == .afterAnUpdate {
      let update = Task { await app.service.update() }
      try await app.question(2)
      try await app.enterPassword()
      app.mac.finish()
      await update.value
      commands.append(.update)
    }
    let next = app.join(try #require(app.service.joining))
    commands.append(.install)
    try await app.question(commands.count)
    try await app.enterPassword()
    app.mac.startDaemon()
    app.mac.finish()
    #expect(await next.value == .joined("workshop"))
    #expect(app.mac.commands == commands)
  }

  @Test func theWindowCanBeClosedDuringTheInstallation() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let sheet = app.open(JoinSheet(joining))
    let outcome = app.join(joining)
    try await app.question()
    try await app.enterPassword()
    // The window shows the installation instead of the sheet, and then it is
    // closed and opened again.
    app.close(sheet)
    let window = app.open(MainWindow())
    app.close(window)
    _ = app.open(MainWindow())
    try await Task.sleep(for: .milliseconds(50))
    #expect(app.service.joining === joining)
    #expect(joining.form == Fixtures.easyTierForm)
    #expect(app.mac.commands == [.install])
    app.mac.finish(.failed(failure))
    #expect(await outcome.value == .notInstalled)

    // The sheet that opens now has the same form.
    app.service.dismissFailure()
    _ = app.open(SheetContent(sheet: .join(.easyTier)))
    try await Task.sleep(for: .milliseconds(50))
    #expect(app.service.joining === joining)
    #expect(joining.form == Fixtures.easyTierForm)
  }

  @Test func theWindowCanBeClosedWhileThePasswordIsAskedFor() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let first = app.open(JoinSheet(joining))
    let outcome = app.join(joining)
    try await app.question()
    app.close(first)
    let second = app.open(SheetContent(sheet: .join(.easyTier)))
    try await Task.sleep(for: .milliseconds(50))
    try await app.enterPassword()
    // The window shows the installation now.
    app.close(second)
    try await Task.sleep(for: .milliseconds(50))
    #expect(joining.form == Fixtures.easyTierForm)
    app.mac.startDaemon()
    app.mac.finish()
    #expect(await outcome.value == .joined("workshop"))
  }

  @Test func theFormStaysIfThePasswordIsCancelledWithoutAWindow() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let first = app.open(JoinSheet(joining))
    let outcome = app.join(joining)
    try await app.question()
    app.close(first)
    app.mac.cancelPassword()
    #expect(await outcome.value == .notInstalled)
    for _ in 1...2 {
      let next = app.open(SheetContent(sheet: .join(.easyTier)))
      try await Task.sleep(for: .milliseconds(50))
      app.close(next)
    }
    #expect(app.service.joining === joining)
    #expect(joining.form == Fixtures.easyTierForm)
  }

  /// With its button, or by opening something else from the panel, also while
  /// there is no window.
  @Test(arguments: [nil, Sheet.login("home")])
  func theFormIsGoneWhenTheUserLeavesIt(_ sheet: Sheet?) async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()
    app.mac.cancelPassword()
    #expect(await outcome.value == .notInstalled)
    #expect(app.service.joining === joining)
    app.navigator.sheet = sheet
    try await eventually { app.service.joining == nil }
    #expect(joining.form.secret.isEmpty)
  }

  /// The user has left it before the daemon refused it.
  @Test func aFormThatIsRefusedAfterTheUserLeftIt() async throws {
    let app = try await App(isInstalled: true, networks: [Fixtures.home])
    defer { app.stop() }
    app.mac.refuseNetworks()
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    app.navigator.sheet = .login("home")
    #expect(await outcome.value == .refused)
    try await eventually { app.service.joining == nil && joining.form.secret.isEmpty }
    #expect(app.navigator.sheet == .login("home"))
  }

  /// The daemon answers this account, so there is nothing to install. The service
  /// could not be installed anyway as long as that daemon runs.
  @Test func aDaemonThatSomebodyStartedByHand() async throws {
    let app = try await App(isInstalled: false, isRunning: true)
    defer { app.stop() }
    #expect(Shown(app.store, app.service) == .welcome)
    #expect(!app.service.needsInstallation)
    #expect(await app.join(Joining(Fixtures.easyTierForm)).value == .joined("workshop"))
    #expect(app.mac.commands.isEmpty)
    #expect(app.mac.calls == ["add workshop"])
    // Then it is gone.
    app.mac.stopDaemon()
    try await eventually { app.store.status == nil }
    #expect(app.service.needsInstallation)
  }

  @Test func joiningFromThePanelDuringTheInstallation() async throws {
    let app = try await App()
    defer { app.stop() }
    let joining = Joining(Fixtures.easyTierForm)
    let outcome = app.join(joining)
    try await app.question()

    // While the user is asked, the panel still has its button. It does nothing
    // but show the window if a sheet to join a network is open.
    #expect(app.navigator.sheet == .join(.easyTier))
    #expect(await app.join(joining).value == .refused)
    #expect(await app.join(Joining(Fixtures.tailscaleForm("friends"))).value == .refused)
    #expect(app.service.joining === joining)

    // Then the panel says the same as the window, and has no such button.
    try await app.enterPassword()
    #expect(Shown(app.store, app.service) == installing)
    #expect(app.navigator.sheet == .join(.easyTier))
    #expect(await app.join(joining).value == .refused)
    #expect(await app.join(Joining(Fixtures.tailscaleForm("friends"))).value == .refused)
    #expect(app.service.joining === joining)
    #expect(app.mac.commands == [.install])
    #expect(joining.form == Fixtures.easyTierForm)

    app.mac.startDaemon()
    app.mac.finish()
    #expect(await outcome.value == .joined("workshop"))
    #expect(app.mac.calls == ["add workshop"])
  }
}

/// "Not running" would be true for a moment, but nobody has to do anything about
/// it.
@MainActor
@Suite(.timeLimit(.minutes(1))) struct ChangingTheServiceTests {
  private static let networks = [Fixtures.home, Fixtures.lab]

  /// Runs a command during which the daemon goes away, for longer than the store
  /// waits for it. Returns all that was shown.
  private func run(
    _ command: @escaping (Service) async -> Void, restarts: Bool = true, uninstalls: Bool = false,
    outcome: ServiceOutcome = .done(warnings: [])
  ) async throws -> App {
    let app = try await App(isInstalled: true, networks: Self.networks)
    let running = Task { await command(app.service) }
    try await app.question()
    // Nothing yet: the user can still cancel.
    #expect(app.service.activity == .idle)
    #expect(!app.service.isUpdating)
    try await app.enterPassword()
    #expect(app.service.isUpdating)
    app.mac.stopDaemon(uninstalling: uninstalls)
    try await eventually { app.store.connection == .lost(.unreachable) }
    try await Task.sleep(for: .milliseconds(20))
    if restarts { app.mac.startDaemon() }
    app.mac.finish(outcome)
    await running.value
    try await Task.sleep(for: .milliseconds(20))
    return app
  }

  @Test func anUpdate() async throws {
    let app = try await run { await $0.update() }
    defer { app.stop() }
    #expect(app.mac.commands == [.update])
    #expect(app.service.activity == .idle)
    #expect(app.history.count >= 3)
    for shown in app.history {
      guard case .networks(let status, _) = shown else { return #expect(Bool(false), "\(shown)") }
      #expect(status.networks == Self.networks)
    }
    #expect(app.store.status?.startedAt != Fixtures.status().startedAt)
  }

  @Test func anUpdateWithTheOldVersionBack() async throws {
    let failure = Fixtures.startFailed(.running)
    let app = try await run({ await $0.update() }, outcome: .failed(failure))
    defer { app.stop() }
    #expect(app.service.activity == .failed(.update, failure))
    for shown in app.history.dropLast(2) {
      guard case .networks = shown else { return #expect(Bool(false), "\(shown)") }
    }
    try await eventually { app.store.status != nil }
    #expect(Shown(app.store, app.service) == .networks(app.store.status!, isUpdating: false))
    #expect(ServiceNotice(hasUpdate: true, activity: app.service.activity) == .failed(failure))
  }

  @Test func uninstalling() async throws {
    let app = try await run({ _ = await $0.uninstall(deletingData: false) }, restarts: false, uninstalls: true)
    defer { app.stop() }
    #expect(app.mac.commands == [.uninstall(deletesData: false)])
    let uninstalled = ServiceState.uninstalled(deletedData: false, warnings: [], failure: nil)
    #expect(app.history.last == .service(uninstalled))
    for shown in app.history.dropLast() {
      guard case .networks = shown else { return #expect(Bool(false), "\(shown)") }
    }
    #expect(MenuBarIcon(app.history.last!).text == L10n.uninstalledTitle)

    // Who stays is at the beginning again.
    await app.service.dismissUninstalled()
    #expect(Shown(app.store, app.service) == .welcome)
  }

  /// The store still has the networks for a moment.
  @Test func uninstalledAtOnce() async throws {
    let app = try await App(isInstalled: true, networks: Self.networks)
    defer { app.stop() }
    let running = Task { await app.service.uninstall(deletingData: true) }
    try await app.question()
    try await app.enterPassword()
    app.mac.stopDaemon(uninstalling: true)
    let warning = Problem(code: "device_not_removed", params: ["network": "home"])
    app.mac.finish(.done(warnings: [warning]))
    #expect(await running.value)
    let uninstalled = Shown.service(.uninstalled(deletedData: true, warnings: [warning], failure: nil))
    #expect(Shown(app.store, app.service) == uninstalled)
    #expect(app.service.warnings.isEmpty)
    await app.service.dismissUninstalled()
    #expect(Shown(app.store, app.service) == .welcome)
    #expect(!app.history.contains(.service(.stopped)))
  }

  @Test func uninstallingThatLeavesAFolder() async throws {
    let app = try await App(isInstalled: true)
    defer { app.stop() }
    let left = ServiceFailure(
      .problems([Problem(code: "data_not_deleted", params: ["path": "/x"])]), detail: "x", state: .notInstalled)
    let running = Task { await app.service.uninstall(deletingData: true) }
    try await app.question()
    try await app.enterPassword()
    app.mac.stopDaemon(uninstalling: true)
    app.mac.finish(.failed(left))
    #expect(await running.value)
    #expect(app.service.activity == .uninstalled(deletedData: false, warnings: [], failure: left))
  }

  @Test func uninstallingThatDoesNotWork() async throws {
    let app = try await App(isInstalled: true, networks: Self.networks)
    defer { app.stop() }
    let busy = ServiceFailure(.problems([Problem(code: "service_busy")]), detail: "busy", state: .running)
    let running = Task { await app.service.uninstall(deletingData: true) }
    try await app.question()
    app.mac.enterPassword()
    app.mac.finish(.failed(busy))
    #expect(await running.value == false)
    #expect(app.service.activity == .failed(.uninstall(deletesData: true), busy))
    app.service.dismissFailure()
    #expect(app.service.activity == .idle)
  }

  /// Nothing has changed, whatever was asked for.
  @Test(arguments: [ServiceCommand.start, .update, .uninstall(deletesData: true)])
  func withoutAPassword(_ command: ServiceCommand) async throws {
    let app = try await App(isInstalled: true, networks: Self.networks)
    defer { app.stop() }
    let running = Task {
      switch command {
      case .start: await app.service.start()
      case .update: await app.service.update()
      default: _ = await app.service.uninstall(deletingData: true)
      }
    }
    try await app.question()
    // One at a time.
    await app.service.start()
    app.mac.cancelPassword()
    await running.value
    #expect(app.mac.commands == [command])
    #expect(app.service.activity == .idle)
    #expect(!app.service.isBusy)
    #expect(app.history == [.networks(app.store.status!, isUpdating: false)])
  }

  @Test func aCommandThatCouldNotBeCreated() async throws {
    let warning = Problem(code: "command_not_created", params: ["detail": "x"])
    let app = try await run({ await $0.update() }, outcome: .done(warnings: [warning]))
    defer { app.stop() }
    #expect(app.service.activity == .idle)
    #expect(app.service.warnings.commandNotCreated == warning)
  }
}
