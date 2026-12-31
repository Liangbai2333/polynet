import Foundation
import PolynetModel

/// The networks of the design: made-up names, addresses from ranges that are
/// reserved for this.
public enum Fixtures {
  public static let home = Network(
    name: "home", kind: .tailscale, state: .connected, hostName: "my-mac", addresses: ["100.64.0.5"],
    devices: [
      Device(id: "mac-mini", name: "mac-mini", addresses: ["100.64.0.3"], system: "macOS", endpoint: "203.0.113.8:41641"),
      Device(
        id: "nas", name: "nas", addresses: ["100.64.0.2"], routes: ["10.0.5.0/24"], system: "linux",
        endpoint: "203.0.113.7:41641"),
      Device(id: "old-laptop", name: "old-laptop", addresses: ["100.64.0.6"], isOnline: false, path: .unknown, system: "windows"),
      Device(
        id: "phone", name: "phone", addresses: ["100.64.0.4"], path: .relayed(.server(code: "tok", name: "Tokyo")),
        system: "iOS"),
    ],
    magicDNS: MagicDNS(isEnabled: true, suffix: "tail1234.ts.net")
  )

  public static let corp = Network(
    name: "corp", kind: .tailscale, state: .connected, hostName: "my-mac", addresses: ["100.64.0.9"],
    devices: ["build", "ci", "db", "gitlab", "wiki"].enumerated().map { index, name in
      let isIdle = name == "ci" || name == "wiki"
      return Device(
        id: name, name: name, addresses: ["100.64.0.\(21 + index)"], path: isIdle ? .unknown : .direct, system: "linux",
        endpoint: isIdle ? "" : "203.0.113.\(21 + index):41641")
    },
    magicDNS: MagicDNS(isEnabled: true, suffix: "tail5678.ts.net")
  )

  public static let lab = Network(
    name: "lab", kind: .easyTier, state: .connected, allowsInbound: true, hostName: "my-mac",
    addresses: ["10.144.144.5"],
    devices: [
      Device(id: "nas", name: "nas", addresses: ["10.144.144.2"], hasShortName: false),
      Device(id: "pi", name: "pi", addresses: ["10.144.144.3"], routes: ["10.0.5.0/24"]),
      Device(id: "router", name: "router", addresses: ["10.144.144.1"]),
    ],
    mappings: [Mapping(remote: "10.0.5.0/24", local: "198.19.63.0/24", takenBy: ["home"])]
  )

  /// Networks that were joined a moment ago.
  public static let friends = Network(
    name: "friends", kind: .tailscale, state: .connected, hostName: "my-mac", addresses: ["100.64.0.31"],
    devices: [
      Device(id: "nas", name: "nas", addresses: ["100.64.0.32"], hasShortName: false, system: "linux"),
      Device(id: "printer", name: "printer", addresses: ["100.64.0.33"], path: .unknown, system: "linux"),
    ],
    magicDNS: MagicDNS(isEnabled: true, suffix: "tail9012.ts.net")
  )

  public static let workshop = Network(
    name: "workshop", kind: .easyTier, state: .connected, hostName: "my-mac", addresses: ["10.200.0.5"],
    devices: [
      Device(id: "nas", name: "nas", addresses: ["10.200.0.2"], hasShortName: false),
      Device(id: "render", name: "render", addresses: ["10.200.0.3"]),
    ]
  )

  public static func status(_ networks: [Network] = [home, corp, lab]) -> DaemonStatus {
    DaemonStatus(version: "v0.2.0", startedAt: Date(timeIntervalSince1970: 1_798_000_000), networks: networks)
  }

  /// The traffic of these networks, with the speeds of the design.
  public static func traffic(of status: DaemonStatus) -> TrafficMeter {
    var meter = TrafficMeter()
    meter.add(traffic(of: status, second: 0))
    meter.add(traffic(of: status, second: 1))
    return meter
  }

