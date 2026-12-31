import Foundation
import PolynetModel

/// What the overview and the panel say at the top about all networks together.
/// The menu bar icon says the same.
struct Headline: Equatable {
  enum Title: Hashable {
    case connected(count: Int)
    case connecting
    /// No network is connected, and none will be without the user.
    case noneConnected
    case allPaused
    case offline
    case updating
  }

  enum Detail: Hashable {
    case devices(online: Int, offline: Int)
    case paused(network: String, online: Int)
    case severalPaused(count: Int, online: Int)
    /// The network needs the user, or something else is wrong with it.
    case trouble(network: String, Trouble)
    case severalTroubles(count: Int)
    /// More about the title.
    case connecting, allPaused, offline, updating
  }

  enum Trouble: Hashable { case needsLogin, loginExpired, needsApproval, cannotConnect, failed }

  var title: Title
  var detail: Detail

  /// Whether each network is connected, for the dots of the icon. There are none
  /// while the daemon is being updated, because nothing is known then.
  var dots: [Bool]

  var connected: Int { if case .connected(let count) = title { count } else { 0 } }

  /// How many networks need the user.
  var troubles: Int {
    switch detail {
    case .trouble: 1
    case .severalTroubles(let count): count
    default: 0
    }
  }

  init(_ status: DaemonStatus, isUpdating: Bool) {
    let networks = status.networks
    let connected = networks.filter { $0.condition == .connected }
    let online = connected.reduce(0) { $0 + $1.onlineCount }
    let paused = networks.filter { $0.condition == .paused }
    let troubles = networks.compactMap { network in Trouble(network).map { (network.name, $0) } }
    dots = isUpdating ? [] : networks.map { $0.condition == .connected && !status.isOffline }

    if isUpdating {
      (title, detail) = (.updating, .updating)
      return
    }
    if paused.count == networks.count {
      (title, detail) = (.allPaused, .allPaused)
      return
    }
    if status.isOffline {
      (title, detail) = (.offline, .offline)
      return
    }
    if !connected.isEmpty {
      title = .connected(count: connected.count)
    } else if networks.contains(where: { $0.condition == .connecting }) {
      title = .connecting
    } else {
      title = .noneConnected
    }
    // What the user has to do something about comes first. The cards say the
    // rest.
    if let (network, trouble) = troubles.first {
      detail = troubles.count == 1 ? .trouble(network: network, trouble) : .severalTroubles(count: troubles.count)
    } else if connected.isEmpty {
      detail = .connecting
    } else if let network = paused.first {
      detail =
        paused.count == 1
        ? .paused(network: network.name, online: online) : .severalPaused(count: paused.count, online: online)
    } else {
      detail = .devices(online: online, offline: connected.reduce(0) { $0 + $1.offlineCount })
    }
  }
}

extension Headline.Trouble {
  init?(_ network: Network) {
    switch network.condition {
    case .connected, .connecting, .paused: return nil
    case .needsLogin: self = network.isLoginExpired ? .loginExpired : .needsLogin
    case .needsApproval: self = .needsApproval
    case .cannotConnect: self = .cannotConnect
    case .failed: self = .failed
    }
  }
}

extension Headline.Title {
  /// The same for all that only differ in a number, which rolls. Everything else
  /// fades into the next one.
  var topic: Self { if case .connected = self { .connected(count: 0) } else { self } }

  var text: LocalizedStringResource {
    switch self {
    case .connected(let count): L10n.overviewConnected(count: count)
    case .connecting: L10n.overviewConnecting
    case .noneConnected: L10n.overviewNoneConnected
    case .allPaused: L10n.overviewAllPaused
    case .offline: L10n.offlineTitle
    case .updating: L10n.overviewUpdating
    }
  }
}

extension Headline.Detail {
  /// See Headline.Title.topic.
  var topic: Self {
    switch self {
    case .devices(_, let offline): .devices(online: 0, offline: min(offline, 1))
    case .paused(let network, _): .paused(network: network, online: 0)
    case .severalPaused: .severalPaused(count: 0, online: 0)
    case .severalTroubles: .severalTroubles(count: 0)
    default: self
    }
  }

  var text: LocalizedStringResource {
    switch self {
    case .devices(let online, 0): L10n.overviewDevices(online: online)
    case .devices(let online, let offline): L10n.overviewDevicesOffline(online: online, offline: offline)
    case .paused(let network, let online): L10n.overviewDevicesPaused(online: online, network: network)
    case .severalPaused(let count, let online): L10n.overviewDevicesSeveralPaused(online: online, count: count)
    case .trouble(let network, let trouble):
      switch trouble {
      case .needsLogin: L10n.overviewNeedsLogin(network: network)
      case .loginExpired: L10n.overviewLoginExpired(network: network)
      case .needsApproval: L10n.overviewNeedsApproval(network: network)
      case .cannotConnect: L10n.overviewCannotConnect(network: network)
      case .failed: L10n.overviewFailed(network: network)
      }
    case .severalTroubles(let count): L10n.overviewSeveralTroubles(count: count)
    case .connecting: L10n.networkConnectingMessage
    case .allPaused: L10n.overviewAllPausedMessage
    case .offline: L10n.offlineMessage
    case .updating: L10n.overviewUpdatingMessage
    }
  }
}
