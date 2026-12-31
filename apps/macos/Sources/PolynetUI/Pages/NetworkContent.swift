import PolynetModel

/// What the page of a network shows under its name.
enum NetworkContent: Equatable {
  /// This Mac in the network, the traffic, the devices and the LANs.
  case details
  /// The same, and that the network has lost its servers: its devices are still
  /// there, and those with a direct path may work.
  case detailsWithoutServers(FakeIP?)
  case paused
  case connecting
  /// This Mac has no network connection, so none of the networks has one.
  case offline
  /// The user never logged in, or logged out.
  case needsLogin
  /// The login stopped working without the user logging out.
  case loginExpired
  case loginFailed(detail: String)
  case needsApproval
  case cannotConnect
  case fakeIP(FakeIP)
  case startFailed(detail: String)

  /// The address that a proxy made up for a server that the network needs.
  struct FakeIP: Equatable {
    var host: String
    var address: String
  }

  /// The network as `reconnecting` returns it.
  init(_ network: Network, isOffline: Bool) {
    func param(_ code: String, _ name: String) -> String? {
      network.problems.first { $0.code == code }.map { $0.params[name] ?? "" }
    }
    switch network.condition {
    case .connected: self = .details
    case .paused: self = .paused
    case .connecting: self = isOffline ? .offline : .connecting
    case .needsApproval: self = .needsApproval
    case .needsLogin:
      if let detail = param(Problem.loginFailed, "detail") {
        self = .loginFailed(detail: detail)
      } else {
        self = network.isLoginExpired ? .loginExpired : .needsLogin
      }
    case .cannotConnect:
      var fakeIP: FakeIP?
      if let host = param(Problem.fakeIP, "host"), let address = param(Problem.fakeIP, "address") {
        fakeIP = FakeIP(host: host, address: address)
      }
      if network.state == .connected {
        self = .detailsWithoutServers(fakeIP)
      } else {
        self = fakeIP.map { .fakeIP($0) } ?? .cannotConnect
      }
    case .failed: self = .startFailed(detail: param(Problem.networkStartFailed, "detail") ?? "")
    }
  }
}

extension Network {
  var isLoginExpired: Bool {
    condition == .needsLogin && problems.contains { $0.code == Problem.loginExpired }
  }

  /// The network as the pages show it while this Mac is offline or the daemon
  /// is being updated: whether it was connected or could not connect before, it
  /// will be connected again without the user.
  func reconnecting(_ isReconnecting: Bool) -> Network {
    guard isReconnecting, [.connected, .connecting, .cannotConnect].contains(condition) else { return self }
    var network = self
    network.state = .connecting
    network.problems = []
    return network
  }
}

extension Problem {
  fileprivate static let loginFailed = "login_failed"
  fileprivate static let networkStartFailed = "network_start_failed"
}