  /// What the daemon says about their traffic at a second.
  public static func traffic(of status: DaemonStatus, second: UInt64) -> Traffic {
    /// In KB: what was there at second 0, and what is added every second.
    func total(_ received: UInt64, _ sent: UInt64, _ down: UInt64, _ up: UInt64) -> Bytes {
      Bytes(sent: (sent + up * second) * 1000, received: (received + down * second) * 1000)
    }
    let all: [String: Traffic.Network] = [
      "home": .init(
        total: total(1_204_800, 341_100, 32, 4),
        devices: ["nas": total(1_200_000, 340_000, 28, 3), "phone": total(4800, 1100, 4, 1)],
        minutes: minutes(187, 143, [(17, 3, 0.1), (51, 3, 1)])),
      "corp": .init(
        total: total(820_000, 96_000, 12, 1), devices: ["gitlab": total(820_000, 96_000, 12, 1)],
        minutes: minutes(144, 44, [(15, 3, 1), (52, 3, 0.2)])),
      "lab": .init(
        total: total(210_000, 62_000, 4, 1), devices: ["nas": total(210_000, 62_000, 4, 1)],
        minutes: minutes(47, 17, [(16, 4, 0.5), (34, 2, 1), (51, 3, 0.4)])),
      "friends": .init(total: total(300, 100, 2, 1), minutes: minutes(0.3, 0.1, [(59, 0.7, 1)], quiet: 0)),
      "workshop": .init(total: total(300, 100, 2, 1), minutes: minutes(0.3, 0.1, [(59, 0.7, 1)], quiet: 0)),
    ]
    let names = Set(status.networks.map(\.name))
    return Traffic(elapsed: .seconds(7200 + Double(second)), networks: all.filter { names.contains($0.key) })
  }

  /// An hour with this many MB in all, most of it around some minutes.
  private static func minutes(
    _ received: Double, _ sent: Double, _ peaks: [(minute: Double, width: Double, height: Double)], quiet: Double = 0.02
  ) -> [Bytes] {
    let shape = (0..<60).map { minute in
      peaks.reduce(quiet) { $0 + $1.height * exp(-pow((Double(minute) - $1.minute) / $1.width, 2)) }
    }
    let sum = shape.reduce(0, +)
    return shape.map { Bytes(sent: UInt64($0 / sum * sent * 1e6), received: UInt64($0 / sum * received * 1e6)) }
  }
}

/// A daemon that says one thing and does nothing that it is told.
public struct FakeDaemon: Daemon {
  public var status: DaemonStatus
  public var latency: Duration?
  public var destinations: [Destination] = []
  public var settings: NetworkSettings = .tailscale(TailscaleSettings())
  /// What every request fails with.
  public var error: DaemonError?

  public init(status: DaemonStatus = Fixtures.status()) { self.status = status }

  public func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error> {
    AsyncThrowingStream { $0.yield(status) }
  }

  public func watchTraffic() -> AsyncThrowingStream<Traffic, any Error> {
    AsyncThrowingStream {
      $0.yield(Fixtures.traffic(of: status, second: 0))
      $0.yield(Fixtures.traffic(of: status, second: 1))
    }
  }

  public func ping(device: Device.ID, network: String) async throws -> Duration? { latency }
  public func resolve(_ query: String) async throws -> [Destination] {
    try fail()
    return destinations
  }
  public func add(network: String, settings: NetworkSettings) async throws { try fail() }
  public func remove(network: String) async throws { try fail() }
  public func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String) {
    (settings, "my-mac")
  }
  public func update(network: String, settings: NetworkSettings) async throws { try fail() }
  public func login(network: String) async throws { try fail() }
  public func logout(network: String) async throws { try fail() }
  public func setPaused(_ paused: Bool, network: String) async throws { try fail() }
  public func setInbound(_ allowed: Bool, network: String) async throws { try fail() }
  public func replaceDaemon(with program: SignedProgram) async throws { try fail() }

  private func fail() throws {
    if let error { throw error }
  }
}
