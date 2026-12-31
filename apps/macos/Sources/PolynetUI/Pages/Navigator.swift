import Observation
import PolynetModel

/// What the main window can show.
public enum Page: Hashable, Sendable {
  case overview
  /// All devices, or the details of one.
  case devices(DeviceItem?)
  case network(Network.ID)

  /// The same for all that is on one page and does not take the place of all of
  /// it.
  var kind: Page { if case .devices = self { .devices(nil) } else { self } }
}

/// A device of any network.
public struct DeviceKey: Hashable, Sendable {
  public var network: Network.ID
  public var device: Device.ID

  public init(network: Network.ID, device: Device.ID) {
    self.network = network
    self.device = device
  }
}

/// What the devices page can show the details of.
public enum DeviceItem: Hashable, Sendable {
  case device(DeviceKey)
  /// An address that is not a device's own, but behind one for example.
  case address(network: Network.ID, String)
}

/// What can be open over the main window.
public enum Sheet: Hashable, Identifiable, Sendable {
  case join(Network.Kind)
  /// Logs in to a network that is there already.
  case login(Network.ID)
  case settings(Network.ID)
  case remove(Network.ID)
  case logOut(Network.ID)
  /// Removes the background service.
  case uninstall

  public var id: Self { self }
}

/// Where the user is in the main window. Pages and the menu bar panel change
/// it to go somewhere.
@MainActor
@Observable
public final class Navigator {
  public var page: Page
  public var sheet: Sheet?
  /// Shown once, over whatever is open.
  public var failure: Failure?

  public init(page: Page = .overview, sheet: Sheet? = nil) {
    self.page = page
    self.sheet = sheet
  }

  /// Runs what a control asked for, and says why if it fails.
  public func perform(_ action: @escaping @Sendable () async throws -> Void) async {
    do {
      try await action()
    } catch {
      failure = Failure(error)
    }
  }
}

/// Why something that the user asked for did not happen.
public struct Failure: Equatable, Sendable {
  public let error: DaemonError

  public init(_ error: any Error) {
    self.error = error as? DaemonError ?? .failed(String(describing: error))
  }
}
