import PolynetFixtures
import Testing

@testable import PolynetModel
@testable import PolynetUI

private let networks = [Fixtures.home, Fixtures.lab]
private let problem = Problem(code: "service_start_failed", params: ["version": "v0.2.0"])
private let failed = FailedUpdate(version: "v0.2.0", problems: [problem], detail: "It did not answer.")
private let failure = ServiceFailure(.problems([problem]), detail: "It did not answer.", state: .running)
private let busy = DaemonError.refused([Problem(code: "service_busy")])

/// A Mac on which the service runs, and an app that has a signature for the
/// polynet in it.
private func mac(
  _ version: String = "v0.1.0", failed: FailedUpdate? = nil, isRunning: Bool = true, isSigned: Bool = true
) -> FakeMac {
  var status = Fixtures.status(networks)
  status.version = version
  status.failedUpdate = failed
  return FakeMac(isInstalled: true, isRunning: isRunning, status: status, isSigned: isSigned)
}

/// Not the time that things really take.
private var pace: Service.Pace {
  var pace = Service.Pace()
  pace.update = .seconds(5)
  pace.busy = .milliseconds(5)
  return pace
}

/// Gives an installation up soon, but not before the store has lost the daemon.
private var impatient: Service.Pace {
  var pace = pace
  pace.update = .milliseconds(500)
  return pace
}

/// Long enough for the app to do what it should not.
private func settle() async { try? await Task.sleep(for: .milliseconds(40)) }

extension App {
  /// Until the daemon was asked to replace itself, and is about to.
  fileprivate func update(_ count: Int = 1) async throws {
    try await eventually { mac.updates == count && service.activity == .running(.update) }
  }

  /// What the user sees in the end.
  fileprivate var notice: ServiceNotice? { ServiceNotice(service) }

  /// The networks were always there to be seen.
  fileprivate func expectNetworks(_ location: SourceLocation = #_sourceLocation) {
    for shown in history {
      guard case .networks(let status, _) = shown, status.networks == networks else {
        Issue.record("\(shown)", sourceLocation: location)
        return
      }
    }
  }
}

