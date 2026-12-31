import Foundation

/// The polynet in the app. The signature is why the daemon takes it without the
/// password of an administrator (docs/decisions.md ADR-041).
public struct SignedProgram: Sendable {
  /// What is in its signature file.
  public var signature: Data
  /// Is read once, from where it is.
  public var file: FileHandle

  public init(signature: Data, file: FileHandle) {
    self.signature = signature
    self.file = file
  }
}

/// What the app still knows when it is opened again.
public protocol UpdateMemory: Sendable {
  /// The version that was in the app when it last saw a daemon that was not
  /// older. If an older one runs with the same app, somebody wanted it back.
  var versionThatRan: String? { get nonmutating set }
}

/// Has the daemon replace itself with the polynet in the app.
@MainActor
struct SelfUpdate {
  enum Outcome: Equatable {
    /// A daemon runs that is not older than the app.
    case done
    case failed(ServiceFailure)
    /// Another program is changing the service. Nothing has changed.
    case busy
    /// The daemon does not do it, but an administrator can. Nothing has changed.
    case refused
  }

  let store: AppStore
  let version: String
  /// How long the installation may take.
  let patience: Duration

  /// Started is called when the installation has begun, or may have. It can still
  /// come to nothing.
  func run(_ program: SignedProgram, started: () -> Void) async -> Outcome {
    guard let before = store.status else { return .refused }
    var detail = "The daemon began the update."
    do {
      try await store.daemon.replaceDaemon(with: program)
    } catch {
      switch DaemonError.of(error) {
      case .unreachable: detail = "The connection broke before the daemon answered."
      case .refused(let problems) where problems.contains { $0.code == Problem.serviceBusy }: return .busy
      case .refused(let problems) where problems.contains { $0.code == Problem.updateNotNewer }: return .done
      case .refused, .outdated, .notAllowed, .misconfigured, .failed: return .refused
      }
    }
    started()
    return await outcome(after: before)
      ?? .failed(
        ServiceFailure(
          .noResult, detail: "\(detail) Its result is not known after \(patience).",
          state: store.status == nil ? .unknown : .running))
  }

  /// Nil if nothing is known in time.
  private func outcome(after before: DaemonStatus) async -> Outcome? {
    // What the daemon says until it has forgotten the last failure.
    var old = before.failedUpdate
    var outcome: Outcome?
    await wait(atMost: patience) {
      guard let status = store.status else { return false }
      if status.isOlder(than: version) == false {
        outcome = .done
        return true
      }
      if status.failedUpdate == nil || status.startedAt != before.startedAt { old = nil }
      guard let failed = status.failedUpdate, failed.version == version, failed != old else { return false }
      outcome = failed.wasBusy ? .busy : .failed(ServiceFailure(failed))
      return true
    }
    return outcome
  }
}

extension DaemonStatus {
  /// Builds of commits count too. Nil if it is not known, because one of them is
  /// not a version, like that of what go run starts.
  func isOlder(than version: String) -> Bool? {
    guard let running = Version(self.version), let other = Version(version) else { return nil }
    return running < other
  }
}

extension ServiceFailure {
  /// The daemon that says this is the one from before.
  init(_ update: FailedUpdate) {
    self.init(
      update.problems.isEmpty ? .interrupted : .problems(update.problems), detail: update.detail, state: .running)
  }
}
