import Foundation

/// What the app wants from the program in it that asks for the password of an
/// administrator (Administrator/main.swift). Any program of the user can ask for
/// the same, so there is nothing in it but which of a few things to do.
public struct AdministratorRequest: Equatable, Sendable {
  public let command: ServiceCommand
  /// Of the folder that root makes, by which the app sees that the command runs.
  public let id: UUID

  public init(_ command: ServiceCommand, id: UUID = UUID()) {
    self.command = command
    self.id = id
  }

  /// As the arguments of the program.
  public var arguments: [String] { [command.name, id.uuidString] }

  public init?(arguments: [String]) {
    guard arguments.count == 2, let command = ServiceCommand(name: arguments[0]), let id = UUID(uuidString: arguments[1])
    else { return nil }
    self.init(command, id: id)
  }

  /// The folder. Does not exist yet. Nobody can rename what somebody else has in
  /// /tmp.
  public var folder: String { "/private/tmp/polynet-\(id.uuidString)" }

  /// How the program ends. What it says is in its output.
  public enum Answer: Int32, Sendable {
    /// Root has run the command, which says how that went.
    case done = 0
    case cancelled = 10
    /// The app is not as it was built, so nobody was asked for anything.
    case changed = 11
    case failed = 12
  }
}
