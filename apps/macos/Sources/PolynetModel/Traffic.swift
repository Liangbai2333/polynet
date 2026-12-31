import Foundation

/// How much went out and came in, in bytes.
public struct Bytes: Equatable, Sendable {
  public var sent: UInt64
  public var received: UInt64

  public init(sent: UInt64 = 0, received: UInt64 = 0) {
    self.sent = sent
    self.received = received
  }

  public static func + (a: Bytes, b: Bytes) -> Bytes {
    Bytes(sent: a.sent + b.sent, received: a.received + b.received)
  }
}

/// All traffic since the daemon started. A new one comes every second.
public struct Traffic: Equatable, Sendable {
  public struct Network: Equatable, Sendable {
    public var total: Bytes
    /// By Device.id. Devices without any are left out.
    public var devices: [Device.ID: Bytes]
    /// The last hour, oldest first. The last minute is not over yet.
    public var minutes: [Bytes]

    public init(total: Bytes, devices: [Device.ID: Bytes] = [:], minutes: [Bytes] = []) {
      self.total = total
      self.devices = devices
      self.minutes = minutes
    }
  }

  /// How long the daemon has run, without the time that the Mac slept.
  public var elapsed: Duration
  /// By name.
  public var networks: [String: Network]

  public init(elapsed: Duration, networks: [String: Network]) {
    self.elapsed = elapsed
    self.networks = networks
  }
}

/// Bytes per second.
public struct Speed: Equatable, Sendable {
  public var sent: Double
  public var received: Double

  public init(sent: Double = 0, received: Double = 0) {
    self.sent = sent
    self.received = received
  }

  /// The speed between two totals. None if the later one is smaller, because
  /// the network was logged out in between, or if it took no time, because the
  /// daemon was started again and counts from zero.
  init(from old: Bytes, to new: Bytes, seconds: Double) {
    guard seconds > 0, new.sent >= old.sent, new.received >= old.received else {
      self.init()
      return
    }
    self.init(sent: Double(new.sent - old.sent) / seconds, received: Double(new.received - old.received) / seconds)
  }

  public static func + (a: Speed, b: Speed) -> Speed {
    Speed(sent: a.sent + b.sent, received: a.received + b.received)
  }
}

/// The traffic now and a moment ago, which together give the speeds.
public struct TrafficMeter: Equatable, Sendable {
  /// A device that this Mac exchanges something with.
  public struct Use: Hashable, Sendable {
    public let network: String
    public let device: Device.ID

    public init(network: String, device: Device.ID) {
      self.network = network
      self.device = device
    }
  }

  /// How long a device stays in use after the last packet. Many programs send
  /// something only now and then.
  public static let quiet = Duration.seconds(60)

  public private(set) var latest: Traffic?
  private var previous: Traffic?
  /// Those that are in use, in the order in which that began, so that none
  /// changes its place.
  public private(set) var inUse: [Use] = []
  /// When something last came or went, in Traffic.elapsed.
  private var active: [Use: Duration] = [:]

  public init() {}

  public mutating func add(_ traffic: Traffic) {
    previous = latest
    latest = traffic
    findUse()
  }

  private mutating func findUse() {
    guard let latest, let previous else { return }
    let past = latest.elapsed - previous.elapsed
    // Nobody looked for a while, or the daemon was started again.
    guard past > .zero, past < Self.quiet else {
      (inUse, active) = ([], [:])
      return
    }
    for (name, network) in latest.networks {
      for (id, total) in network.devices where total != previous.networks[name]?.devices[id] {
        active[Use(network: name, device: id)] = latest.elapsed
      }
    }
    active = active.filter { latest.elapsed - $0.value < Self.quiet }
    inUse.removeAll { active[$0] == nil }
    let new = active.keys.filter { !inUse.contains($0) }
    inUse += new.sorted { ($0.network, $0.device) < ($1.network, $1.device) }
  }

  public func speed(network: String) -> Speed {
    speed { $0.networks[network]?.total }
  }

  /// None in the first moment of a device: it may have moved a lot before.
  public func speed(network: String, device: Device.ID) -> Speed {
    speed { $0.networks[network]?.devices[device] }
  }

  public var totalSpeed: Speed {
    (latest?.networks.keys).map { $0.reduce(Speed()) { $0 + speed(network: $1) } } ?? Speed()
  }

  private func speed(_ total: (Traffic) -> Bytes?) -> Speed {
    guard let latest, let previous, let new = total(latest), let old = total(previous) else { return Speed() }
    return Speed(from: old, to: new, seconds: (latest.elapsed - previous.elapsed) / .seconds(1))
  }
}
