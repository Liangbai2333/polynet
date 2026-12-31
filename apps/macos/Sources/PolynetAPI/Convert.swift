import Foundation
import PolynetModel
import SwiftProtobuf

extension DaemonStatus {
  init(_ message: Polynet_V1_Status) {
    self.init(
      version: message.daemon.version,
      startedAt: message.daemon.startedAt.date,
      networks: message.networks.compactMap(Network.init),
      problems: message.forwarding.problems.map(Problem.init),
      isOffline: message.offline,
      failedUpdate: message.daemon.hasFailedUpdate ? FailedUpdate(message.daemon.failedUpdate) : nil
    )
    // A tailnet goes on saying that it is connected.
    if isOffline {
      for index in networks.indices where networks[index].state == .connected { networks[index].state = .connecting }
    }
  }
}

extension FailedUpdate {
  init(_ message: Polynet_V1_FailedUpdate) {
    self.init(version: message.version, problems: message.problems.map(Problem.init), detail: message.detail)
  }
}

extension Network {
  /// Nil for a kind of network that this version of the app does not know.
  init?(_ message: Polynet_V1_NetworkStatus) {
    let kind: Kind
    switch message.kind {
    case .tailscale: kind = .tailscale
    case .easytier: kind = .easyTier
    case .unspecified, .UNRECOGNIZED: return nil
    }
    self.init(
      name: message.name,
      kind: kind,
      state: State(message.state),
      isPaused: message.paused,
      allowsInbound: message.inbound,
      loginURL: message.loginURL.isEmpty ? nil : URL(string: message.loginURL),
      problems: message.problems.map(Problem.init),
      hostName: message.self_p.name,
      addresses: message.self_p.addrs,
      devices: message.peers.map(Device.init),
      mappings: message.mappings.map {
        Mapping(
          remote: $0.remote, local: $0.local.isEmpty ? nil : $0.local, isTakenByLAN: $0.lan, takenBy: $0.networks)
      },
      magicDNS: message.hasMagicDns
        ? MagicDNS(isEnabled: message.magicDns.enabled, suffix: message.magicDns.suffix) : nil
    )
  }
}

extension Network.State {
  init(_ message: Polynet_V1_NetworkState) {
    switch message {
    case .starting: self = .starting
    case .needsLogin: self = .needsLogin
    case .connecting: self = .connecting
    case .connected: self = .connected
    case .failed: self = .failed
    case .stopped, .unspecified, .UNRECOGNIZED: self = .stopped
    }
  }
}

extension Device {
  init(_ message: Polynet_V1_Peer) {
    let path: Path =
      switch message.path {
      case .direct: .direct
      case .relayed: .relayed(message.hasRelay ? Relay(message.relay) : nil)
      case .unspecified, .UNRECOGNIZED: .unknown
      }
    self.init(
      id: message.id, name: message.name, addresses: message.addrs, localAddresses: message.localAddrs,
      routes: message.routes, isOnline: message.online, path: path, hasShortName: message.shortName,
      system: message.os, endpoint: message.endpoint)
  }
}

extension Device.Relay {
  init?(_ message: Polynet_V1_Relay) {
    switch message.kind {
    case .server: self = .server(code: message.code, name: message.name)
    case .peer: self = .device(name: message.name)
    case .unspecified, .UNRECOGNIZED: return nil
    }
  }
}

extension Bytes {
  init(_ message: Polynet_V1_Bytes) {
    self.init(sent: message.sent, received: message.received)
  }
}

extension Traffic {
  init(_ message: Polynet_V1_WatchTrafficResponse) {
    self.init(
      elapsed: Duration(message.elapsed),
      networks: Dictionary(
        message.networks.map { network in
          let devices = network.peers.map { ($0.id, Bytes($0.total)) }
          return (
            network.name,
            Network(
              total: Bytes(network.total), devices: Dictionary(devices) { $1 }, minutes: network.minutes.map(Bytes.init))
          )
        }
      ) { $1 }
    )
  }
}

extension Duration {
  init(_ message: Google_Protobuf_Duration) {
    self = .seconds(message.seconds) + .nanoseconds(Int64(message.nanos))
  }
}

extension Destination {
  init(_ message: Polynet_V1_Destination) {
    self.init(
      network: message.network, device: message.peer, address: message.address, localAddress: message.localAddress)
  }
}

extension TailscaleSettings {
  init(_ message: Polynet_V1_TailscaleConfig) {
    self.init(
      controlURL: message.controlURL, hostName: message.hostname,
      acceptsRoutes: message.hasAcceptRoutes ? message.acceptRoutes : true)
  }

  var message: Polynet_V1_TailscaleConfig {
    .with {
      $0.controlURL = controlURL
      $0.hostname = hostName
      if !acceptsRoutes { $0.acceptRoutes = false }
    }
  }
}

extension EasyTierSettings {
  init(_ message: Polynet_V1_EasyTierConfig) {
    self.init(
      networkName: message.networkName, nodes: message.peers, address: message.ipv4, hostName: message.hostname,
      acceptsRoutes: message.hasAcceptRoutes ? message.acceptRoutes : true, publicRoutes: message.publicRoutes)
  }

  var message: Polynet_V1_EasyTierConfig {
    .with {
      $0.networkName = networkName
      $0.networkSecret = secret
      $0.peers = nodes
      $0.ipv4 = address
      $0.hostname = hostName
      if !acceptsRoutes { $0.acceptRoutes = false }
      $0.publicRoutes = publicRoutes
    }
  }
}

extension Problem {
  init(_ message: Polynet_V1_Problem) {
    self.init(code: message.code, params: message.params)
  }
}
