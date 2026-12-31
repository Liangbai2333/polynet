import Foundation
import Observation

/// Logs in to a tailnet: asks the daemon for a login, opens the page that it
/// gives in the browser, and waits until the user is done there.
///
/// The daemon forgets a login when it stops, so after a restart this asks again.
@MainActor
@Observable
public final class Login {
  public enum Phase: Equatable, Sendable {
    /// There is no page yet.
    case preparing(Delay)
    /// The user has to log in on this page.
    case waiting(URL, Page)
    /// The user is done, and the network is connecting.
    case connecting
    case connected
    /// The control server sent a link that is not opened; see mayOpen.
    case unsafeLink(URL)
    case failed(DaemonError)
    /// The daemon went away. This goes on when it is back.
    case interrupted
  }

  /// Why there is no page yet.
  public enum Delay: Sendable {
    /// It usually takes a second or two.
    case usual
    /// The control server has not answered for a while.
    case long
    case offline
  }

  public enum Page: Sendable {
    case opened
    /// It takes the place of one that was opened and is of no use any more. The
    /// browser does not open again by itself for it: the user may be away, and
    /// would come back to many of them.
    case replaced
    /// The browser could not be opened.
    case notOpened
  }

  /// How long things may take. Tests are not that patient.
  public struct Pace: Sendable {
    /// Until the user hears that the control server does not answer.
    var link: Duration = .seconds(15)
    /// Until the page of the network takes over, which says why it does not
    /// connect.
    var connection: Duration = .seconds(10)
    /// For the user to see that it worked.
    var success: Duration = .milliseconds(1100)
    /// Until the daemon is asked again after it did not answer.
    var retry: Duration = .seconds(1)

    public init() {}
  }

  public let network: Network.ID
  public private(set) var phase: Phase = .preparing(.usual)

  /// What the user entered as the control server. Nil if only the daemon knows.
  private var controlURL: String?
  private let pace: Pace
  private var isLoggedIn = false
  private var isCancelled = false
  private var attempt: Task<Void, Never>?
  private var timer: Task<Void, Never>?

  public init(network: Network.ID, controlURL: String? = nil, pace: Pace = Pace()) {
    self.network = network
    self.controlURL = controlURL
    self.pace = pace
  }

  /// Returns true once the network needs nothing more from the user, or false
  /// after cancel. True does not mean that the network is connected: the
  /// tailnet's admin may have to approve this Mac first.
  ///
  /// Open shows a page in the browser and says whether that worked.
  public func run(_ daemon: any Daemon, open: @escaping @MainActor (URL) -> Bool) async -> Bool {
    while !isLoggedIn, !isCancelled {
      let attempt = Task { await follow(daemon, open: open) }
      self.attempt = attempt
      await attempt.value
    }
    timer?.cancel()
    return isLoggedIn
  }

  /// Does nothing if the user is logged in already.
  public func cancel() {
    guard !isLoggedIn else { return }
    isCancelled = true
    attempt?.cancel()
  }

  /// Asks for another login, after one failed or takes too long.
  public func retry() {
    guard !isLoggedIn else { return }
    attempt?.cancel()
  }

  /// Opens the page once more.
  public func reopen(with open: @MainActor (URL) -> Bool) {
    guard case .waiting(let url, _) = phase else { return }
    phase = .waiting(url, open(url) ? .opened : .notOpened)
  }

  /// Whether to open a link that came from the control server. Links of other
  /// kinds could start any app on this Mac. Http is only fine if the user chose
  /// a control server without https.
  static func mayOpen(_ url: URL, controlURL: String) -> Bool {
    guard let host = url.host(), !host.isEmpty else { return false }
    return switch url.scheme?.lowercased() {
    case "https": true
    case "http": controlURL.lowercased().hasPrefix("http://")
    default: false
    }
  }

  // MARK: One attempt

