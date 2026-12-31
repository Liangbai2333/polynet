import Foundation
import Observation

/// Whether the app can be replaced where it is.
public enum AppPlace: Equatable, Sendable {
  /// This user can change it and the folder that it is in.
  case replaceable
  /// That would take the password of an administrator.
  case fixed
  /// It was opened where it was downloaded, or on a disk image, and macOS lets
  /// nobody change it there.
  case notMoved
}

/// Finds later versions of the app and installs them. An app that was built
/// without a key for its updates has none.
@MainActor
public protocol AppUpdater: AnyObject {
  /// As it is now: the user can move the app, and others can change its folder.
  var place: AppPlace { get }

  /// Asks for the newest version, such as "0.2.0". Nil if that is not later than
  /// this one.
  func newestVersion() async throws -> String?

  /// Downloads the newest version, waits until the app may quit, and puts it in
  /// the place of this one. The app quits for that and is opened again, so this
  /// only returns if it did not work: with the reason, in English.
  func install(
    progress: @escaping (AppUpdate.Step) -> Void, untilItMayQuit: @escaping () async -> Void
  ) async -> String
}

/// What the app still knows about its updates when it is opened again.
public protocol AppUpdateMemory: Sendable {
  /// Nil until the user has answered.
  var checksAutomatically: Bool? { get nonmutating set }
  var lastCheck: Date? { get nonmutating set }
  /// What the last check found. Without this, an app that is opened again could
  /// say nothing about it until the next day.
  var newestVersion: String? { get nonmutating set }
}

/// Later versions of the app: when it looks for them, and what it says.
@MainActor
@Observable
public final class AppUpdate {
  public enum Step: Equatable, Sendable {
    /// How much is there, from 0 to 1. Nil until that is known.
    case downloading(Double?)
    /// Until the app quits.
    case installing
  }

  public enum Notice: Equatable, Sendable {
    /// Whether the app may look for later versions by itself.
    case question
    case available(String, AppPlace)
    case running(Step)
    /// Why the app is still the same, in English, for a bug report.
    case failed(String, detail: String)
  }

  /// What to say when the user has asked for a check and there is no later
  /// version to show.
  public enum Answer: Sendable { case upToDate, failed }

  private enum Activity: Equatable {
    case idle
    case running(Step)
    case failed(String)
  }

  /// How often things happen. Tests are not that patient.
  public struct Pace: Sendable {
    var interval: Duration = .seconds(24 * 60 * 60)
    /// A Mac that has just woken up has no connection yet, and the daemon does
    /// not know that at once.
    var settling: Duration = .seconds(30)

    public init() {}
  }

  /// This app's own, such as "0.1.0".
  public let version: String
  /// Nil until the user has answered.
  public private(set) var checksAutomatically: Bool?
  public private(set) var isChecking = false
  public var answer: Answer?

  /// A later version than this one.
  private var newest: String?
  /// The version that the user does not want to hear of, until the app is opened
  /// again.
  private var postponed: String?
  private var place = AppPlace.fixed
  private var activity = Activity.idle

  private let updater: any AppUpdater
  private let memory: any AppUpdateMemory
  private let store: AppStore
  private let service: Service
  private let isOccupied: @MainActor () -> Bool
  private let pace: Pace
  private let clock: any Clock<Duration>
  private let now: () -> Date

  /// The check that is going on. There is never a second one.
  @ObservationIgnored private var check: Task<Answer?, Never>?

  /// The user is occupied while they fill in a form, for example.
  public init(
    of version: String, by updater: any AppUpdater, memory: any AppUpdateMemory, store: AppStore, service: Service,
    unless isOccupied: @escaping @MainActor () -> Bool, pace: Pace = Pace(),
    clock: any Clock<Duration> = ContinuousClock(), now: @escaping () -> Date = Date.init
  ) {
    self.version = version
    self.updater = updater
    self.memory = memory
    self.store = store
    self.service = service
    self.isOccupied = isOccupied
    self.pace = pace
    self.clock = clock
    self.now = now
    checksAutomatically = memory.checksAutomatically
    found(memory.newestVersion)
  }

  // MARK: What the user sees

