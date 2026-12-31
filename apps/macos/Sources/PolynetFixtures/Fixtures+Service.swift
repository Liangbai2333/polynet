import PolynetCommands
import PolynetModel

extension Fixtures {
  /// More networks than fit into the panel or the sidebar, with long names.
  public static let manyNetworks: [Network] =
    [home, corp, lab] + (1...12).map { number in
      var network = workshop
      network.name = number == 1 ? "a-network-with-the-longest-name-that-somebody-would-type" : "site-\(number)"
      network.state = number == 1 ? .connecting : .connected
      return network
    }

  /// What the command says when a daemon does not start.
  public static func startFailed(_ state: ServiceFailure.State) -> ServiceFailure {
    let detail = "the service did not start: polynet: listen: address already in use"
    return ServiceFailure(
      .problems([Problem(code: "service_start_failed", params: ["detail": detail])]), detail: detail, state: state)
  }
}

extension Fixtures {
  /// What is wrong with a configuration file that somebody has edited.
  public static let mistakes = [
    Problem(code: Problem.invalidConfig, params: ["field": "networks[0].name", "reason": "reserved_name"]),
    Problem(code: Problem.invalidConfig, params: ["field": "networks[1].easytier.ipv4", "reason": "invalid"]),
    Problem(code: Problem.invalidConfig, params: ["field": "networks[1].easytier.peer", "reason": "unknown_field"]),
    Problem(code: Problem.invalidConfig, params: ["field": "networks[1].easytier.peers", "reason": "missing"]),
    Problem(code: Problem.invalidConfig, params: ["field": "networks[2]", "reason": "kind_count"]),
  ]
}

/// A service that only says whether it is there, and what every command comes
/// to.
public struct FakeServiceManager: ServiceManager {
  public var isInstalled: Bool
  public var isAdministrator: Bool
  public var outcome: ServiceOutcome
  public let configurationFile: String? = "/Library/Application Support/Polynet/config.json"
  public var userName: String
  public var isTurnedOff: Bool

  public init(
    isInstalled: Bool = true, isAdministrator: Bool = true, userName: String = "sam",
    isTurnedOff: Bool = false, outcome: ServiceOutcome = .done(warnings: [])
  ) {
    self.isInstalled = isInstalled
    self.isAdministrator = isAdministrator
    self.userName = userName
    self.isTurnedOff = isTurnedOff
    self.outcome = outcome
  }

  public func run(
    _ command: ServiceCommand, started: @escaping @MainActor @Sendable () -> Void
  ) async -> ServiceOutcome {
    if outcome != .cancelled { await started() }
    return outcome
  }

  public func openSignedProgram() -> SignedProgram? { nil }
  public func openSystemSettings() {}
}
