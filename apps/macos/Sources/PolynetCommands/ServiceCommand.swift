/// What the app has an administrator do to the background service.
public enum ServiceCommand: Hashable, Sendable {
  /// Before the first network is joined.
  case install
  /// Installs the version that is in the app over the one that is there.
  case update
  case start
  case uninstall(deletesData: Bool)
}

extension ServiceCommand {
  /// What polynet is started with. An installation lets the user use it. An
  /// update does not change who may, because whoever enters the password for it
  /// is not told of that.
  public func arguments(user: String) -> [String] {
    switch self {
    case .install: ["install", "--operator", user, "--json"]
    case .update: ["install", "--json"]
    case .start: ["start", "--json"]
    case .uninstall(let deletesData): ["uninstall"] + (deletesData ? ["--purge"] : []) + ["--json"]
    }
  }

  private static let names: [ServiceCommand: String] = [
    .install: "install", .update: "update", .start: "start", .uninstall(deletesData: false): "uninstall",
    .uninstall(deletesData: true): "uninstall-data",
  ]

  /// For another process.
  public var name: String { Self.names[self]! }

  public init?(name: String) {
    guard let command = Self.names.first(where: { $0.value == name })?.key else { return nil }
    self = command
  }
}
