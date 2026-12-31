import Carbon
import Foundation

/// AppleScript's "do shell script", which is how the system asks for an
/// administrator's password and then runs something as root.
@MainActor
public enum ShellScript {
  public enum Failure: Error, Equatable {
    /// The user did not enter a password.
    case cancelled
    case failed(String)
  }

  /// Blocks until the command is done, and returns what it printed. With a
  /// reason, the user is asked for the password of an administrator, reads why,
  /// and the command runs as root.
  public static func run(_ command: String, asAdministratorFor reason: String?) throws(Failure) -> String {
    // What comes from elsewhere is only ever an argument, so nothing in it can
    // become a part of the script.
    let source = """
      on run_as_user(command)
        do shell script command
      end run_as_user
      on run_as_administrator(command, reason)
        do shell script command with prompt reason with administrator privileges
      end run_as_administrator
      """
    let arguments = NSAppleEventDescriptor.list()
    arguments.insert(NSAppleEventDescriptor(string: command), at: 1)
    if let reason { arguments.insert(NSAppleEventDescriptor(string: reason), at: 2) }
    let event = NSAppleEventDescriptor(
      eventClass: AEEventClass(kASAppleScriptSuite), eventID: AEEventID(kASSubroutineEvent), targetDescriptor: nil,
      returnID: AEReturnID(kAutoGenerateReturnID), transactionID: AETransactionID(kAnyTransactionID))
    event.setDescriptor(
      NSAppleEventDescriptor(string: reason == nil ? "run_as_user" : "run_as_administrator"),
      forKeyword: AEKeyword(keyASSubroutineName))
    event.setDescriptor(arguments, forKeyword: AEKeyword(keyDirectObject))

    var error: NSDictionary?
    let result = NSAppleScript(source: source)?.executeAppleEvent(event, error: &error)
    if let error {
      if error[NSAppleScript.errorNumber] as? Int == userCanceledErr { throw .cancelled }
      throw .failed(String(describing: error))
    }
    guard let text = result?.stringValue else { throw .failed("AppleScript has no result") }
    return text
  }
}
