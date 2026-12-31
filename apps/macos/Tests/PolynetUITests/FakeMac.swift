import Foundation
import PolynetCommands
import PolynetFixtures
import PolynetModel
import Synchronization
import Testing

/// A Mac on which the service can be installed. It does what the test tells it,
/// and remembers what it was asked.
final class FakeMac: Daemon, ServiceManager {
  private struct State {
    var isInstalled: Bool
    var isRunning: Bool
    /// Why the daemon does not talk to this account, if so.
    var refusal: DaemonError?
    /// The daemon does not add networks.
    var refusesNetworks = false
    var status: DaemonStatus
    var watchers: [AsyncThrowingStream<DaemonStatus, any Error>.Continuation] = []
    var commands: [ServiceCommand] = []
    var calls: [String] = []
    /// Nil as long as the user is asked.
    var hasPassword: Bool?
    var outcome: ServiceOutcome?
    /// How often the daemon was to replace itself, and what it says to that
    /// every time. The last one stays. Nil means that it does it.
    var updates = 0
    /// In System Settings, and how often the app has looked.
    var isTurnedOff = false
    var looks = 0
    var answers: [DaemonError?] = [nil]
  }

  private let state: Mutex<State>
  /// Whether the app has a signature for its polynet.
  private let isSigned: Bool
  let isAdministrator = true
  let configurationFile: String? = nil
  let userName = "sam"

  var isTurnedOff: Bool {
    state.withLock {
      $0.looks += 1
      return $0.isTurnedOff
    }
  }

  func openSystemSettings() {}

  /// A daemon can also run without the service, if somebody started it by hand.
  init(isInstalled: Bool, isRunning: Bool, status: DaemonStatus, isSigned: Bool = false) {
    state = Mutex(State(isInstalled: isInstalled, isRunning: isRunning, status: status))
    self.isSigned = isSigned
  }

  // MARK: What the test does

  var commands: [ServiceCommand] { state.withLock { $0.commands } }
  var calls: [String] { state.withLock { $0.calls } }
  var updates: Int { state.withLock { $0.updates } }

  var looks: Int { state.withLock { $0.looks } }

  /// In System Settings. macOS stops the daemon at once, or starts it.
  func turn(on: Bool) {
    state.withLock { $0.isTurnedOff = !on }
    if on { startDaemon() } else { stopDaemon() }
  }

  func enterPassword() { state.withLock { $0.hasPassword = true } }
  func cancelPassword() { state.withLock { $0.hasPassword = false } }

  /// The daemon starts, perhaps another version. With a refusal, this account may
  /// not use it yet.
  func startDaemon(refusal: DaemonError? = nil, version: String? = nil, failedUpdate: FailedUpdate? = nil) {
    state.withLock {
      $0.isInstalled = true
      $0.isRunning = true
      $0.refusal = refusal
      $0.status.startedAt += 60
      if let version { $0.status.version = version }
      $0.status.failedUpdate = failedUpdate
    }
  }

  /// The daemon goes away and another one takes its place.
  func restartDaemon(version: String? = nil, failedUpdate: FailedUpdate? = nil) {
    stopDaemon()
    startDaemon(version: version, failedUpdate: failedUpdate)
  }

  /// The daemon that runs says so.
  func fail(_ update: FailedUpdate?) {
    state.withLock {
      $0.status.failedUpdate = update
      for watcher in $0.watchers { watcher.yield($0.status) }
    }
  }

  func answerUpdates(_ answers: DaemonError?...) { state.withLock { $0.answers = answers } }

  func refuseNetworks() { state.withLock { $0.refusesNetworks = true } }

  func stopDaemon(uninstalling: Bool = false) {
    state.withLock {
      $0.isRunning = false
      if uninstalling { $0.isInstalled = false }
      for watcher in $0.watchers { watcher.finish(throwing: DaemonError.unreachable) }
      $0.watchers = []
    }
  }

