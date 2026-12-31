import Observation
import PolynetCommands

/// Runs the commands that change the background service.
public protocol ServiceManager: Sendable {
  /// Whether the service is installed on this Mac, running or not. Asked often,
  /// so it has to be quick.
  var isInstalled: Bool { get }

  /// The path of the daemon's configuration file. Nil if it is not known.
  var configurationFile: String? { get }

  /// Whether the user is an administrator, who can use Polynet anyway. Others
  /// are allowed to when the service is installed.
  var isAdministrator: Bool { get }

  /// The name of the user's account.
  var userName: String { get }

  /// Whether somebody has turned the service off in System Settings. macOS stops
  /// it then, and does not start it when the Mac starts. It can run all the same if
  /// it was started by hand after that. Takes a few milliseconds.
  var isTurnedOff: Bool { get }

  /// Shows where in System Settings it can be turned on again.
  func openSystemSettings()

  /// Asks for the password of an administrator and runs the command. Returns
  /// when it is done, which can take 40 seconds. Started is called once the
  /// password is there and the command runs. Until then, cancelling the task
  /// takes the question away.
  func run(_ command: ServiceCommand, started: @escaping @MainActor @Sendable () -> Void) async -> ServiceOutcome

  /// The polynet in the app, opened anew. Nil if the app was built without a
  /// signature for it, so that every update takes a password.
  func openSignedProgram() -> SignedProgram?
}

public enum ServiceOutcome: Equatable, Sendable {
  /// The user did not enter a password. Nothing has changed.
  case cancelled
  /// It worked. The warnings are what did not work all the same.
  case done(warnings: [Problem])
  case failed(ServiceFailure)
}

/// Why a command that changes the service did not work.
public struct ServiceFailure: Error, Equatable, Sendable {
  public enum Reason: Equatable, Sendable {
    /// What the command says.
    case problems([Problem])
    /// The polynet in the app is not the one that the app was built with. It did
    /// not run.
    case programChanged
    /// The command did not run, or it ended without a result.
    case noResult
    /// The daemon began to replace itself and was cut off, for example because
    /// the Mac was turned off.
    case interrupted
  }

  /// What the system does with the service after the command.
  public enum State: Sendable { case unknown, notInstalled, stopped, running, failing }

  public var reason: Reason
  public var warnings: [Problem]
  /// In English, for a bug report.
  public var detail: String
  public var state: State

  public init(_ reason: Reason, warnings: [Problem] = [], detail: String, state: State = .unknown) {
    self.reason = reason
    self.warnings = warnings
    self.detail = detail
    self.state = state
  }
}

/// The background service on this Mac, which runs the daemon.
@MainActor
@Observable
public final class Service {
  public enum Activity: Equatable, Sendable {
    case idle
    /// From when the password is there until the daemon answers again.
    case running(ServiceCommand)
    case failed(ServiceCommand, ServiceFailure)
    /// The user removed the service. With a failure, it is gone but something is
    /// left.
    case uninstalled(deletedData: Bool, warnings: [Problem], failure: ServiceFailure?)
  }

  /// How long things may take. Tests are not that patient.
  public struct Pace: Sendable {
    /// Until the store has found the daemon after it started.
    var start: Duration = .seconds(5)
    /// Until the daemon has replaced itself, or has said that it could not.
    var update: Duration = .seconds(100)
    /// Until the daemon is asked again when another program was changing the
    /// service.
    var busy: Duration = .seconds(30)

    public init() {}
  }

  public private(set) var activity: Activity
  /// What did not work although the service was installed or updated.
  public var warnings: [Problem] = []
  /// What the daemon said when the command began. Nil if it did not answer.
  public private(set) var statusBefore: DaemonStatus?
  /// The network that is being joined, with everything that the user has filled
  /// in: from when they send the form until it has worked or they do not want it
  /// any more. Meanwhile the window may show the installation, and it can be
  /// closed and opened again. A sheet to join a network goes on with this one.
  public internal(set) var joining: Joining?
  /// From when the user is asked for the password, or the daemon to replace
  /// itself, until everything is done. No other command can begin.
  public private(set) var isBusy = false

  /// Whether the service was turned off in System Settings when the app last looked.
  public private(set) var isTurnedOff: Bool

  /// The version that is in the app, "v0.2.0".
  public let bundledVersion: String

  /// The last time, if there was one.
  private var installationFailed = false
  /// Whether the user has tried an update since the app was opened. Then nobody
  /// else does, because every time the networks are away for a while.
  private var hasUserUpdated = false

  private let manager: any ServiceManager
  private let store: AppStore
  private let pace: Pace

