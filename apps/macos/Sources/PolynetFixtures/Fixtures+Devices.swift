import PolynetModel
import Synchronization

/// A clock that makes nobody wait: its time jumps to the end of every pause.
public final class InstantClock: Clock {
  public struct Instant: InstantProtocol {
    public var offset = Duration.zero

    public func advanced(by duration: Duration) -> Instant { Instant(offset: offset + duration) }
    public func duration(to other: Instant) -> Duration { other.offset - offset }
    public static func < (a: Instant, b: Instant) -> Bool { a.offset < b.offset }
  }

  private let time = Mutex(Instant())

  public init() {}

  public var now: Instant { time.withLock { $0 } }
  public var minimumResolution: Duration { .zero }

  // On the main actor, like those who wait: then nothing else runs in between.
  @MainActor
  public func sleep(until deadline: Instant, tolerance: Duration?) async throws {
    try Task.checkCancellation()
    time.withLock { $0 = max($0, deadline) }
  }

  /// As if something took that long.
  public func advance(by duration: Duration) { time.withLock { $0 = $0.advanced(by: duration) } }
}

/// A FakeDaemon that takes its time, or answers the same question in another way
/// the next time.
public struct ScriptedDaemon: Daemon {
  public typealias Ping = @MainActor @Sendable (Device.ID, Network.ID) async throws -> Duration?
  public typealias Resolve = @MainActor @Sendable (String) async throws -> [Destination]

  private let base: FakeDaemon
  private let answerPing: Ping?
  private let answerResolve: Resolve?

  public init(_ base: FakeDaemon = FakeDaemon(), ping: Ping? = nil, resolve: Resolve? = nil) {
    self.base = base
    answerPing = ping
    answerResolve = resolve
  }

  /// For pictures: every device has these latencies one after the other, and
  /// gives no answer any more after the last one.
  public init(_ base: FakeDaemon, latencies: [Duration?]) {
    let answers = Mutex([String: Int]())
    self.init(
      base,
      ping: { device, network in
        let index = answers.withLock { answers in
          defer { answers["\(device).\(network)", default: 0] += 1 }
          return answers["\(device).\(network)", default: 0]
        }
        if index < latencies.count { return latencies[index] }
        try await Task.sleep(for: .seconds(3600))
        return nil
      },
      resolve: { _ in
        if let error = base.error { throw error }
        return base.destinations
      })
  }

  // On the main actor, so that a picture need not wait for another thread, which
  // can take long on a busy computer.
  @MainActor
  public func ping(device: Device.ID, network: String) async throws -> Duration? {
    if let answerPing { return try await answerPing(device, network) }
    return try await base.ping(device: device, network: network)
  }

  @MainActor
  public func resolve(_ query: String) async throws -> [Destination] {
    if let answerResolve { return try await answerResolve(query) }
    return try await base.resolve(query)
  }

  public func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error> { base.watchStatus() }
  /// Nothing. What the FakeDaemon says would start with a moment without speeds.
  public func watchTraffic() -> AsyncThrowingStream<Traffic, any Error> { AsyncThrowingStream { _ in } }
  public func add(network: String, settings: NetworkSettings) async throws {
    try await base.add(network: network, settings: settings)
  }
  public func remove(network: String) async throws { try await base.remove(network: network) }
  public func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String) {
    try await base.settings(network: network)
  }
  public func update(network: String, settings: NetworkSettings) async throws {
    try await base.update(network: network, settings: settings)
  }
  public func login(network: String) async throws { try await base.login(network: network) }
  public func logout(network: String) async throws { try await base.logout(network: network) }
  public func setPaused(_ paused: Bool, network: String) async throws {
    try await base.setPaused(paused, network: network)
  }
  public func setInbound(_ allowed: Bool, network: String) async throws {
    try await base.setInbound(allowed, network: network)
  }
  public func replaceDaemon(with program: SignedProgram) async throws { try await base.replaceDaemon(with: program) }
}

extension Fixtures {
  /// A minute of a device that is usually this far away.
  public static func latencies(around milliseconds: Double) -> [Duration?] {
    let shape = [0, 0, 0.05, 0, -0.05, -0.1, 0, 0.1, 0.6, 0.3, 0, 0, 0, 0.05, 0, -0.1, -0.05, 0, 0]
    return (0...60).map { second in
      let position = Double(second) * 0.3
      let index = Int(position)
      let next = shape[min(index + 1, shape.count - 1)]
      return .milliseconds(milliseconds * (1 + shape[index] + (next - shape[index]) * (position - Double(index))))
    }
  }

  /// An address behind a device in home and, from this Mac at another address,
  /// behind one in lab.
  public static let sharedAddress = [
    Destination(network: "home", device: "nas", address: "10.0.5.20", localAddress: "10.0.5.20"),
    Destination(network: "lab", device: "pi", address: "10.0.5.20", localAddress: "198.19.63.20"),
  ]

  /// As long as a name can be.
  public static let longName = "the-very-long-name-of-a-network-that-goes-on-until-it-is-too-long"

  /// Everything that can be different from the design: addresses that are taken,
  /// other relays, long names and addresses.
  public static let troubledDevices: DaemonStatus = {
    var lab = Fixtures.lab
    lab.mappings += [
      Mapping(remote: "10.144.144.2/32", local: "198.19.1.2", isTakenByLAN: true),
      Mapping(remote: "192.168.1.0/24", local: nil, takenBy: ["home"]),
    ]
    lab.devices = [
      Device(
        id: "nas", name: "nas", addresses: ["10.144.144.2"], localAddresses: ["198.19.1.2"],
        routes: ["10.0.5.0/24", "172.16.0.0/16", "192.168.1.0/24"], hasShortName: false,
        endpoint: "node.example.com:11010"),
      Device(id: "pi", name: "pi", addresses: ["10.144.144.3"], path: .relayed(.device(name: "router"))),
      Device(
        id: "router", name: "router", addresses: ["10.144.144.1"], localAddresses: [], path: .relayed(nil),
        hasShortName: false),
    ]
    let long = Network(
      name: longName, kind: .tailscale, state: .connected, hostName: "my-mac", addresses: ["100.100.100.105"],
      devices: [
        Device(
          id: "long", name: "the-very-long-name-of-a-device-that-goes-on-until-it-is-too-long",
          addresses: ["100.100.100.102", "2001:db8:ab12:cd34:ef56:ab12:cd34:ef56"], localAddresses: ["100.100.100.102"],
          routes: ["203.0.113.128/25"], hasShortName: false, system: "android",
          endpoint: "[2001:db8:ab12:cd34:ef56:ab12:cd34:ef56]:41641")
      ])
    return status([home, lab, long])
  }()
}
