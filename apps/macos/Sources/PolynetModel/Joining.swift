import Foundation
import Observation

/// Joins a network: what the user fills in, and the steps from there until the
/// network can be shown.
@MainActor
@Observable
public final class Joining {
  public enum Step {
    case form
    /// The daemon is adding the network. The first time, the background service
    /// is installed before that.
    case adding
    /// Tailnets only.
    case login(Login)
    /// The user does not want the network after all, and it is being removed.
    case cancelling(Login?)
  }

  public enum Outcome: Equatable, Sendable {
    /// Something in the form has to change first; it says what. Or this network
    /// or another one is being joined already.
    case refused
    /// There is no background service, because the user did not enter a password
    /// or because it could not be installed. The service knows which. The form is
    /// as it was.
    case notInstalled
    case joined(Network.ID)
    /// Nothing is left of the network. With an error, it could not be removed.
    case cancelled(DaemonError?)
  }

  public var form: NetworkForm
  public private(set) var step: Step = .form

  private let pace: Login.Pace
  private var isCancelled = false
  @ObservationIgnored private var installation: Task<Bool, Never>?

  public init(_ form: NetworkForm, pace: Login.Pace = Login.Pace()) {
    self.form = form
    self.pace = pace
  }

  /// The user can change the form and send it.
  public var isEditing: Bool {
    if case .form = step { true } else { false }
  }

  /// Joins the network in the form, and installs the background service first if
  /// there is none. Open shows a page in the browser. The service keeps this
  /// until it has worked or was cancelled; if the form comes back, until leave.
  public func submit(
    to store: AppStore, with service: Service, open: @escaping @MainActor (URL) -> Bool
  ) async -> Outcome {
    guard isEditing else { return .refused }
    form.check(networks: store.networks)
    guard !form.hasMistakes, service.keep(self) else { return .refused }

    let outcome = await join(store, service, open)
    switch outcome {
    case .joined, .cancelled: service.release(self)
    case .refused, .notInstalled: break
    }
    return outcome
  }

  /// Waits until the user has left the form, and forgets it then. Returns without
  /// that when they send it again.
  public func leave(_ service: Service, when hasLeft: @MainActor () -> Bool) async {
    await wait { !isEditing || hasLeft() }
    if isEditing { service.release(self) }
  }

  private func join(
    _ store: AppStore, _ service: Service, _ open: @escaping @MainActor (URL) -> Bool
  ) async -> Outcome {
    step = .adding
    if service.needsInstallation {
      let installation = Task { await service.install() }
      self.installation = installation
      guard await installation.value else {
        step = .form
        return isCancelled ? .cancelled(nil) : .notInstalled
      }
    }
    // The window shows the installation until then. Otherwise it would say for a
    // moment that there is no network.
    defer { service.finishInstalling() }
    if isCancelled { return .cancelled(nil) }

    let daemon = store.daemon
    let network = form.network
    // Also those from before the service was removed, if it was.
    let networks = store.networks
    do {
      try await daemon.add(network: network, settings: form.settings)
    } catch {
      if isCancelled { return .cancelled(nil) }
      form.refuse(.of(error), networks: networks)
      step = .form
      return .refused
    }
    // The daemon has it now.
    form.secret = ""

    var login: Login?
    if form.kind == .tailscale, !isCancelled {
      let started = Login(network: network, controlURL: controlURL, pace: pace)
      login = started
      step = .login(started)
      service.finishInstalling()
      if await started.run(daemon, open: open) { isCancelled = false }
    }
    // A network that the store does not know has no page yet.
    await wait { isCancelled || store.networks.contains(network) }
    if isCancelled {
      step = .cancelling(login)
      // The user may have logged in while they cancelled. Then the network
      // stays, because the tailnet has this Mac now.
      guard await isLoggedIn(network, daemon) else { return .cancelled(await remove(network, daemon)) }
    }
    return .joined(network)
  }

  /// Stops joining. Submit then removes the network, unless it is logged in, and
  /// returns.
  public func cancel() {
    isCancelled = true
    // Only has an effect while the user is asked for the password.
    installation?.cancel()
    if case .login(let login) = step { login.cancel() }
  }

  private var controlURL: String {
    if case .tailscale(let settings) = form.settings { settings.controlURL } else { "" }
  }

  private func isLoggedIn(_ network: Network.ID, _ daemon: any Daemon) async -> Bool {
    let status = try? await daemon.watchStatus().first { @Sendable _ in true }
    guard let status = status?.networks.first(where: { $0.id == network }) else { return false }
    return status.kind == .tailscale && (status.state == .connected || status.state == .connecting)
  }

  private func remove(_ network: Network.ID, _ daemon: any Daemon) async -> DaemonError? {
    do {
      try await daemon.remove(network: network)
      return nil
    } catch {
      return .of(error)
    }
  }
}

extension AppStore {
  /// The names of all networks, in the order of the configuration.
  var networks: [Network.ID] { status?.networks.map(\.id) ?? [] }
}

/// Waits until a condition holds. It may depend on anything that is observable.
/// Also returns when the task is cancelled, or when it takes longer than the
/// limit.
@MainActor
func wait(atMost limit: Duration? = nil, until condition: @MainActor () -> Bool) async {
  let end = limit.map { ContinuousClock.now + $0 }
  while !Task.isCancelled {
    var holds = false
    var timer: Task<Void, Never>?
    let changes = AsyncStream<Never> { continuation in
      holds = withObservationTracking(condition) { continuation.finish() }
      guard !holds, let end else { return }
      timer = Task {
        try? await Task.sleep(until: end)
        continuation.finish()
      }
    }
    if holds { return }
    for await _ in changes {}
    timer?.cancel()
    if let end, end <= .now { return }
  }
}