/// Updates that the daemon makes itself (docs/decisions.md ADR-041).
@MainActor
@Suite(.timeLimit(.minutes(1))) struct UpdatingTests {
  @Test func whenTheAppIsOpened() async throws {
    let app = try await App(on: mac(), pace: pace)
    defer { app.stop() }
    try await app.update()
    #expect(app.service.isBusy)
    #expect(app.service.isUpdating)
    #expect(app.notice == .updating)
    // It is away for longer than the store waits for it.
    app.mac.stopDaemon()
    try await eventually { app.store.status == nil }
    #expect(MenuBarIcon(app.store, app.service).text == L10n.overviewUpdating)
    app.mac.startDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    await settle()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(!app.service.isBusy)
    #expect(app.notice == nil)
    #expect(app.history.last == .networks(app.store.status!, isUpdating: false))
    #expect(app.notices == [nil, .available(after: nil), .updating, nil])
    app.expectNetworks()
  }

  @Test func whenTheDaemonComesLater() async throws {
    let app = try await App(on: mac(isRunning: false), pace: pace)
    defer { app.stop() }
    await settle()
    #expect(app.mac.updates == 0)
    app.mac.startDaemon()
    try await app.update()
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(app.notice == nil)
  }

  /// What the daemon could not do was about another version.
  @Test func whenTheDaemonBecomesAnotherVersion() async throws {
    let app = try await App(on: mac("v0.1.0", failed: failed), pace: pace)
    defer { app.stop() }
    await settle()
    #expect(app.mac.updates == 0)
    app.mac.restartDaemon(version: "v0.1.1")
    try await app.update()
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
  }

  /// There is nothing to say about it either.
  @Test(arguments: ["v0.2.0", "v0.2.1", "v0.10.0", "v0.2.0+dirty", "(devel)"])
  func notToTheSameOrAnEarlierVersion(_ version: String) async throws {
    let app = try await App(on: mac(version), pace: pace)
    defer { app.stop() }
    await settle()
    #expect(app.mac.updates == 0)
    #expect(app.mac.commands.isEmpty)
    #expect(app.notices == [nil])
  }

  /// An app that somebody built without a key.
  @Test func notWithoutASignature() async throws {
    let memory = FakeMemory()
    let app = try await App(on: mac(isSigned: false), memory: memory, pace: pace)
    defer { app.stop() }
    await settle()
    #expect(app.notices == [nil, .available(after: nil)])
    let update = Task { await app.service.update() }
    try await app.question()
    #expect(app.service.activity == .idle)
    try await app.enterPassword()
    app.mac.restartDaemon(version: "v0.2.0")
    app.mac.finish()
    await update.value
    #expect(app.mac.updates == 0)
    #expect(app.mac.commands == [.update])
    #expect(app.notice == nil)
    #expect(memory.versionThatRan == nil)
  }

  // MARK: When it does not work

  enum Failing: CaseIterable {
    /// The new version did not start, and the one from before is back.
    case afterARestart
    /// It has never stopped.
    case withoutARestart
  }

  @Test(arguments: Failing.allCases)
  func anUpdateThatFails(_ failing: Failing) async throws {
    let app = try await App(on: mac(), pace: pace)
    defer { app.stop() }
    try await app.update()
    switch failing {
    case .afterARestart:
      app.mac.stopDaemon()
      try await eventually { app.store.status == nil }
      app.mac.startDaemon()
      try await eventually { app.store.status != nil }
      // It may take the daemon a moment to know.
      await settle()
      #expect(app.service.activity == .running(.update))
      app.mac.fail(failed)
    case .withoutARestart: app.mac.fail(failed)
    }
    try await eventually { app.service.activity == .failed(.update, failure) }
    // It is not tried again, also not by a daemon that has forgotten it.
    app.mac.restartDaemon()
    try await eventually { app.store.status?.failedUpdate == nil }
    await settle()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(app.notice == .failed(failure))
    #expect(failure.lines(of: .update) == [L10n.problemNewVersionNotStarted, L10n.statePreviousRuns])
    app.expectNetworks()
  }

  /// The Mac was turned off in between, for example.
  @Test func anUpdateThatIsInterrupted() async throws {
    let app = try await App(on: mac(), pace: pace)
    defer { app.stop() }
    try await app.update()
    app.mac.restartDaemon(failedUpdate: FailedUpdate(version: "v0.2.0", problems: [], detail: ""))
    let interrupted = ServiceFailure(.interrupted, detail: "", state: .running)
    try await eventually { app.service.activity == .failed(.update, interrupted) }
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(app.notice == .failed(interrupted))
  }

  /// The daemon can stop before its answer has arrived.
  @Test func aConnectionThatBreaksAlthoughItWorks() async throws {
    let mac = mac()
    mac.answerUpdates(.unreachable)
    let app = try await App(on: mac, pace: pace)
    defer { app.stop() }
    try await app.update()
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    await settle()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(app.notice == nil)
    app.expectNetworks()
  }

  @Test(arguments: [nil, DaemonError.unreachable])
  func anUpdateThatNeverEnds(_ answer: DaemonError?) async throws {
    let mac = mac()
    mac.answerUpdates(answer)
    let app = try await App(on: mac, pace: impatient)
    defer { app.stop() }
    try await app.update()
    try await eventually { !app.service.isBusy }
    guard case .failed(.update, let failure) = app.service.activity else { return #expect(Bool(false)) }
    #expect(failure.reason == .noResult)
    #expect(failure.state == .running)
    #expect(app.notice == .failed(failure))
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    app.expectNetworks()
  }

  @Test func anUpdateAfterWhichNothingRuns() async throws {
    let app = try await App(on: mac(), pace: impatient)
    defer { app.stop() }
    try await app.update()
    app.mac.stopDaemon()
    try await eventually { !app.service.isBusy }
    guard case .failed(.update, let failure) = app.service.activity else { return #expect(Bool(false)) }
    #expect(failure.reason == .noResult)
    #expect(failure.state == .unknown)
    #expect(Shown(app.store, app.service) == .service(.updateFailed(failure)))
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    // Without a daemon there is nobody to send it to.
    let update = Task { await app.service.update() }
    try await app.question()
    #expect(app.mac.updates == 1)
    app.mac.cancelPassword()
    await update.value
  }

  // MARK: When it did not work before

  @Test func nothingIsTriedAgainWhenTheAppIsOpened() async throws {
    let app = try await App(on: mac(failed: failed), pace: pace)
    defer { app.stop() }
    await settle()
    #expect(app.mac.updates == 0)
    #expect(app.mac.commands.isEmpty)
    #expect(app.service.activity == .idle)
    #expect(app.notice == .available(after: failure))
    #expect(app.history == [.networks(app.store.status!, isUpdating: false)])

    // Only when the user wants it. That it fails in the same way is news, but not
    // before the daemon has stopped or has said something else.
    let update = Task { await app.service.update() }
    try await app.update()
    await settle()
    #expect(app.service.activity == .running(.update))
    app.mac.restartDaemon(failedUpdate: failed)
    await update.value
    #expect(app.service.activity == .failed(.update, failure))
    // Nobody else tries it after the user, also if the daemon has forgotten it.
    app.mac.restartDaemon()
    try await eventually { app.store.status.map { $0.failedUpdate == nil } == true }
    await settle()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
  }

  /// The daemon forgets the last failure when it begins again.
  @Test func theSameFailureWithoutARestart() async throws {
    let app = try await App(on: mac(failed: failed), pace: pace)
    defer { app.stop() }
    let update = Task { await app.service.update() }
    try await app.update()
    app.mac.fail(nil)
    try await eventually { app.store.status?.failedUpdate == nil }
    app.mac.fail(failed)
    await update.value
    #expect(app.service.activity == .failed(.update, failure))
  }

  @Test func theFailureFromBeforeIsNotTheOneOfThisUpdate() async throws {
    let app = try await App(on: mac(failed: failed), pace: impatient)
    defer { app.stop() }
    await app.service.update()
    guard case .failed(.update, let failure) = app.service.activity else { return #expect(Bool(false)) }
    #expect(failure.reason == .noResult)
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
  }

  @Test func anEarlierVersionThatFailed() async throws {
    var earlier = failed
    earlier.version = "v0.1.5"
    let app = try await App(on: mac(failed: earlier), pace: pace)
    defer { app.stop() }
    try await app.update()
    #expect(app.notice == .updating)
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    #expect(app.mac.updates == 1)
  }

  // MARK: When the daemon refuses

  /// The app says the same as without a signature, and nothing has moved. The
  /// user does not have to click twice to get to the password.
  @Test(arguments: [
    DaemonError.refused([Problem(code: "update_untrusted")]), .refused([Problem(code: "other_daemon")]),
    .refused([Problem(code: "too_blue")]), .outdated, .notAllowed, .failed("internalError: no"),
  ])
  func aDaemonThatDoesNotDoIt(_ error: DaemonError) async throws {
    let mac = mac()
    mac.answerUpdates(error)
    let app = try await App(on: mac, pace: pace)
    defer { app.stop() }
    try await eventually { app.mac.updates == 1 && !app.service.isBusy }
    // Only once, also if the daemon starts again.
    app.mac.restartDaemon()
    let start = Fixtures.status().startedAt
    try await eventually { app.store.status.map { $0.startedAt > start } == true }
    await settle()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(app.history.allSatisfy { if case .networks(_, isUpdating: false) = $0 { true } else { false } })

    let update = Task { await app.service.update() }
    try await app.question()
    #expect(app.mac.updates == 2)
    #expect(app.notices == [nil, .available(after: nil)])
    try await app.enterPassword()
    app.mac.restartDaemon(version: "v0.2.0")
    app.mac.finish()
    await update.value
    #expect(app.mac.commands == [.update])
    #expect(app.service.activity == .idle)
    #expect(app.notice == nil)
  }

  @Test func theUserDoesNotEnterThePasswordEither() async throws {
    let mac = mac()
    mac.answerUpdates(.outdated)
    let app = try await App(on: mac, pace: pace)
    defer { app.stop() }
    try await eventually { app.mac.updates == 1 && !app.service.isBusy }
    let update = Task { await app.service.update() }
    try await app.question()
    app.mac.cancelPassword()
    await update.value
    await settle()
    #expect(app.mac.updates == 2)
    #expect(app.mac.commands == [.update])
    #expect(app.service.activity == .idle)
    #expect(app.notice == .available(after: nil))
  }

  /// The user has used the command line, and the app does not know it yet.
  @Test func aDaemonThatIsLaterAlready() async throws {
    let mac = mac()
    mac.answerUpdates(.refused([Problem(code: "update_not_newer", params: ["version": "v0.2.0"])]))
    let app = try await App(on: mac, pace: pace)
    defer { app.stop() }
    try await eventually { app.mac.updates == 1 && !app.service.isBusy }
    await app.service.update()
    #expect(app.mac.updates == 2)
    #expect(app.mac.commands.isEmpty)
    #expect(app.service.activity == .idle)
  }

  @Test func anotherProgramIsChangingTheService() async throws {
    let mac = mac()
    mac.answerUpdates(busy, busy, nil)
    let app = try await App(on: mac, pace: pace)
    defer { app.stop() }
    try await app.update(3)
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    #expect(app.mac.commands.isEmpty)
    try await eventually { app.notices == [nil, .available(after: nil), .updating, nil] }
  }

  @Test func anotherProgramIsChangingTheServiceForLong() async throws {
    let mac = mac()
    mac.answerUpdates(busy)
    let app = try await App(on: mac, pace: pace)
    defer { app.stop() }
    try await eventually { app.mac.updates == 3 }
    await settle()
    #expect(app.mac.updates == 3)
    #expect(app.mac.commands.isEmpty)
    #expect(app.notices == [nil, .available(after: nil)])

    // The user should know why nothing happens. A password would not help.
    await app.service.update()
    #expect(app.mac.updates == 4)
    #expect(app.mac.commands.isEmpty)
    guard case .failed(.update, let failure) = app.service.activity else { return #expect(Bool(false)) }
    #expect(failure.updateNotice == [L10n.problemServiceBusy])
  }

  /// The daemon had begun already, and says it like a failure.
  @Test func anotherProgramWasFaster() async throws {
    let wasBusy = FailedUpdate(version: "v0.2.0", problems: [Problem(code: "service_busy")], detail: "")
    let app = try await App(on: mac(failed: wasBusy), pace: pace)
    defer { app.stop() }
    try await app.update()
    app.mac.fail(nil)
    try await eventually { app.store.status?.failedUpdate == nil }
    app.mac.fail(wasBusy)
    try await app.update(2)
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    #expect(app.mac.updates == 2)
    #expect(app.mac.commands.isEmpty)
    for notice in app.notices {
      if case .failed = notice { Issue.record("\(notice!)") }
    }
  }

  // MARK: While the user does something else

  @Test(arguments: [
    Sheet.join(.easyTier), .login("home"), .settings("home"), .remove("home"), .logOut("home"), .uninstall,
  ])
  func aSheetIsOpen(_ sheet: Sheet) async throws {
    let app = try await App(on: mac(), sheet: sheet, pace: pace)
    defer { app.stop() }
    await settle()
    #expect(app.mac.updates == 0)
    #expect(app.notice == .available(after: nil))
    app.navigator.sheet = nil
    try await app.update()
    app.mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle }
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
  }

  /// Also without its sheet, because the window was closed.
  @Test func aNetworkIsBeingJoined() async throws {
    let app = try await App(on: mac(), sheet: .join(.tailscale), pace: pace)
    defer { app.stop() }
    let joining = Joining(Fixtures.tailscaleForm("friends"))
    let outcome = app.join(joining)
    try await eventually { app.mac.calls == ["add friends", "login friends"] }
    app.navigator.sheet = nil
    await settle()
    #expect(app.service.joining === joining)
    #expect(app.mac.updates == 0)
    joining.cancel()
    #expect(await outcome.value == .cancelled(nil))
    try await app.update()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
  }

  @Test func theServiceIsBeingChanged() async throws {
    let app = try await App(on: mac(), sheet: .uninstall, pace: pace)
    defer { app.stop() }
    let uninstall = Task { await app.service.uninstall(deletingData: false) }
    try await app.question()
    app.navigator.sheet = nil
    await settle()
    #expect(app.mac.updates == 0)
    app.mac.cancelPassword()
    #expect(await uninstall.value == false)
    try await app.update()
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands == [.uninstall(deletesData: false)])
  }

  /// One at a time.
  @Test func nothingElseBeginsDuringAnUpdate() async throws {
    let app = try await App(on: mac(), pace: pace)
    defer { app.stop() }
    try await app.update()
    await app.service.update()
    await app.service.start()
    #expect(await app.service.uninstall(deletingData: true) == false)
    #expect(app.mac.updates == 1)
    #expect(app.mac.commands.isEmpty)
    #expect(app.service.activity == .running(.update))
  }

  // MARK: Going back to an older version

  /// Somebody had a reason to, and opens the app again or starts the Mac again.
  @Test func anOlderVersionThatSomebodyWentBackTo() async throws {
    let memory = FakeMemory()
    let mac = mac()
    let app = try await App(on: mac, memory: memory, pace: pace)
    try await app.update()
    mac.restartDaemon(version: "v0.2.0")
    try await eventually { memory.versionThatRan == "v0.2.0" }
    mac.restartDaemon(version: "v0.1.0")
    try await eventually { app.notice == .available(after: nil) }
    await settle()
    #expect(mac.updates == 1)
    app.stop()

    let again = try await App(on: mac, memory: memory, pace: pace)
    await settle()
    #expect(mac.updates == 1)
    #expect(again.notice == .available(after: nil))
    // Unless they want it, still without a password.
    let update = Task { await again.service.update() }
    try await again.update(2)
    mac.restartDaemon(version: "v0.2.0")
    await update.value
    #expect(again.notice == nil)
    mac.restartDaemon(version: "v0.1.0")
    try await eventually { again.notice == .available(after: nil) }
    again.stop()

    // A later app has a version that nobody has gone back from.
    let later = try await App(on: mac, version: "v0.3.0", memory: memory, pace: pace)
    defer { later.stop() }
    try await later.update(3)
    mac.restartDaemon(version: "v0.3.0")
    try await eventually { memory.versionThatRan == "v0.3.0" }
    #expect(mac.commands.isEmpty)
  }

  enum Way: CaseIterable {
    /// The app found the service like this.
    case fromTheStart
    /// The user entered a password, because the daemon did not do it.
    case withAPassword
  }

  @Test(arguments: Way.allCases)
  func whichVersionRanIsRemembered(_ way: Way) async throws {
    let memory = FakeMemory()
    let mac = way == .fromTheStart ? mac("v0.2.0") : mac()
    mac.answerUpdates(.refused([Problem(code: "update_untrusted")]))
    let app = try await App(on: mac, memory: memory, pace: pace)
    defer { app.stop() }
    if way == .withAPassword {
      try await eventually { mac.updates == 1 && !app.service.isBusy }
      #expect(memory.versionThatRan == nil)
      let update = Task { await app.service.update() }
      try await app.question()
      try await app.enterPassword()
      mac.restartDaemon(version: "v0.2.0")
      mac.finish()
      await update.value
    }
    try await eventually { memory.versionThatRan == "v0.2.0" }
  }

  /// It never ran.
  @Test func aVersionThatFailedIsNotRemembered() async throws {
    let memory = FakeMemory()
    let app = try await App(on: mac(), memory: memory, pace: pace)
    defer { app.stop() }
    try await app.update()
    app.mac.restartDaemon(failedUpdate: failed)
    try await eventually { app.service.activity == .failed(.update, failure) }
    await settle()
    #expect(memory.versionThatRan == nil)
  }
}