  public var notice: Notice? {
    switch activity {
    case .running(let step): return .running(step)
    case .failed(let detail): if let newest { return .failed(newest, detail: detail) }
    case .idle: if let newest, newest != postponed { return .available(newest, place) }
    }
    // Not before Polynet is of use, and not while something is wrong with it.
    guard checksAutomatically == nil, let status = store.status, !status.networks.isEmpty, !service.isUpdating
    else { return nil }
    return .question
  }

  /// Something goes on that breaks off when the app quits.
  public var isBlocked: Bool { service.isBusy || service.joining != nil || isOccupied() }

  /// From the click until the app quits.
  public var isInstalling: Bool { if case .running = activity { true } else { false } }

  /// Where to download a version, and what is new in it. Nothing in the address
  /// comes from elsewhere but the numbers.
  public static func page(of version: String) -> URL? {
    guard isRelease(version) else { return nil }
    return URL(string: "https://github.com/Liangbai2333/polynet/releases/tag/v\(version)")
  }

  // MARK: What the user does

  /// The answer to the question, or the switch in the menu.
  public func setChecksAutomatically(_ value: Bool) {
    memory.checksAutomatically = value
    checksAutomatically = value
  }

  /// Checks once, whatever the user has answered, and says what came of it.
  public func checkNow() async {
    guard !isInstalling else { return }
    let result = await finishedCheck()
    postponed = nil
    // They can try it again now.
    if case .failed = activity { activity = .idle }
    answer = result
  }

  public func postpone() { postponed = newest }

  public func install() async {
    // One at a time. What it finds may be another version.
    _ = await check?.value
    guard newest != nil, !isInstalling, !isBlocked else { return }
    place = updater.place
    guard place == .replaceable else { return activity = .idle }
    activity = .running(.downloading(nil))
    let detail = await updater.install { [weak self] step in
      guard let self, activity != .running(step) else { return }
      activity = .running(step)
    } untilItMayQuit: { [weak self] in
      await wait { self?.isBlocked != true }
    }
    // Perhaps that is why.
    place = updater.place
    activity = place == .replaceable ? .failed(detail) : .idle
  }

  // MARK: By itself

  /// Checks once a day as long as the task runs and the user wants it. Nobody
  /// hears of a check that fails.
  public func checkAutomatically() async {
    while !Task.isCancelled {
      await wait { checksAutomatically == true }
      let pause = untilNextCheck
      if pause > .zero {
        try? await clock.sleep(for: pause + pace.settling)
        // The user may have changed their mind or checked in the meantime.
        continue
      }
      // Without a daemon nobody knows, and then a later version may help.
      await wait { store.connection != .connecting && store.status?.isOffline != true && !isInstalling }
      if !Task.isCancelled, checksAutomatically == true { _ = await finishedCheck() }
    }
  }

  private var untilNextCheck: Duration {
    guard let last = memory.lastCheck else { return .zero }
    let passed = Duration.seconds(now().timeIntervalSince(last))
    // The clock of the Mac was wrong then, or is now.
    if passed < .zero { memory.lastCheck = now() }
    return pace.interval - max(passed, .zero)
  }

  /// Joins the check that is going on, if there is one.
  private func finishedCheck() async -> Answer? {
    if let check { return await check.value }
    let check = Task {
      isChecking = true
      // Also if it fails, and also if the app quits before it is over.
      memory.lastCheck = now()
      defer {
        isChecking = false
        self.check = nil
      }
      do {
        let version = try await updater.newestVersion()
        found(version)
        memory.newestVersion = newest
        return newest == nil ? Answer.upToDate : nil
      } catch {
        return .failed
      }
    }
    self.check = check
    return await check.value
  }

  private func found(_ version: String?) {
    let isNews = version != newest
    newest = version.flatMap { isLater($0) ? $0 : nil }
    place = updater.place
    if isNews, case .failed = activity { activity = .idle }
  }

  private func isLater(_ version: String) -> Bool {
    guard Self.isRelease(version), let other = Version("v\(version)"), let own = Version("v\(self.version)")
    else { return false }
    return own < other
  }

  /// Versions that are published have three numbers and nothing else.
  private static func isRelease(_ version: String) -> Bool {
    version.wholeMatch(of: /(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){2}/) != nil
  }
}
