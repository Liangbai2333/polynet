/// The settings of one network that the user can change.
public enum NetworkSettings: Equatable, Sendable {
  case tailscale(TailscaleSettings)
  case easyTier(EasyTierSettings)
}

public struct TailscaleSettings: Equatable, Sendable {
  /// Empty for Tailscale's own.
  public var controlURL: String
  /// Empty for this Mac's name.
  public var hostName: String
  /// Whether to reach the LANs behind the devices.
  public var acceptsRoutes: Bool

  public init(controlURL: String = "", hostName: String = "", acceptsRoutes: Bool = true) {
    self.controlURL = controlURL
    self.hostName = hostName
    self.acceptsRoutes = acceptsRoutes
  }
}

public struct EasyTierSettings: Equatable, Sendable {
  public var networkName: String
  /// Goes only to the daemon. When settings change, empty means the same as
  /// before; the daemon never says what it is.
  public var secret: String
  /// "tcp://node.example.com:11010"
  public var nodes: [String]
  /// "10.144.144.5/24"
  public var address: String
  /// Empty for this Mac's name.
  public var hostName: String
  /// Whether to reach the LANs behind the devices.
  public var acceptsRoutes: Bool
  /// Not shown in the app. Kept so that saving does not lose what is in the
  /// configuration file.
  public var publicRoutes: [String]

  public init(
    networkName: String = "", secret: String = "", nodes: [String] = [], address: String = "", hostName: String = "",
    acceptsRoutes: Bool = true, publicRoutes: [String] = []
  ) {
    self.networkName = networkName
    self.secret = secret
    self.nodes = nodes
    self.address = address
    self.hostName = hostName
    self.acceptsRoutes = acceptsRoutes
    self.publicRoutes = publicRoutes
  }
}

/// Where a name or an address leads.
public struct Destination: Equatable, Hashable, Sendable {
  public var network: String
  /// The device that has the address, or the one whose LAN it is in. Empty if
  /// there is none.
  public var device: String
  /// In the network.
  public var address: String
  /// On this Mac. Empty if it cannot be reached.
  public var localAddress: String

  public init(network: String, device: String, address: String, localAddress: String) {
    self.network = network
    self.device = device
    self.address = address
    self.localAddress = localAddress
  }
}
