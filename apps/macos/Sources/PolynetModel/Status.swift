import Foundation

/// The full state of the daemon. Each new one replaces the one before.
public struct DaemonStatus: Equatable, Sendable {
  public var version: String
  public var startedAt: Date
  /// In configuration order: the first network with a name or an address wins.
  public var networks: [Network]
  /// Problems that belong to no single network, such as conflicts.
  public var problems: [Problem]
  /// This Mac has no network connection at all, so no network is connected.
  public var isOffline: Bool
  /// The last time that the daemon was to replace itself, if that did not work.
  public var failedUpdate: FailedUpdate?

  public init(
    version: String, startedAt: Date, networks: [Network], problems: [Problem] = [], isOffline: Bool = false,
    failedUpdate: FailedUpdate? = nil
  ) {
    self.version = version
    self.startedAt = startedAt
    self.networks = networks
    self.problems = problems
    self.isOffline = isOffline
    self.failedUpdate = failedUpdate
  }
}

/// A version that the daemon could not replace itself with. It remembers that
/// when it starts again.
public struct FailedUpdate: Equatable, Sendable {
  public var version: String
  /// Empty if the update was interrupted, for example because the Mac was turned
  /// off.
  public var problems: [Problem]
  /// In English, for a bug report.
  public var detail: String

  public init(version: String, problems: [Problem], detail: String) {
    self.version = version
    self.problems = problems
    self.detail = detail
  }

  /// It did not get further than that another program was changing the service,
  /// so nothing has moved, and it can be tried again.
  var wasBusy: Bool { problems.contains { $0.code == Problem.serviceBusy } }
}

public struct Network: Identifiable, Equatable, Sendable {
  public enum Kind: Sendable { case tailscale, easyTier }
  public enum State: Sendable { case stopped, starting, needsLogin, connecting, connected, failed }

  public var id: String { name }
  public var name: String
  public var kind: Kind
  public var state: State
  public var isPaused: Bool
  /// Whether the network's devices may connect to this Mac.
  public var allowsInbound: Bool
  /// Set while a login waits for the user.
  public var loginURL: URL?
  public var problems: [Problem]
  /// This Mac in the network.
  public var hostName: String
  public var addresses: [String]
  /// Sorted by name.
  public var devices: [Device]
  /// Ranges that have other addresses on this Mac, because they were taken.
  public var mappings: [Mapping]
  /// Tailnets only, and only when it is known.
  public var magicDNS: MagicDNS?

  public init(
    name: String, kind: Kind, state: State, isPaused: Bool = false, allowsInbound: Bool = false,
    loginURL: URL? = nil, problems: [Problem] = [], hostName: String = "", addresses: [String] = [],
    devices: [Device] = [], mappings: [Mapping] = [], magicDNS: MagicDNS? = nil
  ) {
    self.name = name
    self.kind = kind
    self.state = state
    self.isPaused = isPaused
    self.allowsInbound = allowsInbound
    self.loginURL = loginURL
    self.problems = problems
    self.hostName = hostName
    self.addresses = addresses
    self.devices = devices
    self.mappings = mappings
    self.magicDNS = magicDNS
  }

  /// How the network is doing, as the user should see it.
  public enum Condition: Sendable {
    case connected, connecting, paused, needsLogin
    /// Logged in, but the tailnet's admin has to let this Mac in first.
    case needsApproval
    /// The daemon has not reached the network for a while and keeps trying. A
    /// tailnet that was connected before still has its devices, and those with a
    /// direct path may work.
    case cannotConnect
    /// It does not try any more; the problems say why.
    case failed
  }

  public var condition: Condition {
    if isPaused { return .paused }
    let codes = Set(problems.map(\.code))
    let isStuck = !codes.isDisjoint(with: [Problem.cannotConnect, Problem.fakeIP])
    switch state {
    case .connected: return isStuck ? .cannotConnect : .connected
    case .needsLogin: return .needsLogin
    case .failed: return .failed
    case .stopped, .starting, .connecting:
      if codes.contains(Problem.needsApproval) { return .needsApproval }
      return isStuck ? .cannotConnect : .connecting
    }
  }

