import CryptoKit
import Foundation
import PolynetCommands

/// What a shell has to run as root so that the polynet in the app does
/// something.
///
/// Any program of the user can change the app's files, also while the password
/// is asked for. So root first copies polynet to where only root can change it,
/// and runs the copy if it is the program that the app was built with.
public struct RootCommand {
  /// The polynet in the app.
  public var program: String
  /// The SHA-256 that it has to have, in hexadecimal.
  public var digest: String
  /// Does not exist yet, and nobody else can replace it once it does
  /// (AdministratorRequest).
  public var folder: String
  /// For polynet.
  public var arguments: [String]

  public init(program: String, digest: String, folder: String, arguments: [String]) {
    self.program = program
    self.digest = digest
    self.folder = folder
    self.arguments = arguments
  }

  /// Always succeeds and says at the end what it did. AppleScript has no use for
  /// the output of a command that fails.
  private static let script = """
    folder=$1 program=$2 digest=$3
    shift 3
    umask 077
    /bin/mkdir "$folder" || { echo "no folder"; exit 0; }
    trap '/bin/rm -rf "$folder"' EXIT
    [ -f "$program" ] || { echo "missing"; exit 0; }
    /bin/cat "$program" >"$folder/polynet" || { echo "no copy"; exit 0; }
    [ "$(/usr/bin/shasum -a 256 <"$folder/polynet")" = "$digest  -" ] || { echo "changed"; exit 0; }
    /bin/chmod 500 "$folder/polynet"
    umask 022
    "$folder/polynet" "$@"
    code=$?
    echo
    echo "exit $code"
    """

  /// The command for the shell. That one still has the environment and the
  /// working directory of the process that asks for the password, which therefore
  /// has to call OwnProcess.forgetCaller before. What it starts here has only the
  /// PATH.
  public var line: String {
    let words =
      ["/usr/bin/env", "-i", "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "/bin/sh", "-c", Self.script, "polynet"]
      + [folder, program, digest] + arguments
    return words.map(Shell.quote).joined(separator: " ") + " </dev/null 2>/dev/null"
  }
}

/// The SHA-256 of a file, in hexadecimal.
public func sha256(of file: URL) throws -> String {
  SHA256.hash(data: try Data(contentsOf: file, options: .alwaysMapped)).map { String(format: "%02x", $0) }.joined()
}
