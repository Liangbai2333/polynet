import Foundation
import PolynetFixtures
import Testing

@testable import PolynetModel
@testable import PolynetUI

/// Finds what the test says, and installs until the test says why it cannot.
@MainActor
private final class ScriptedUpdater: AppUpdater {
  var place = AppPlace.replaceable
  var result: Result<String?, DaemonError> = .success(nil)
  /// A check takes until it is off again.
  var isSlow = false
  private(set) var checks = 0
  private(set) var installations = 0
  private(set) var progress: ((AppUpdate.Step) -> Void)?
  private(set) var untilItMayQuit: (() async -> Void)?
  private var failure: String?

  func newestVersion() async throws -> String? {
    checks += 1
    while isSlow { try? await Task.sleep(for: .milliseconds(1)) }
    return try result.get()
  }

  func install(
    progress: @escaping (AppUpdate.Step) -> Void, untilItMayQuit: @escaping () async -> Void
  ) async -> String {
    installations += 1
    self.progress = progress
    self.untilItMayQuit = untilItMayQuit
    failure = nil
    // A test that does not go on should fail, not wait forever.
    let end = ContinuousClock.now + .seconds(15)
    while failure == nil, ContinuousClock.now < end { try? await Task.sleep(for: .milliseconds(1)) }
    if failure == nil { Issue.record("the test does not say why it fails") }
    return failure ?? ""
  }

  func fail(_ detail: String) { failure = detail }
}

/// An app that was built with a key for its updates, on a Mac where time passes
/// when the test says so.
@MainActor
private final class UpdatedApp {
  let updater = ScriptedUpdater()
  let memory: FakeAppUpdateMemory
  let daemon = ManualDaemon()
  let clock = ManualClock()
  let store: AppStore
  let service: Service
  let navigator = Navigator()
  let update: AppUpdate
  /// How far the clock of the Mac is off.
  var error: TimeInterval = 0
  private var tasks: [Task<Void, Never>] = []

  /// The app is opened, perhaps again.
  init(
    _ version: String = "0.2.0", memory: FakeAppUpdateMemory = FakeAppUpdateMemory(),
    status: DaemonStatus? = Fixtures.status(), activity: Service.Activity = .idle, place: AppPlace = .replaceable,
    isTurnedOff: Bool = false, since start: Date = day
  ) async throws {
    self.memory = memory
    updater.place = place
    store = AppStore(daemon: daemon, retryDelay: .milliseconds(1), patience: .milliseconds(5))
    service = Service(
      store: store, manager: FakeServiceManager(isTurnedOff: isTurnedOff), bundledVersion: "v\(version)",
      activity: activity)
    var error: () -> TimeInterval = { 0 }
    update = AppUpdate(
      of: version, by: updater, memory: memory, store: store, service: service,
      unless: { [navigator] in navigator.sheet != nil }, clock: clock,
      now: { [clock] in start + clock.now.offset / .seconds(1) + error() })
    error = { [weak self] in self?.error ?? 0 }
    tasks = [Task { [store] in await store.run() }, Task { [update] in await update.checkAutomatically() }]
    guard let status else { return }
    try await eventually { daemon.requests > 0 }
    try await say(status)
  }

  func say(_ status: DaemonStatus) async throws {
    daemon.send(status)
    try await eventually { store.status == status }
  }

