import Foundation
import PolynetModel
import Synchronization

/// Time that passes only when the test says so.
final class ManualClock: Clock {
  struct Instant: InstantProtocol {
    var offset: Duration
    func advanced(by duration: Duration) -> Instant { Instant(offset: offset + duration) }
    func duration(to other: Instant) -> Duration { other.offset - offset }
    static func < (a: Instant, b: Instant) -> Bool { a.offset < b.offset }
  }

  private struct State {
    var now = Instant(offset: .zero)
    var sleepers: [UUID: (until: Instant, wake: CheckedContinuation<Void, any Error>)] = [:]
  }

  private let state = Mutex(State())

  var now: Instant { state.withLock { $0.now } }
  var minimumResolution: Duration { .zero }
  var sleepers: Int { state.withLock { $0.sleepers.count } }

  func sleep(until deadline: Instant, tolerance: Duration?) async throws {
    let id = UUID()
    try await withTaskCancellationHandler {
      try await withCheckedThrowingContinuation { wake in
        let isOver = state.withLock { state in
          if Task.isCancelled || deadline <= state.now { return true }
          state.sleepers[id] = (deadline, wake)
          return false
        }
        if isOver { wake.resume() }
      }
    } onCancel: {
      state.withLock { $0.sleepers.removeValue(forKey: id) }?.wake.resume(throwing: CancellationError())
    }
  }

  func advance(by duration: Duration) {
    let awake = state.withLock { state in
      state.now = state.now.advanced(by: duration)
      let awake = state.sleepers.filter { $0.value.until <= state.now }
      for id in awake.keys { state.sleepers.removeValue(forKey: id) }
      return awake.values.map(\.wake)
    }
    for wake in awake { wake.resume() }
  }
}

/// Says what the test tells it to. It neither answers nor fails otherwise.
final class ManualDaemon: Daemon {
  private struct State {
    var requests = 0
    var watcher: AsyncThrowingStream<DaemonStatus, any Error>.Continuation?
  }

  private let state = Mutex(State())

  /// How many times the status was asked for.
  var requests: Int { state.withLock { $0.requests } }

  func send(_ status: DaemonStatus) { _ = state.withLock { $0.watcher }?.yield(status) }
  func fail(_ error: DaemonError) { state.withLock { $0.watcher }?.finish(throwing: error) }

  func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error> {
    AsyncThrowingStream { watcher in
      state.withLock { $0 = State(requests: $0.requests + 1, watcher: watcher) }
    }
  }

  func watchTraffic() -> AsyncThrowingStream<Traffic, any Error> { AsyncThrowingStream { _ in } }
  func ping(device: Device.ID, network: String) async throws -> Duration? { nil }
  func resolve(_ query: String) async throws -> [Destination] { [] }
  func add(network: String, settings: NetworkSettings) async throws {}
  func remove(network: String) async throws {}
  func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String) {
    throw DaemonError.unreachable
  }
  func update(network: String, settings: NetworkSettings) async throws {}
  func login(network: String) async throws {}
  func logout(network: String) async throws {}
  func setPaused(_ paused: Bool, network: String) async throws {}
  func setInbound(_ allowed: Bool, network: String) async throws {}
  func replaceDaemon(with program: SignedProgram) async throws {}
}
