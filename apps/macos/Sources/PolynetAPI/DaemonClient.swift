import Foundation
import GRPCCore
import GRPCNIOTransportHTTP2
import GRPCProtobuf
import PolynetModel
import SwiftProtobuf

/// The daemon behind a Unix socket.
///
/// The connection is made when it is first needed and again whenever it broke.
/// `run` has to run for as long as the client is used.
public final class DaemonClient: Daemon {
  /// Where the installed daemon listens (internal/config/paths.go).
  public static let installedSocket = "/var/run/polynet.sock"

  private let client: GRPCClient<HTTP2ClientTransport.Posix>
  private let service: Polynet_V1_PolynetService.Client<HTTP2ClientTransport.Posix>

  public init(socket: String = installedSocket) throws {
    let transport = try HTTP2ClientTransport.Posix(
      target: .unixDomainSocket(path: socket),
      transportSecurity: .plaintext,
      config: .defaults {
        // The default waits up to two minutes before it tries again. The
        // socket is on this Mac, so trying costs nothing.
        $0.backoff = .init(initial: .milliseconds(200), max: .seconds(1), multiplier: 1.6, jitter: 0.2)
      }
    )
    client = GRPCClient(transport: transport)
    service = Polynet_V1_PolynetService.Client(wrapping: client)
  }

  /// Keeps the connection until the task is cancelled.
  public func run() async throws {
    try await withTaskCancellationHandler {
      try await client.runConnections()
    } onCancel: {
      client.beginGracefulShutdown()
    }
  }

  public func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error> {
    stream { [service] yield in
      try await service.watchStatus(.init()) { response in
        for try await message in response.messages { yield(DaemonStatus(message.status)) }
      }
    }
  }

  public func watchTraffic() -> AsyncThrowingStream<Traffic, any Error> {
    stream { [service] yield in
      try await service.watchTraffic(.init()) { response in
        for try await message in response.messages { yield(Traffic(message)) }
      }
    }
  }

  public func ping(device: Device.ID, network: String) async throws -> Duration? {
    let response = try await call {
      try await service.pingPeer(.with { $0.network = network; $0.peerID = device })
    }
    return response.hasLatency ? Duration(response.latency) : nil
  }

  public func resolve(_ query: String) async throws -> [Destination] {
    try await call { try await service.resolve(.with { $0.query = query }) }.destinations.map(Destination.init)
  }

  public func add(network: String, settings: NetworkSettings) async throws {
    let request = Polynet_V1_AddNetworkRequest.with {
      $0.network.name = network
      switch settings {
      case .tailscale(let settings): $0.network.tailscale = settings.message
      case .easyTier(let settings): $0.network.easytier = settings.message
      }
    }
    _ = try await call { try await service.addNetwork(request) }
  }

  public func remove(network: String) async throws {
    _ = try await call { try await service.removeNetwork(.with { $0.name = network }) }
  }

  public func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String) {
    let response = try await call { try await service.getNetworkConfig(.with { $0.name = network }) }
    switch response.network.kind {
    case .tailscale(let message): return (.tailscale(TailscaleSettings(message)), response.defaultHostname)
    case .easytier(let message): return (.easyTier(EasyTierSettings(message)), response.defaultHostname)
    case nil: throw DaemonError.failed("The daemon sent settings of an unknown kind.")
    }
  }

  public func update(network: String, settings: NetworkSettings) async throws {
    let request = Polynet_V1_UpdateNetworkRequest.with {
      $0.name = network
      switch settings {
      case .tailscale(let settings): $0.tailscale = settings.message
      case .easyTier(let settings): $0.easytier = settings.message
      }
    }
    _ = try await call { try await service.updateNetwork(request) }
  }

  public func login(network: String) async throws {
    _ = try await call { try await service.login(.with { $0.name = network }) }
  }

  public func logout(network: String) async throws {
    _ = try await call { try await service.logout(.with { $0.name = network }) }
  }

  public func setPaused(_ paused: Bool, network: String) async throws {
    _ = try await call { try await service.setPaused(.with { $0.name = network; $0.paused = paused }) }
  }

  public func setInbound(_ allowed: Bool, network: String) async throws {
    _ = try await call { try await service.setInbound(.with { $0.name = network; $0.inbound = allowed }) }
  }

  /// How much of a program is in one message. The daemon takes no more.
  static let partSize = 512 << 10

  public func replaceDaemon(with program: SignedProgram) async throws {
    var options = CallOptions.defaults
    // It takes less than a second, but a daemon that hangs would never answer.
    options.timeout = .seconds(60)
    _ = try await call {
      try await service.updateDaemon(options: options) { daemon in
        try await daemon.write(.with { $0.signature = program.signature })
        while let part = try program.file.read(upToCount: Self.partSize), !part.isEmpty {
          try await daemon.write(.with { $0.program = part })
        }
      }
    }
  }

  private func call<Response>(_ body: () async throws -> Response) async throws -> Response {
    do { return try await body() } catch { throw DaemonError(error) }
  }

  /// The messages of a call that the daemon ends only by failing or stopping.
  private func stream<Message: Sendable>(
    _ body: @escaping @Sendable (_ yield: @escaping @Sendable (Message) -> Void) async throws -> Void
  ) -> AsyncThrowingStream<Message, any Error> {
    // Every message is complete, so only the latest counts.
    AsyncThrowingStream(bufferingPolicy: .bufferingNewest(1)) { continuation in
      let task = Task {
        do {
          try await body { continuation.yield($0) }
          continuation.finish(throwing: DaemonError.unreachable)
        } catch {
          continuation.finish(throwing: DaemonError(error))
        }
      }
      continuation.onTermination = { _ in task.cancel() }
    }
  }
}

extension DaemonError {
  init(_ error: any Error) {
    guard let error = error as? RPCError else {
      self = .failed(String(describing: error))
      return
    }
    let details = (try? error.unpackGoogleRPCStatus())?.details ?? []
    let problems = details.compactMap { detail -> Problem? in
      guard let any = detail.any, any.isA(Polynet_V1_Problem.self) else { return nil }
      return (try? Polynet_V1_Problem(unpackingAny: any)).map(Problem.init)
    }
    switch error.code {
    case .permissionDenied: self = .notAllowed
    case .unimplemented: self = .outdated
    // With another code, the mistakes are in what the app asked for.
    case .failedPrecondition where problems.first?.code == Problem.invalidConfig: self = .misconfigured(problems)
    // Also of a daemon that says that something is unavailable.
    case _ where !problems.isEmpty: self = .refused(problems)
    case .unavailable: self = .unreachable
    default: self = .failed("\(error.code): \(error.message)")
    }
  }
}