  public init(
    store: AppStore, manager: any ServiceManager, bundledVersion: String, activity: Activity = .idle,
    pace: Pace = Pace()
  ) {
    self.store = store
    self.manager = manager
    self.bundledVersion = bundledVersion
    self.activity = activity
    self.pace = pace
    isTurnedOff = manager.isTurnedOff
  }

  /// The daemon is being replaced or removed, so it cannot be asked for anything.
  public var isUpdating: Bool {
    switch activity {
    case .running(.update), .running(.uninstall): true
    default: false
    }
  }

  /// Not kept, because the command line can install and uninstall it too. Who
  /// shows this looks again when the daemon comes or goes.
  public var isInstalled: Bool {
    _ = store.connection
    return manager.isInstalled
  }

  public var isAdministrator: Bool { manager.isAdministrator }

  public var configurationFile: String? { manager.configurationFile }

  /// With which an administrator lets this account use the service. Nil if that is
  /// not possible with a command.
  public var commandToAllow: String? { Shell.commandToAllow(user: manager.userName) }

  /// Nothing says when somebody turns the service off or on, so the app looks when
  /// the user comes back to it, and when the daemon comes or goes.
  public func lookWhetherTurnedOff() {
    let isOff = manager.isTurnedOff
    if isOff != isTurnedOff { isTurnedOff = isOff }
  }

  /// Looks whenever the daemon comes or goes, until the task is cancelled.
  public func followSwitch() async {
    while !Task.isCancelled {
      let isRunning = store.status != nil
      await wait { (store.status != nil) != isRunning }
      lookWhetherTurnedOff()
    }
  }

  public func openSystemSettings() { manager.openSystemSettings() }

  /// Whether joining a network has to install the service first. Not if a daemon
  /// answers this account, also one that somebody started by hand. After an
  /// installation that failed the service can be there and still not be of use,
  /// for example because this account may not use it.
  public var needsInstallation: Bool { store.status == nil && (installationFailed || !isInstalled) }

  /// Whether the app has a later version than the one that runs.
  public var hasUpdate: Bool { store.lastStatus?.isOlder(than: bundledVersion) == true }

  /// Why the daemon could not replace itself with the version in the app, also
  /// if that was before the app was opened.
  public var lastUpdateFailure: ServiceFailure? {
    guard let failed = store.lastStatus?.failedUpdate, failed.version == bundledVersion, !failed.wasBusy
    else { return nil }
    return ServiceFailure(failed)
  }

  /// Whether the daemon that answers now is as late as the app.
  private var isUpToDate: Bool { store.status?.isOlder(than: bundledVersion) == false }

  /// Keeps a network that is being joined. Returns false if there is another one.
  func keep(_ joining: Joining) -> Bool {
    guard self.joining == nil || self.joining === joining else { return false }
    self.joining = joining
    return true
  }

  /// Nobody needs the form any more, nor the password in it.
  func release(_ joining: Joining) {
    if self.joining === joining { self.joining = nil }
    joining.form.secret = ""
  }

  /// Installs the service, and goes on when the daemon answers and this account
  /// may use it. Until finishInstalling the activity says that it is being
  /// installed. Returns false if that did not work or if the user did not enter
  /// the password.
  func install() async -> Bool { await run(.install) }

  /// The network needs the user, or it can be shown.
  func finishInstalling() {
    if activity == .running(.install) { activity = .idle }
  }

  public func start() async {
    if await run(.start) { activity = .idle }
  }

  /// The daemon does it by itself if it can. If not, this takes a password.
  public func update() async {
    await exclusively {
      hasUserUpdated = true
      switch await updateWithoutPassword() {
      case .done, .failed: break
      case .busy:
        let busy = ServiceFailure.Reason.problems([Problem(code: Problem.serviceBusy)])
        activity = .failed(.update, ServiceFailure(busy, detail: "", state: .running))
      case .refused:
        if await perform(.update) { activity = .idle }
      }
    }
  }

  /// Has the daemon replace itself when the app has a later version, now and as
  /// long as the task runs. The user is not asked, but not disturbed either: not
  /// while they join a network or change the service, nor while they are
  /// occupied, with a form for example. Only once, unless another program was
  /// changing the service. Not if it did not work before, and not if somebody
  /// went back to an older version.
  public func updateAutomatically(memory: any UpdateMemory, unless isOccupied: @MainActor () -> Bool) async {
    guard manager.openSignedProgram() != nil, memory.versionThatRan != bundledVersion else { return }
    for _ in 1...3 {
      await wait {
        if isUpToDate || hasUserUpdated { return true }
        return store.status != nil && hasUpdate && lastUpdateFailure == nil && !isBusy && joining == nil && !isOccupied()
      }
      if Task.isCancelled || isUpToDate || hasUserUpdated { break }
      guard await exclusively({ await updateWithoutPassword() }) == .busy else { break }
      try? await Task.sleep(for: pace.busy)
    }
    // Perhaps after the user has updated it.
    await wait { isUpToDate }
    if isUpToDate { memory.versionThatRan = bundledVersion }
  }

