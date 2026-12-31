import Observation

/// What the app knows, for all its windows.
@MainActor
@Observable
public final class AppStore {
  public enum Connection: Equatable, Sendable {
    /// Nothing is known yet; this lasts a moment after the app starts.
    case connecting
    /// Stays for a moment when the daemon goes away, so that nothing changes on
    /// the screen when it only restarts.
    case connected(DaemonStatus)
    case lost(DaemonError)
  }

  public private(set) var connection: Connection
  /// What the daemon said last, also after it is lost.
  public private(set) var lastStatus: DaemonStatus?
  /// Up to date only while watchTraffic runs.
  public private(set) var traffic: TrafficMeter

  /// For what only one page needs, such as the latency of its device.
  public let daemon: any Daemon
  /// How long to wait before asking a daemon again that did not answer.
  private let retryDelay: Duration
  /// How long a daemon may be away before it is lost: longer than it takes to
  /// start again.
  private let patience: Duration
  private let clock: any Clock<Duration>

  /// Runs while the daemon is away but not lost yet.
  @ObservationIgnored private var countdown: Task<Void, Never>?
  /// Why the daemon does not answer.
  @ObservationIgnored private var reason = DaemonError.unreachable

  public init(
    daemon: any Daemon, connection: Connection = .connecting, traffic: TrafficMeter = TrafficMeter(),
    retryDelay: Duration = .seconds(1), patience: Duration = .seconds(5), clock: any Clock<Duration> = ContinuousClock()
  ) {
    self.daemon = daemon
    self.connection = connection
    self.traffic = traffic
    self.retryDelay = retryDelay
    self.patience = patience
    self.clock = clock
    lastStatus = status
  }

  public var status: DaemonStatus? {
    if case .connected(let status) = connection { status } else { nil }
  }

  /// Follows the daemon until the task is cancelled, also across restarts of
  /// the daemon.
  public func run() async {
    defer { stopCountdown() }
    // The first answer may also never come.
    startCountdown()
    while !Task.isCancelled {
      do {
        for try await status in daemon.watchStatus() {
          stopCountdown()
          connection = .connected(status)
          lastStatus = status
        }
        reason = .unreachable
      } catch {
        reason = error as? DaemonError ?? .failed(String(describing: error))
      }
      guard !Task.isCancelled else { return }
      switch reason {
      // The daemon has answered.
      case .notAllowed, .outdated, .misconfigured: lose()
      default: if mayReturn { startCountdown() } else { lose() }
      }
      try? await clock.sleep(for: retryDelay)
    }
  }

  /// Whether the daemon was there a moment ago and can be back soon. It also goes
  /// away for a moment when its configuration file has been fixed.
  private var mayReturn: Bool {
    switch connection {
    case .connected, .lost(.misconfigured): true
    default: false
    }
  }

  /// Not part of the loop in run, because a request to a daemon that hangs may
  /// neither get an answer nor fail.
  private func startCountdown() {
    guard countdown == nil else { return }
    countdown = Task {
      try? await clock.sleep(for: patience)
      if !Task.isCancelled { lose() }
    }
  }

  private func stopCountdown() {
    countdown?.cancel()
    countdown = nil
  }

  private func lose() {
    stopCountdown()
    // Only if it is different, so that no view is drawn again every second
    // while the daemon is away.
    if connection != .lost(reason) { connection = .lost(reason) }
  }

  /// Follows the traffic until the task is cancelled. Every window that shows
  /// some runs this while it is visible.
  public func watchTraffic() async {
    while !Task.isCancelled {
      do {
        for try await traffic in daemon.watchTraffic() { self.traffic.add(traffic) }
      } catch {}
      try? await clock.sleep(for: retryDelay)
    }
  }
}