  /// Asks for a login and follows it, until the user is logged in or the task is
  /// cancelled.
  private func follow(_ daemon: any Daemon, open: @MainActor (URL) -> Bool) async {
    timer?.cancel()
    timer = nil
    enter(.preparing(.usual))
    // The daemon that was asked, known by when it started.
    var asked: Date?
    var link: URL?
    while !Task.isCancelled {
      do {
        following: for try await status in daemon.watchStatus() {
          switch news(in: status, hasAsked: asked == status.startedAt) {
          case .needsLogin:
            asked = status.startedAt
            enter(.preparing(.usual))
            do {
              try await daemon.login(network: network)
            } catch DaemonError.unreachable {
              asked = nil
              throw DaemonError.unreachable
            } catch {
              if !Task.isCancelled { enter(.failed(.of(error))) }
            }
            // The stream may still have a status from before, with the link or
            // the failure of an earlier login. A new one starts with the present.
            break following
          case .link(let url) where url != link:
            let page = link == nil ? nil : Page.replaced
            link = url
            if url.scheme?.lowercased() == "http", controlURL == nil {
              controlURL = await controlURL(from: daemon)
            }
            if Self.mayOpen(url, controlURL: controlURL ?? "") {
              enter(.waiting(url, page ?? (open(url) ? .opened : .notOpened)))
            } else {
              enter(.unsafeLink(url))
            }
          case .link:
            break
          case .connecting:
            // Without a link, the daemon is only trying the login that it had.
            if link != nil || asked == nil { enter(.connecting) }
          case .needsApproval:
            isLoggedIn = true
            return
          case .connected:
            isLoggedIn = true
            enter(.connected)
            try? await Task.sleep(for: pace.success)
            return
          case .failed(let error):
            enter(.failed(error))
          case .nothing:
            wait(isOffline: status.isOffline)
          }
        }
      } catch {
        guard !Task.isCancelled else { return }
        let error = DaemonError.of(error)
        enter(error == .unreachable ? .interrupted : .failed(error))
        try? await Task.sleep(for: pace.retry)
      }
    }
  }

  /// What a status means for the login.
  private enum News {
    case needsLogin
    case link(URL)
    case connecting, connected, needsApproval
    case failed(DaemonError)
    case nothing
  }

  private func news(in status: DaemonStatus, hasAsked: Bool) -> News {
    guard let network = status.networks.first(where: { $0.id == network }) else {
      // Removed, perhaps by the command line.
      return .failed(.refused([Problem(code: "network_not_found", params: ["network": network])]))
    }
    switch network.condition {
    case .connected: return .connected
    case .needsApproval: return .needsApproval
    case .paused: return .failed(.refused([Problem(code: "network_paused", params: ["network": network.name])]))
    case .failed: return .failed(.refused(network.problems))
    case .needsLogin, .connecting, .cannotConnect: break
    }
    if hasAsked {
      // Not login_expired: that is why the user logs in, and it stays until the
      // network is connected.
      if let problem = network.problems.first(where: { $0.code == "login_failed" }) {
        return .failed(.refused([problem]))
      }
      if let url = network.loginURL { return .link(url) }
    }
    if network.state == .connecting { return .connecting }
    return hasAsked ? .nothing : .needsLogin
  }

  /// There is no link, or not any more. One that the user has got stays: the
  /// daemon takes it back as soon as the user is done with it.
  private func wait(isOffline: Bool) {
    switch phase {
    case .waiting, .unsafeLink, .failed: break
    case .preparing(let delay) where isOffline == (delay == .offline): break
    default: enter(.preparing(isOffline ? .offline : .usual))
    }
  }

  private func controlURL(from daemon: any Daemon) async -> String {
    guard case .tailscale(let settings) = try? await daemon.settings(network: network).settings else { return "" }
    return settings.controlURL
  }

  private func enter(_ new: Phase) {
    guard new != phase || timer == nil else { return }
    phase = new
    timer?.cancel()
    timer =
      switch new {
      case .preparing(.usual): after(pace.link) { $0.enter(.preparing(.long)) }
      case .connecting:
        after(pace.connection) {
          $0.isLoggedIn = true
          $0.attempt?.cancel()
        }
      default: nil
      }
  }

  private func after(_ delay: Duration, _ action: @escaping @MainActor (Login) -> Void) -> Task<Void, Never> {
    Task {
      try? await Task.sleep(for: delay)
      if !Task.isCancelled { action(self) }
    }
  }
}

extension DaemonError {
  static func of(_ error: any Error) -> DaemonError {
    error as? DaemonError ?? .failed(String(describing: error))
  }
}