  private func updateWithoutPassword() async -> SelfUpdate.Outcome {
    guard let program = manager.openSignedProgram() else { return .refused }
    let update = SelfUpdate(store: store, version: bundledVersion, patience: pace.update)
    let outcome = await update.run(program) { begin(.update) }
    switch outcome {
    case .failed(let failure): activity = .failed(.update, failure)
    case .done, .busy: activity = .idle
    case .refused: break
    }
    return outcome
  }

  /// Returns whether the service is gone.
  public func uninstall(deletingData: Bool) async -> Bool {
    let command = ServiceCommand.uninstall(deletesData: deletingData)
    if await run(command) {
      activity = .uninstalled(deletedData: deletingData, warnings: warnings, failure: nil)
      warnings = []
      return true
    }
    // Only a folder could not be deleted.
    guard case .failed(command, let failure) = activity, failure.state == .notInstalled else { return false }
    activity = .uninstalled(deletedData: false, warnings: failure.warnings, failure: failure)
    return true
  }

  /// The user has read why a command failed.
  public func dismissFailure() {
    if case .failed = activity { activity = .idle }
  }

  /// The user has read that the service is gone. It is as if it had never been
  /// there, once the store knows as well.
  public func dismissUninstalled() async {
    guard case .uninstalled = activity else { return }
    await wait { store.status == nil }
    if case .uninstalled = activity { activity = .idle }
  }

  /// Nil if something else is changing the service already.
  @discardableResult
  private func exclusively<Result>(_ change: () async -> Result) async -> Result? {
    guard !isBusy else { return nil }
    isBusy = true
    defer { isBusy = false }
    return await change()
  }

  /// Returns true with the activity still running, or false with what went
  /// wrong. The activity stays as it is if the user does not enter the password.
  private func run(_ command: ServiceCommand) async -> Bool { await exclusively { await perform(command) } ?? false }

  private func perform(_ command: ServiceCommand) async -> Bool {
    let outcome = await manager.run(command) { [weak self] in self?.begin(command) }
    switch outcome {
    case .cancelled:
      return false
    case .failed(let failure):
      activity = .failed(command, failure)
      if command == .install { installationFailed = true }
      return false
    case .done(let warnings):
      if command == .install { installationFailed = false }
      // A quick command can be done before anybody saw it start.
      if activity != .running(command) { begin(command) }
      self.warnings = warnings
      await waitForDaemon(after: command)
      return true
    }
  }

  private func begin(_ command: ServiceCommand) {
    statusBefore = store.status
    warnings = []
    activity = .running(command)
  }

  /// The daemon runs now, but the store asks for it only every second. Without
  /// this the app would say in between that it does not run.
  private func waitForDaemon(after command: ServiceCommand) async {
    if case .uninstall = command { return }
    let start = ContinuousClock.now
    while start.duration(to: .now) < pace.start, !Task.isCancelled {
      if let status = store.status, status.startedAt != statusBefore?.startedAt || command != .update { return }
      try? await Task.sleep(for: .milliseconds(100))
    }
  }
}

/// A version as Go writes it, ordered as in Semantic Versioning: "v0.2.0", or
/// for a commit that was not released "v0.2.1-0.20261227214251-10b767f27d8a",
/// which is between v0.2.0 and v0.2.1 and later than what was committed before.
/// What is behind a "+" does not count.
struct Version: Comparable {
  private let numbers: [Int]
  /// Empty for a release.
  private let prerelease: [Identifier]

  private enum Identifier: Comparable {
    case number(Int)
    case text(String)
  }

  init?(_ text: String) {
    let format = /v(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?(?:\+[0-9A-Za-z.-]+)?/
    guard let match = text.wholeMatch(of: format) else { return nil }
    numbers = [match.1, match.2, match.3].compactMap { Int($0) }
    guard numbers.count == 3 else { return nil }
    prerelease = (match.4 ?? "").split(separator: ".").map { part in
      // Int also reads "-1", which is text here.
      if !part.hasPrefix("-"), let number = Int(part) { .number(number) } else { .text(String(part)) }
    }
  }

  static func < (a: Version, b: Version) -> Bool {
    if a.numbers != b.numbers { return a.numbers.lexicographicallyPrecedes(b.numbers) }
    if a.prerelease.isEmpty || b.prerelease.isEmpty { return !a.prerelease.isEmpty && b.prerelease.isEmpty }
    return a.prerelease.lexicographicallyPrecedes(b.prerelease)
  }
}
