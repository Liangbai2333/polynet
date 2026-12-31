import Foundation
import PolynetFixtures
import PolynetModel
import Testing

/// When the app says that the daemon is gone.
@MainActor
@Suite struct AppStoreTests {
  private let daemon = ManualDaemon()
  private let clock = ManualClock()
  private let store: AppStore

  init() {
    store = AppStore(daemon: daemon, retryDelay: .seconds(1), patience: .seconds(5), clock: clock)
  }

  /// Runs the store while the test goes on.
  private func following(_ test: () async throws -> Void) async throws {
    let run = Task { await store.run() }
    defer { run.cancel() }
    try await test()
  }

  /// A daemon that answered, then went away. The store has noticed and waits to
  /// ask again.
  private func loseDaemon(_ error: DaemonError = .unreachable) async {
    await until { daemon.requests == 1 }
    daemon.send(Fixtures.status())
    await until { store.status != nil }
    daemon.fail(error)
    await until { clock.sleepers == 2 || store.status == nil }
  }

  @Test func firstFailureCountsAtOnce() async throws {
    try await following {
      await until { daemon.requests == 1 }
      daemon.fail(.unreachable)
      await until { store.connection == .lost(.unreachable) }
      #expect(store.lastStatus == nil)
    }
  }

  @Test func firstAnswerNeverComes() async throws {
    try await following {
      await until { daemon.requests == 1 && clock.sleepers == 1 }
      clock.advance(by: .milliseconds(4900))
      await settle()
      #expect(store.connection == .connecting)
      clock.advance(by: .milliseconds(100))
      await until { store.connection == .lost(.unreachable) }
    }
  }

  @Test func restartChangesNothing() async throws {
    try await following {
      await loseDaemon()
      for request in 2...4 {
        clock.advance(by: .seconds(1))
        await until { daemon.requests == request }
        daemon.fail(.unreachable)
        await until { clock.sleepers == 2 }
        #expect(store.status == Fixtures.status())
      }
      clock.advance(by: .seconds(1))
      await until { daemon.requests == 5 }
      daemon.send(Fixtures.status([Fixtures.home]))
      await until { store.status == Fixtures.status([Fixtures.home]) }
      // The time from before does not count any more.
      clock.advance(by: .seconds(60))
      await settle()
      #expect(store.status == Fixtures.status([Fixtures.home]))
    }
  }

  @Test func lostAfterAWhile() async throws {
    try await following {
      await loseDaemon()
      for request in 2...5 {
        clock.advance(by: .seconds(1))
        await until { daemon.requests == request }
        daemon.fail(.unreachable)
        await until { clock.sleepers == 2 }
      }
      #expect(store.status != nil)
      clock.advance(by: .seconds(1))
      await until { store.connection == .lost(.unreachable) }
      #expect(store.lastStatus == Fixtures.status())
    }
  }

  /// The daemon has its socket but neither answers nor fails.
  @Test func lostWhileARequestHangs() async throws {
    try await following {
      await loseDaemon()
      clock.advance(by: .seconds(1))
      await until { daemon.requests == 2 && clock.sleepers == 1 }
      clock.advance(by: .milliseconds(3900))
      await settle()
      #expect(store.status != nil)
      clock.advance(by: .milliseconds(100))
      await until { store.connection == .lost(.unreachable) }
    }
  }

  @Test(arguments: [DaemonError.notAllowed, .outdated, .misconfigured(Fixtures.mistakes)])
  func answersThatWaitingDoesNotChange(_ error: DaemonError) async throws {
    try await following {
      await loseDaemon(error)
      #expect(store.connection == .lost(error))
    }
  }

  /// When the file is right again, the daemon is away for a moment before it has
  /// started everything. That is not the time to say that it does not run.
  @Test(arguments: [true, false])
  func theConfigurationFileIsFixed(_ comesBack: Bool) async throws {
    let mistakes = AppStore.Connection.lost(.misconfigured(Fixtures.mistakes))
    try await following {
      await loseDaemon(.misconfigured(Fixtures.mistakes))
      await until { clock.sleepers == 1 }
      clock.advance(by: .seconds(1))
      await until { daemon.requests == 2 }
      daemon.fail(.unreachable)
      await until { clock.sleepers == 2 }
      #expect(store.connection == mistakes)
      clock.advance(by: .seconds(1))
      await until { daemon.requests == 3 }
      if comesBack {
        daemon.send(Fixtures.status())
        await until { store.connection == .connected(Fixtures.status()) }
      } else {
        daemon.fail(.unreachable)
        await until { clock.sleepers == 2 }
        #expect(store.connection == mistakes)
        clock.advance(by: .seconds(4))
        await until { store.connection == .lost(.unreachable) }
      }
    }
  }
}

/// Lets tasks go on until something happens, which takes a few milliseconds.
@MainActor
private func until(_ condition: () -> Bool, sourceLocation: SourceLocation = #_sourceLocation) async {
  let start = ContinuousClock.now
  while !condition() {
    guard start.duration(to: .now) < .seconds(2) else {
      Issue.record("It did not happen.", sourceLocation: sourceLocation)
      return
    }
    try? await Task.sleep(for: .milliseconds(1))
  }
}

/// Long enough for tasks to do what they should not.
private func settle() async { try? await Task.sleep(for: .milliseconds(50)) }