  /// The command ends.
  func finish(_ outcome: ServiceOutcome = .done(warnings: [])) { state.withLock { $0.outcome = outcome } }

  // MARK: ServiceManager

  var isInstalled: Bool { state.withLock { $0.isInstalled } }

  func run(
    _ command: ServiceCommand, started: @escaping @MainActor @Sendable () -> Void
  ) async -> ServiceOutcome {
    let isByHand = state.withLock {
      $0.commands.append(command)
      $0.hasPassword = nil
      $0.outcome = nil
      return $0.isRunning && !$0.isInstalled
    }
    if isByHand {
      await started()
      return .failed(ServiceFailure(.problems([Problem(code: "other_daemon")]), detail: "", state: .notInstalled))
    }
    // A test that does not go on should fail, not wait forever.
    let end = ContinuousClock.now + .seconds(15)
    while state.withLock({ $0.hasPassword == nil }) {
      if Task.isCancelled { return .cancelled }
      if ContinuousClock.now > end { return unanswered() }
      try? await Task.sleep(for: .milliseconds(1))
    }
    guard state.withLock({ $0.hasPassword == true }) else { return .cancelled }
    await started()
    while ContinuousClock.now < end {
      if let outcome = state.withLock({ $0.outcome }) { return outcome }
      await Task.detached { try? await Task.sleep(for: .milliseconds(1)) }.value
    }
    return unanswered()
  }

  func openSignedProgram() -> SignedProgram? {
    isSigned ? SignedProgram(signature: Data("signature".utf8), file: .nullDevice) : nil
  }

  private func unanswered() -> ServiceOutcome {
    Issue.record("the test does not say what the user or the command does")
    return .failed(ServiceFailure(.noResult, detail: ""))
  }

  // MARK: Daemon

  func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error> {
    AsyncThrowingStream { continuation in
      state.withLock {
        guard $0.isRunning else { return continuation.finish(throwing: DaemonError.unreachable) }
        if let refusal = $0.refusal { return continuation.finish(throwing: refusal) }
        $0.watchers.append(continuation)
        continuation.yield($0.status)
      }
    }
  }

  func add(network: String, settings: NetworkSettings) async throws {
    try state.withLock {
      $0.calls.append("add \(network)")
      guard $0.isRunning else { throw DaemonError.unreachable }
      if $0.refusesNetworks { throw DaemonError.failed("no") }
      let isTailnet = if case .tailscale = settings { true } else { false }
      $0.status.networks.append(
        Network(
          name: network, kind: isTailnet ? .tailscale : .easyTier, state: isTailnet ? .needsLogin : .connecting))
      for watcher in $0.watchers { watcher.yield($0.status) }
    }
  }

  func remove(network: String) async throws {
    state.withLock { state in
      state.calls.append("remove \(network)")
      state.status.networks.removeAll { $0.id == network }
      for watcher in state.watchers { watcher.yield(state.status) }
    }
  }

  func login(network: String) async throws { state.withLock { $0.calls.append("login \(network)") } }

  func watchTraffic() -> AsyncThrowingStream<Traffic, any Error> { AsyncThrowingStream { _ in } }
  func ping(device: Device.ID, network: String) async throws -> Duration? { nil }
  func resolve(_ query: String) async throws -> [Destination] { [] }
  func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String) {
    (.tailscale(TailscaleSettings()), "my-mac")
  }
  func update(network: String, settings: NetworkSettings) async throws {}
  func logout(network: String) async throws {}
  func setPaused(_ paused: Bool, network: String) async throws {}
  func setInbound(_ allowed: Bool, network: String) async throws {}

  func replaceDaemon(with program: SignedProgram) async throws {
    let answer = state.withLock { state in
      state.updates += 1
      return state.answers.count > 1 ? state.answers.removeFirst() : state.answers[0]
    }
    if let answer { throw answer }
  }
}