  /// The app is asleep or does nothing for so long. With a number of checks, it
  /// has made as many after that.
  func pass(_ time: Duration, checks: Int? = nil) async throws {
    if update.checksAutomatically == true { try await eventually { clock.sleepers == 1 } }
    clock.advance(by: time)
    if let checks { try await eventually { updater.checks == checks && !update.isChecking } }
    await settle()
    if let checks { #expect(updater.checks == checks) }
  }

  func quit() { for task in tasks { task.cancel() } }
}

private let day = Date(timeIntervalSince1970: 1_798_000_000)
private let allowed = { @MainActor in FakeAppUpdateMemory(checksAutomatically: true) }

/// Long enough for the app to do what it should not.
private func settle() async { try? await Task.sleep(for: .milliseconds(30)) }

@MainActor
@Suite(.timeLimit(.minutes(1))) struct AppUpdateTests {
  // MARK: Before it checks

  @Test func nothingWithoutAnAnswer() async throws {
    let app = try await UpdatedApp()
    defer { app.quit() }
    #expect(app.update.notice == .question)
    for _ in 1...3 { try await app.pass(.seconds(100_000)) }
    #expect(app.updater.checks == 0)
    #expect(app.update.notice == .question)
  }

  @Test func theQuestionComesOnceThereAreNetworks() async throws {
    let app = try await UpdatedApp(status: nil)
    defer { app.quit() }
    #expect(app.update.notice == nil)
    try await eventually { app.daemon.requests > 0 }
    try await app.say(Fixtures.status([]))
    #expect(app.update.notice == nil)
    try await app.say(Fixtures.status())
    #expect(app.update.notice == .question)
    app.daemon.fail(.unreachable)
    try await eventually { app.store.status == nil }
    #expect(app.update.notice == nil)
  }

  @Test func noQuestionWhileTheServiceIsUpdated() async throws {
    let app = try await UpdatedApp(activity: .running(.update))
    defer { app.quit() }
    #expect(app.update.notice == nil)
  }

  @Test func theAnswerIsNo() async throws {
    let app = try await UpdatedApp()
    app.update.setChecksAutomatically(false)
    #expect(app.update.notice == nil)
    try await app.pass(.seconds(100_000), checks: 0)
    app.quit()

    // Nor is it asked again.
    let again = try await UpdatedApp(memory: app.memory)
    defer { again.quit() }
    try await again.pass(.seconds(100_000))
    #expect(again.update.notice == nil)
    #expect(again.updater.checks == 0)
    // In the menu they can still turn it on.
    again.update.setChecksAutomatically(true)
    try await eventually { again.updater.checks == 1 }
  }

  /// It is for this one time.
  @Test func askingForACheckIsNotTheAnswer() async throws {
    let app = try await UpdatedApp()
    defer { app.quit() }
    await app.update.checkNow()
    #expect(app.updater.checks == 1)
    #expect(app.update.answer == .upToDate)
    #expect(app.update.checksAutomatically == nil)
    #expect(app.update.notice == .question)
    try await app.pass(.seconds(100_000), checks: 1)
  }

  // MARK: Once a day

  @Test func onceADay() async throws {
    let app = try await UpdatedApp()
    app.update.setChecksAutomatically(true)
    try await eventually { app.updater.checks == 1 }
    #expect(app.update.notice == nil)
    try await app.pass(.seconds(23 * 3600), checks: 1)
    try await app.pass(.seconds(3600 + 30), checks: 2)
    try await app.pass(.seconds(10 * 3600))
    app.quit()

    // Opened again, it goes on from the last time.
    let again = try await UpdatedApp(memory: app.memory, since: day + 34 * 3600 + 30)
    defer { again.quit() }
    await settle()
    #expect(again.updater.checks == 0)
    try await again.pass(.seconds(13 * 3600), checks: 0)
    try await again.pass(.seconds(3600 + 30), checks: 1)
  }

  /// A Mac that was asleep makes up for nothing.
  @Test func onceAfterThreeDaysAsleep() async throws {
    let app = try await UpdatedApp(memory: allowed())
    defer { app.quit() }
    try await eventually { app.updater.checks == 1 }
    try await app.pass(.seconds(3 * 24 * 3600), checks: 2)
    try await app.pass(.seconds(23 * 3600), checks: 2)
  }

  /// One that the user asked for counts, too.
  @Test func aCheckByHandPutsTheNextOneOff() async throws {
    let app = try await UpdatedApp(memory: allowed())
    defer { app.quit() }
    try await eventually { app.updater.checks == 1 }
    try await app.pass(.seconds(20 * 3600))
    await app.update.checkNow()
    #expect(app.updater.checks == 2)
    try await app.pass(.seconds(20 * 3600), checks: 2)
    try await app.pass(.seconds(4 * 3600 + 30), checks: 3)
  }

  @Test func nobodyHearsOfACheckThatFails() async throws {
    let app = try await UpdatedApp()
    defer { app.quit() }
    app.updater.result = .failure(.unreachable)
    app.update.setChecksAutomatically(true)
    try await eventually { app.updater.checks == 1 }
    try await app.pass(.seconds(3600), checks: 1)
    #expect(app.update.answer == nil)
    #expect(app.update.notice == nil)
    app.updater.result = .success("0.3.0")
    try await app.pass(.seconds(23 * 3600 + 30), checks: 2)
    #expect(app.update.notice == .available("0.3.0", .replaceable))
  }

  @Test func notWithoutAConnection() async throws {
    let app = try await UpdatedApp(memory: allowed(), status: Fixtures.offline)
    defer { app.quit() }
    await settle()
    #expect(app.updater.checks == 0)
    try await app.say(Fixtures.status())
    try await eventually { app.updater.checks == 1 }
  }

  /// It may be broken, and the next version may help.
  @Test func alsoWithoutADaemon() async throws {
    let app = try await UpdatedApp(memory: allowed(), status: nil)
    defer { app.quit() }
    try await eventually { app.updater.checks == 1 }
  }

  @Test func theAnswerCanChangeAtAnyTime() async throws {
    let app = try await UpdatedApp(memory: allowed())
    defer { app.quit() }
    try await eventually { app.updater.checks == 1 && app.clock.sleepers == 1 }
    app.update.setChecksAutomatically(false)
    try await app.pass(.seconds(100_000), checks: 1)
    app.update.setChecksAutomatically(true)
    try await eventually { app.updater.checks == 2 }
  }

  /// Or else a check in the year 2099 would be the last one.
  @Test func theClockWasWrong() async throws {
    let memory = allowed()
    memory.lastCheck = day + 1_000_000_000
    let app = try await UpdatedApp(memory: memory)
    defer { app.quit() }
    await settle()
    #expect(app.updater.checks == 0)
    #expect(memory.lastCheck == day)
    try await app.pass(.seconds(24 * 3600 + 30), checks: 1)
  }

  // MARK: A later version

  @Test(arguments: [
    ("0.2.1", true), ("0.10.0", true), ("1.0.0", true), ("0.2.0", false), ("0.1.9", false), ("", false),
    // Not what is published.
    ("v0.3.0", false), ("0.3", false), ("0.3.0.1", false), ("0.3.0-rc.1", false), ("0.3.0+1", false),
    ("00.3.0", false), ("0.3.0 ", false), ("0.3.0\n", false), ("0.3.0/../../../evil", false), ("٣.0.0", false),
    ("0.99999999999999999999.0", false),
  ])
  func whatIsLater(_ version: String, _ isLater: Bool) async throws {
    let app = try await UpdatedApp(memory: FakeAppUpdateMemory(checksAutomatically: false))
    defer { app.quit() }
    app.updater.result = .success(version)
    await app.update.checkNow()
    #expect(app.update.notice == (isLater ? .available(version, .replaceable) : nil))
    #expect(app.update.answer == (isLater ? nil : .upToDate))
    #expect(app.memory.newestVersion == (isLater ? version : nil))
  }

  @Test func itsPage() {
    let page = "https://github.com/Liangbai2333/polynet/releases/tag/v0.3.0"
    #expect(AppUpdate.page(of: "0.3.0")?.absoluteString == page)
    #expect(AppUpdate.page(of: "0.3.0/../../../../evil") == nil)
    #expect(AppUpdate.page(of: "0.3.0?") == nil)
  }

  @Test func later() async throws {
    let app = try await UpdatedApp(memory: allowed())
    app.updater.result = .success("0.3.0")
    try await eventually { app.updater.checks == 1 && !app.update.isChecking }
    // Whatever came first.
    await app.update.checkNow()
    #expect(app.update.notice == .available("0.3.0", .replaceable))
    app.update.postpone()
    #expect(app.update.notice == nil)
    try await app.pass(.seconds(24 * 3600 + 30), checks: 3)
    #expect(app.update.notice == nil)

    // Another one is news.
    app.updater.result = .success("0.4.0")
    try await app.pass(.seconds(24 * 3600 + 30), checks: 4)
    #expect(app.update.notice == .available("0.4.0", .replaceable))
    app.update.postpone()

    // They ask for it.
    await app.update.checkNow()
    #expect(app.update.notice == .available("0.4.0", .replaceable))
    #expect(app.update.answer == nil)
    app.update.postpone()
    app.quit()

    // The app is opened again, before the next check.
    let again = try await UpdatedApp(memory: app.memory, since: day + 49 * 3600)
    #expect(again.update.notice == .available("0.4.0", .replaceable))
    #expect(again.updater.checks == 0)
    again.quit()

    // Now it is that version.
    let next = try await UpdatedApp("0.4.0", memory: app.memory, since: day + 49 * 3600)
    defer { next.quit() }
    #expect(next.update.notice == nil)
  }

  /// The question is still there after that.
  @Test func laterWithoutAnAnswer() async throws {
    let app = try await UpdatedApp()
    defer { app.quit() }
    app.updater.result = .success("0.3.0")
    await app.update.checkNow()
    #expect(app.update.notice == .available("0.3.0", .replaceable))
    app.update.postpone()
    #expect(app.update.notice == .question)
  }

  /// It was taken back, for example.
  @Test func aVersionThatIsGone() async throws {
    let app = try await UpdatedApp(memory: FakeAppUpdateMemory(checksAutomatically: false, newestVersion: "0.3.0"))
    defer { app.quit() }
    #expect(app.update.notice == .available("0.3.0", .replaceable))
    await app.update.checkNow()
    #expect(app.update.notice == nil)
    #expect(app.memory.newestVersion == nil)
  }

  @Test func aCheckByHandThatFails() async throws {
    let app = try await UpdatedApp(memory: FakeAppUpdateMemory(checksAutomatically: false, newestVersion: "0.3.0"))
    defer { app.quit() }
    app.updater.result = .failure(.unreachable)
    await app.update.checkNow()
    #expect(app.update.answer == .failed)
    #expect(app.update.notice == .available("0.3.0", .replaceable))
  }

  @Test func twoChecksAtOnceAreOne() async throws {
    let app = try await UpdatedApp()
    defer { app.quit() }
    app.updater.isSlow = true
    app.update.setChecksAutomatically(true)
    try await eventually { app.update.isChecking }
    let byHand = Task { await app.update.checkNow() }
    await settle()
    app.updater.isSlow = false
    await byHand.value
    #expect(app.updater.checks == 1)
    #expect(app.update.answer == .upToDate)
  }

  // MARK: Installing it

  /// An app that knows of a later version.
  private func app(
    place: AppPlace = .replaceable, activity: Service.Activity = .idle, checksAutomatically: Bool = false
  ) async throws -> UpdatedApp {
    try await UpdatedApp(
      memory: FakeAppUpdateMemory(checksAutomatically: checksAutomatically, newestVersion: "0.3.0"),
      activity: activity, place: place)
  }

  @Test func untilTheAppQuits() async throws {
    let app = try await app()
    defer { app.quit() }
    let installing = Task { await app.update.install() }
    try await eventually { app.updater.installations == 1 }
    #expect(app.update.notice == .running(.downloading(nil)))
    #expect(app.update.isInstalling)
    app.updater.progress?(.downloading(0.5))
    #expect(app.update.notice == .running(.downloading(0.5)))
    app.updater.progress?(.installing)
    #expect(app.update.notice == .running(.installing))
    // Nothing else begins, whoever asks for it.
    await app.update.install()
    await app.update.checkNow()
    #expect(app.updater.installations == 1)
    #expect(app.updater.checks == 0)
    app.updater.fail("")
    await installing.value
  }

  @Test func noCheckInTheMeantime() async throws {
    let app = try await app(checksAutomatically: true)
    defer { app.quit() }
    try await eventually { app.updater.checks == 1 }
    app.updater.result = .success("0.3.0")
    await app.update.checkNow()
    let installing = Task { await app.update.install() }
    try await eventually { app.updater.installations == 1 }
    try await app.pass(.seconds(100_000), checks: 2)
    app.updater.fail("")
    await installing.value
    try await eventually { app.updater.checks == 3 }
  }

  /// The updater can do only one thing at a time.
  @Test func notBeforeACheckIsOver() async throws {
    let app = try await app()
    defer { app.quit() }
    app.updater.isSlow = true
    app.updater.result = .success("0.3.0")
    let check = Task { await app.update.checkNow() }
    try await eventually { app.update.isChecking }
    let installing = Task { await app.update.install() }
    await settle()
    #expect(app.updater.installations == 0)
    app.updater.isSlow = false
    await check.value
    try await eventually { app.updater.installations == 1 }
    app.updater.fail("")
    await installing.value
  }

  @Test func itFailsAndIsTriedAgain() async throws {
    let app = try await app()
    defer { app.quit() }
    let first = Task { await app.update.install() }
    try await eventually { app.updater.installations == 1 }
    app.updater.progress?(.downloading(0.5))
    app.updater.fail("The connection was lost.")
    await first.value
    #expect(app.update.notice == .failed("0.3.0", detail: "The connection was lost."))
    #expect(!app.update.isInstalling)

    let second = Task { await app.update.install() }
    try await eventually { app.updater.installations == 2 }
    #expect(app.update.notice == .running(.downloading(nil)))
    app.updater.fail("Again.")
    await second.value
    #expect(app.update.notice == .failed("0.3.0", detail: "Again."))

    // The same version is not news, but the user can ask for it.
    app.updater.result = .success("0.3.0")
    await app.update.checkNow()
    #expect(app.update.notice == .available("0.3.0", .replaceable))
  }

  @Test func aLaterVersionAfterAFailure() async throws {
    let app = try await app(checksAutomatically: true)
    defer { app.quit() }
    app.updater.result = .success("0.3.0")
    await app.update.checkNow()
    let installing = Task { await app.update.install() }
    try await eventually { app.updater.installations == 1 }
    app.updater.fail("No.")
    await installing.value
    let checks = app.updater.checks
    try await app.pass(.seconds(24 * 3600 + 30), checks: checks + 1)
    #expect(app.update.notice == .failed("0.3.0", detail: "No."))
    app.updater.result = .success("0.4.0")
    try await app.pass(.seconds(24 * 3600 + 30), checks: checks + 2)
    #expect(app.update.notice == .available("0.4.0", .replaceable))
  }

  // MARK: Never with a password

  @Test(arguments: [AppPlace.fixed, .notMoved])
  func anAppThatCannotBeReplaced(_ place: AppPlace) async throws {
    let app = try await app(place: place)
    defer { app.quit() }
    #expect(app.update.notice == .available("0.3.0", place))
    await app.update.install()
    #expect(app.updater.installations == 0)
    #expect(app.update.notice == .available("0.3.0", place))
  }

  /// Something has changed since the notice came.
  @Test func anAppThatCannotBeReplacedAnyMore() async throws {
    let app = try await app()
    defer { app.quit() }
    app.updater.place = .fixed
    await app.update.install()
    #expect(app.updater.installations == 0)
    #expect(app.update.notice == .available("0.3.0", .fixed))
  }

  /// Something changes during the download.
  @Test func anAppThatCannotBeReplacedInTheEnd() async throws {
    let app = try await app()
    defer { app.quit() }
    let installing = Task { await app.update.install() }
    try await eventually { app.updater.installations == 1 }
    app.updater.place = .fixed
    app.updater.fail("SUSparkleErrorDomain 4008")
    await installing.value
    #expect(app.update.notice == .available("0.3.0", .fixed))
  }

  // MARK: While something else goes on

  @Test(arguments: [
    Sheet.join(.easyTier), .login("home"), .settings("home"), .remove("home"), .logOut("home"), .uninstall,
  ])
  func notWhileASheetIsOpen(_ sheet: Sheet) async throws {
    let app = try await app()
    defer { app.quit() }
    app.navigator.sheet = sheet
    #expect(app.update.isBlocked)
    await app.update.install()
    #expect(app.updater.installations == 0)
    app.navigator.sheet = nil
    #expect(!app.update.isBlocked)
  }

  /// Also without its sheet, because the window was closed.
  @Test func notWhileANetworkIsJoined() async throws {
    let app = try await app()
    defer { app.quit() }
    let joining = Joining(Fixtures.tailscaleForm("friends"))
    #expect(app.service.keep(joining))
    #expect(app.update.isBlocked)
    await app.update.install()
    #expect(app.updater.installations == 0)
    app.service.release(joining)
    #expect(!app.update.isBlocked)
  }

  @Test func notWhileTheServiceIsChanged() async throws {
    let mac = FakeMac(isInstalled: true, isRunning: true, status: Fixtures.status())
    let app = try await App(on: mac)
    defer { app.stop() }
    let updater = ScriptedUpdater()
    let update = AppUpdate(
      of: "0.2.0", by: updater, memory: FakeAppUpdateMemory(newestVersion: "0.3.0"), store: app.store,
      service: app.service
    ) { false }
    let start = Task { await app.service.start() }
    try await app.question()
    #expect(update.isBlocked)
    await update.install()
    #expect(updater.installations == 0)
    mac.cancelPassword()
    await start.value
    #expect(!update.isBlocked)
  }

  /// The user opened it while the new version was downloaded.
  @Test func theAppDoesNotQuitUnderASheet() async throws {
    let app = try await app()
    defer { app.quit() }
    let installing = Task { await app.update.install() }
    try await eventually { app.updater.installations == 1 }
    app.navigator.sheet = .settings("home")
    var mayQuit = false
    let waiting = Task {
      await app.updater.untilItMayQuit?()
      mayQuit = true
    }
    await settle()
    #expect(!mayQuit)
    app.navigator.sheet = nil
    try await eventually { mayQuit }
    await waiting.value
    app.updater.fail("")
    await installing.value
  }

  // MARK: Where it is shown

  @Test func theServiceComesFirst() async throws {
    var old = Fixtures.status()
    old.version = "v0.1.0"
    let app = try await UpdatedApp(
      memory: FakeAppUpdateMemory(checksAutomatically: false, newestVersion: "0.3.0"), status: old)
    defer { app.quit() }
    #expect(Notice(app.service, app.update) == .service(.available(after: nil)))
    try await app.say(Fixtures.status())
    #expect(Notice(app.service, app.update) == .app(.available("0.3.0", .replaceable)))
    #expect(Notice(app.service, nil) == nil)
    app.update.postpone()
    #expect(Notice(app.service, app.update) == nil)
  }

  @Test func thatItDoesNotStartWithTheMacComesLast() async throws {
    let app = try await UpdatedApp(memory: FakeAppUpdateMemory(newestVersion: "0.3.0"), isTurnedOff: true)
    defer { app.quit() }
    #expect(Notice(app.service, app.update) == .app(.available("0.3.0", .replaceable)))
    app.update.postpone()
    #expect(Notice(app.service, app.update) == .app(.question))
    app.update.setChecksAutomatically(false)
    #expect(Notice(app.service, app.update) == .service(.turnedOff))
  }

  /// The app was updated a moment ago and is open again. The daemon follows it at
  /// once (docs/decisions.md ADR-041), and there is nothing else to say.
  @Test func theDaemonFollowsTheApp() async throws {
    var old = Fixtures.status()
    old.version = "v0.1.0"
    let mac = FakeMac(isInstalled: true, isRunning: true, status: old, isSigned: true)
    let app = try await App(on: mac, version: "v0.2.0")
    defer { app.stop() }
    let memory = FakeAppUpdateMemory(checksAutomatically: true, newestVersion: "0.2.0")
    memory.lastCheck = .now
    let updater = ScriptedUpdater()
    let update = AppUpdate(of: "0.2.0", by: updater, memory: memory, store: app.store, service: app.service) { false }
    let checks = Task { await update.checkAutomatically() }
    defer { checks.cancel() }
    try await eventually { mac.updates == 1 && app.service.activity == .running(.update) }
    #expect(Notice(app.service, update) == .service(.updating))
    #expect(update.isBlocked)
    mac.restartDaemon(version: "v0.2.0")
    try await eventually { app.service.activity == .idle && !app.service.isBusy }
    #expect(Notice(app.service, update) == nil)
    #expect(!update.isBlocked)
    #expect(updater.checks == 0)
    #expect(mac.commands.isEmpty)
  }

  @Test func onPagesWithoutASidebar() {
    let removed = ServiceState.uninstalled(deletedData: true, warnings: [], failure: nil)
    for shown in [Shown.welcome, .service(.stopped), .service(.outdated), .service(.notAllowed)] {
      #expect(shown.hasUpdateNotice)
    }
    for shown in [Shown.nothing, .networks(Fixtures.status(), isUpdating: false), .service(.installing), .service(removed)] {
      #expect(!shown.hasUpdateNotice)
    }
  }
}
