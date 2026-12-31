import Foundation
import GRPCCore
import GRPCNIOTransportHTTP2
import GRPCProtobuf
import PolynetModel
import SwiftProtobuf
import Synchronization
import Testing

@testable import PolynetAPI

/// A daemon that does nothing but take the program.
private final class Receiver: RegistrableRPCService {
  enum Answer {
    case done
    /// After this many messages.
    case refused(RPCError.Code, String, after: Int)
  }

  let answer: Answer
  private let received = Mutex<[Polynet_V1_UpdateDaemonRequest]>([])

  init(_ answer: Answer = .done) { self.answer = answer }

  var messages: [Polynet_V1_UpdateDaemonRequest] { received.withLock { $0 } }

  func registerMethods<Transport: ServerTransport>(with router: inout RPCRouter<Transport>) {
    router.registerHandler(
      forMethod: Polynet_V1_PolynetService.Method.UpdateDaemon.descriptor,
      deserializer: ProtobufDeserializer<Polynet_V1_UpdateDaemonRequest>(),
      serializer: ProtobufSerializer<Polynet_V1_UpdateDaemonResponse>()
    ) { request, _ in
      for try await message in request.messages {
        self.received.withLock { $0.append(message) }
        try self.refuse(after: self.messages.count)
      }
      return StreamingServerResponse(single: ServerResponse(message: Polynet_V1_UpdateDaemonResponse()))
    }
  }

  private func refuse(after count: Int) throws {
    guard case .refused(let code, let problem, count) = answer else { return }
    let detail = try Google_Protobuf_Any(message: Polynet_V1_Problem.with { $0.code = problem })
    throw GoogleRPCStatus(code: code, message: problem, details: [.any(detail)])
  }
}

/// A daemon that knows no calls.
private struct Nothing: RegistrableRPCService {
  func registerMethods<Transport: ServerTransport>(with router: inout RPCRouter<Transport>) {}
}

/// Listens at the socket and speaks just enough HTTP/2 for the client to begin
/// with the program. Then it is gone.
private func listenAndStop(at path: String) throws {
  let listener = socket(AF_UNIX, SOCK_STREAM, 0)
  var address = sockaddr_un()
  address.sun_family = sa_family_t(AF_UNIX)
  withUnsafeMutableBytes(of: &address.sun_path) { $0.copyBytes(from: path.utf8) }
  let bound = withUnsafePointer(to: &address) {
    $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { bind(listener, $0, socklen_t(MemoryLayout<sockaddr_un>.size)) }
  }
  try #require(bound == 0 && listen(listener, 1) == 0)
  Thread.detachNewThread {
    let connection = accept(listener, nil, nil)
    let settings: [UInt8] = [0, 0, 0, 4, 0, 0, 0, 0, 0]
    write(connection, settings, settings.count)
    var buffer = [UInt8](repeating: 0, count: 4096)
    var count = 0
    while count < 50_000 {
      let new = read(connection, &buffer, buffer.count)
      if new <= 0 { break }
      count += new
    }
    close(listener)
    close(connection)
  }
}

@Suite(.timeLimit(.minutes(1))) struct ReplaceDaemonTests {
  private let folder = URL(filePath: "/private/tmp/polynet-test-\(UUID().uuidString)")

  /// Sends a program of this many bytes to the service, or to one that goes away
  /// meanwhile. Returns the program.
  private func send(_ size: Int, to service: (any RegistrableRPCService)?) async throws -> Data {
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    defer { try? FileManager.default.removeItem(at: folder) }
    let program = Data((0..<size).map { UInt8(truncatingIfNeeded: $0 &* 31 ^ $0 >> 8) })
    let file = folder.appending(path: "polynet")
    try program.write(to: file)

    let socket = folder.appending(path: "s").path
    var serving: Task<Void, any Error>?
    if let service {
      let server = GRPCServer(
        transport: .http2NIOPosix(address: .unixDomainSocket(path: socket), transportSecurity: .plaintext),
        services: [service])
      serving = Task { try await server.serve() }
      _ = try await server.listeningAddress
    } else {
      try listenAndStop(at: socket)
    }
    let client = try DaemonClient(socket: socket)
    let running = Task { try await client.run() }
    defer {
      running.cancel()
      serving?.cancel()
    }
    try await client.replaceDaemon(
      with: SignedProgram(signature: Data("the signature".utf8), file: FileHandle(forReadingFrom: file)))
    return program
  }

  /// The daemon takes 512 KiB at most.
  @Test(arguments: [(0, 0), (1, 1), (512 << 10, 1), (512 << 10 + 1, 2), (3_000_000, 6)])
  func theProgramArrivesInParts(_ size: Int, _ parts: Int) async throws {
    let receiver = Receiver()
    let program = try await send(size, to: receiver)
    let messages = receiver.messages
    #expect(messages.count == parts + 1)
    #expect(messages.first?.signature == Data("the signature".utf8))
    #expect(messages.first?.program.isEmpty == true)
    #expect(messages.dropFirst().allSatisfy { $0.signature.isEmpty && !$0.program.isEmpty })
    #expect(messages.allSatisfy { $0.program.count <= 512 << 10 })
    #expect(messages.reduce(Data()) { $0 + $1.program } == program)
  }

  /// The daemon looks at the signature first, and reads nothing more if it does
  /// not like it. It says with Unavailable that it is busy, which is also what a
  /// connection that breaks looks like.
  @Test(arguments: [
    (RPCError.Code.invalidArgument, "update_untrusted"), (.failedPrecondition, "update_not_newer"),
    (.failedPrecondition, "other_daemon"), (.unavailable, "service_busy"),
  ])
  func aDaemonThatRefuses(_ code: RPCError.Code, _ problem: String) async throws {
    let receiver = Receiver(.refused(code, problem, after: 1))
    await #expect(throws: DaemonError.refused([Problem(code: problem)])) { try await send(20_000_000, to: receiver) }
    #expect(receiver.messages.count == 1)
  }

  /// The daemon may have the program all the same.
  @Test func aConnectionThatBreaks() async throws {
    await #expect(throws: DaemonError.unreachable) { try await send(20_000_000, to: nil) }
  }

  @Test func aDaemonWithoutThis() async throws {
    await #expect(throws: DaemonError.outdated) { try await send(20_000_000, to: Nothing()) }
  }
}