  /// As lists show them: the ones that are online first.
  public var orderedDevices: [Device] { devices.filter(\.isOnline) + devices.filter { !$0.isOnline } }

  public var onlineCount: Int { devices.count(where: \.isOnline) }
  public var offlineCount: Int { devices.count - onlineCount }
}

/// Whether a tailnet has names of its own for its devices, and in which domain.
public struct MagicDNS: Equatable, Sendable {
  public var isEnabled: Bool
  /// "tail1234.ts.net"
  public var suffix: String

  public init(isEnabled: Bool, suffix: String) {
    self.isEnabled = isEnabled
    self.suffix = suffix
  }
}

/// Another device in a network.
public struct Device: Identifiable, Equatable, Sendable {
  public enum Path: Equatable, Sendable {
    case unknown
    case direct
    /// Nil if it is not known by what.
    case relayed(Relay?)
  }

  public enum Relay: Equatable, Sendable {
    /// A server of Tailscale: a region's code, "tok", and its name in English.
    case server(code: String, name: String)
    /// Another device in the network; the name may be empty.
    case device(name: String)
  }

  /// Stable within its network, and only there.
  public var id: String
  /// The <host> in <host>.<network>.
  public var name: String
  /// Its addresses in the network.
  public var addresses: [String]
  /// The addresses to use for it on this Mac. Empty if it cannot be reached.
  public var localAddresses: [String]
  /// The LAN ranges behind it.
  public var routes: [String]
  public var isOnline: Bool
  public var path: Path
  /// Whether the name alone, without the network's, leads to this device.
  public var hasShortName: Bool
  /// As the device reports it: "linux", "macOS", "windows", "iOS", "android".
  /// Empty if it is not known, as always in EasyTier networks.
  public var system: String
  /// Where the device is if the path is direct, "203.0.113.5:41641". Empty if
  /// it is not known.
  public var endpoint: String

  public init(
    id: String, name: String, addresses: [String], localAddresses: [String]? = nil, routes: [String] = [],
    isOnline: Bool = true, path: Path = .direct, hasShortName: Bool = true, system: String = "", endpoint: String = ""
  ) {
    self.id = id
    self.name = name
    self.addresses = addresses
    self.localAddresses = localAddresses ?? addresses
    self.routes = routes
    self.isOnline = isOnline
    self.path = path
    self.hasShortName = hasShortName
    self.system = system
    self.endpoint = endpoint
  }

  public var isRelayed: Bool {
    if case .relayed = path { true } else { false }
  }
}

/// A range of a network's addresses and what stands for it on this Mac.
public struct Mapping: Equatable, Sendable {
  public var remote: String
  /// Nil if there was no room: the range cannot be reached.
  public var local: String?
  /// What has the range: the LAN that this Mac is in, earlier networks, or both.
  public var isTakenByLAN: Bool
  public var takenBy: [String]

  public init(remote: String, local: String?, isTakenByLAN: Bool = false, takenBy: [String] = []) {
    self.remote = remote
    self.local = local
    self.isTakenByLAN = isTakenByLAN
    self.takenBy = takenBy
  }
}

/// A problem that the daemon reports. The app chooses the words; the codes and
/// their parameters are listed in docs/architecture.md.
public struct Problem: Equatable, Hashable, Sendable {
  public static let cannotConnect = "cannot_connect"
  public static let fakeIP = "fake_ip"
  public static let invalidConfig = "invalid_config"
  /// Beside State.needsLogin: this Mac was logged in, and the user did not log
  /// out. Most often the key expired; the tailnet's admin can also remove it.
  public static let loginExpired = "login_expired"
  public static let networkExists = "network_exists"
  public static let needsApproval = "needs_approval"
  /// Another program is changing the service.
  public static let serviceBusy = "service_busy"
  /// What the daemon should replace itself with is not a later version.
  public static let updateNotNewer = "update_not_newer"

  public var code: String
  public var params: [String: String]

  public init(code: String, params: [String: String] = [:]) {
    self.code = code
    self.params = params
  }
}
