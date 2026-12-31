import Observation

/// Changes the settings of a network.
@MainActor
@Observable
public final class SettingsEditor {
  public let network: Network.ID
  /// Nil until the daemon has said what the settings are.
  public var form: NetworkForm?
  /// What this Mac is called in the network if the settings do not say.
  public private(set) var defaultHostName = ""
  /// Why the settings could not be read.
  public private(set) var failure: DaemonError?
  public private(set) var isSaving = false
  private var original: NetworkSettings?

  public init(network: Network.ID) { self.network = network }

  public func load(from daemon: any Daemon) async {
    failure = nil
    do {
      let (settings, defaultHostName) = try await daemon.settings(network: network)
      show(settings, defaultHostName: defaultHostName)
    } catch {
      failure = .of(error)
    }
  }

  /// Starts with these settings.
  public func show(_ settings: NetworkSettings, defaultHostName: String) {
    self.defaultHostName = defaultHostName
    original = settings
    form = NetworkForm(changing: network, settings)
  }

  /// Whether there is something to save, and nothing that has to change first.
  public var canSave: Bool {
    guard let form, !isSaving else { return false }
    return form.settings != original && !form.hasMistakes
  }

  /// Saves the settings. Returns false if something has to change first; the
  /// form says what.
  public func save(to store: AppStore) async -> Bool {
    guard canSave, var form else { return false }
    form.check(networks: [])
    self.form = form
    guard !form.hasMistakes else { return false }
    isSaving = true
    defer { isSaving = false }
    do {
      try await store.daemon.update(network: network, settings: form.settings)
      self.form?.secret = ""
      return true
    } catch {
      self.form?.refuse(.of(error), networks: store.networks)
      return false
    }
  }

  /// Another control server is another tailnet, so the user has to log in again.
  /// As for the daemon, neither capitals nor a slash at the end make another one.
  public var changesTailnet: Bool {
    guard case .tailscale(let old) = original, case .tailscale(let new) = form?.settings else { return false }
    let servers = [old, new].map { $0.controlURL.lowercased() }.map { $0.hasSuffix("/") ? String($0.dropLast()) : $0 }
    return servers[0] != servers[1]
  }
}
