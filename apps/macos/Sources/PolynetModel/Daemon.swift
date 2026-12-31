/// What the app can ask the daemon to do. PolynetAPI talks to the real one;
/// PolynetFixtures has one that is not there.
///
/// Everything that fails throws a DaemonError.
public protocol Daemon: Sendable {
  /// The state now and after every change. It ends only by failing, for example
  /// because the daemon was stopped; watch again to go on.
  func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error>

  /// The traffic now and then every second. Costs the daemon a little work, so
  /// watch it only while something shows it. Ends like watchStatus.
  func watchTraffic() -> AsyncThrowingStream<Traffic, any Error>

  /// How long a packet to the device and back takes. Nil if it does not answer
  /// within a few seconds.
  func ping(device: Device.ID, network: String) async throws -> Duration?

  /// Where a name or an address leads from this Mac. The first is where it
  /// really leads; others have the same address in their network.
  func resolve(_ query: String) async throws -> [Destination]

  func add(network: String, settings: NetworkSettings) async throws
  func remove(network: String) async throws

  /// Without the secret. hostName is what this Mac is called in the network if
  /// the settings do not say.
  func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String)
  func update(network: String, settings: NetworkSettings) async throws

  /// Starts a login. Its page then is in Network.loginURL.
  func login(network: String) async throws
  func logout(network: String) async throws

  func setPaused(_ paused: Bool, network: String) async throws
  func setInbound(_ allowed: Bool, network: String) async throws

  /// Has the daemon replace itself with this program. Returns once that has
  /// begun, which stops the daemon. So the connection can also break before the
  /// daemon has answered: after DaemonError.unreachable it may have begun, after
  /// any other error it has not.
  func replaceDaemon(with program: SignedProgram) async throws
}

public enum DaemonError: Error, Equatable {
  /// Nothing answers: the daemon is not installed or not running.
  case unreachable
  /// This account may not use the daemon.
  case notAllowed
  /// The daemon is too old for what the app asked.
  case outdated
  /// The daemon runs but does nothing yet, because its configuration file has these
  /// mistakes. It continues by itself once they are gone.
  case misconfigured([Problem])
  /// The daemon refused, and says why.
  case refused([Problem])
  /// Anything else, with a text in English for the details.
  case failed(String)
}
