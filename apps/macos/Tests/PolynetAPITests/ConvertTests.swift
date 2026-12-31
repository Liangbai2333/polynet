import GRPCCore
import GRPCProtobuf
import PolynetModel
import SwiftProtobuf
import Testing

@testable import PolynetAPI

@Test func trafficKeepsDurationsAndDevices() {
  let message = Polynet_V1_WatchTrafficResponse.with {
    $0.elapsed = .with { $0.seconds = 2; $0.nanos = 500_000_000 }
    $0.networks = [
      .with {
        $0.name = "home"
        $0.total = .with { $0.sent = 1; $0.received = 2 }
        $0.peers = [.with { $0.id = "a"; $0.total = .with { $0.sent = 3; $0.received = 4 } }]
      }
    ]
  }
  let traffic = Traffic(message)
  #expect(traffic.elapsed == .milliseconds(2500))
  #expect(traffic.networks["home"]?.total == Bytes(sent: 1, received: 2))
  #expect(traffic.networks["home"]?.devices == ["a": Bytes(sent: 3, received: 4)])
}

/// What the app does not show must not get lost when settings are saved.
@Test func easyTierSettingsSurviveTheRoundTrip() {
  let settings = EasyTierSettings(
    networkName: "lab", secret: "s", nodes: ["tcp://node.example.com:11010"], address: "10.144.144.5/24",
    hostName: "mac", acceptsRoutes: false, publicRoutes: ["203.0.113.0/24"])
  #expect(EasyTierSettings(settings.message).acceptsRoutes == false)
  var expected = settings
  expected.secret = ""  // The app never takes one from the daemon.
  #expect(EasyTierSettings(settings.message) == expected)
}

@Test(arguments: [(false, Network.State.connected), (true, .connecting)])
func noNetworkIsConnectedOffline(_ offline: Bool, _ state: Network.State) {
  let status = DaemonStatus(
    .with {
      $0.offline = offline
      $0.networks = [.with { $0.kind = .tailscale; $0.state = .connected }]
    })
  #expect(status.networks.map(\.state) == [state])
}

@Test func whatTheDaemonCouldNotReplaceItselfWith() {
  #expect(DaemonStatus(.with { $0.daemon.version = "v0.1.0" }).failedUpdate == nil)
  let status = DaemonStatus(
    .with {
      $0.daemon.failedUpdate = .with {
        $0.version = "v0.2.0"
        $0.problems = [.with { $0.code = "service_failed"; $0.params = ["detail": "no"] }]
        $0.detail = "It did not work."
      }
    })
  #expect(
    status.failedUpdate
      == FailedUpdate(
        version: "v0.2.0", problems: [Problem(code: "service_failed", params: ["detail": "no"])],
        detail: "It did not work."))
}

/// The same mistakes can be in the configuration file, for which the daemon waits,
/// or in what the app asked for.
@Test(arguments: [
  (RPCError.Code.failedPrecondition, "invalid_config", DaemonError.misconfigured([mistake("invalid_config")])),
  (.invalidArgument, "invalid_config", .refused([mistake("invalid_config")])),
  (.failedPrecondition, "network_paused", .refused([mistake("network_paused")])),
])
func whoseMistakesTheyAre(_ code: RPCError.Code, _ problem: String, _ error: DaemonError) throws {
  let detail = try Google_Protobuf_Any(
    message: Polynet_V1_Problem.with { $0.code = problem; $0.params = ["field": "networks[0].name"] })
  let answer = GoogleRPCStatus(code: code, message: problem, details: [.any(detail)])
  #expect(DaemonError(RPCError(answer)) == error)
}

private func mistake(_ code: String) -> Problem { Problem(code: code, params: ["field": "networks[0].name"]) }
