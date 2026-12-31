import Darwin.crt_externs
import Foundation

/// The programs in the app, and where they are in it (bundle-polynet.sh).
public enum AppProgram: String, Sendable {
  case app = "Contents/MacOS/Polynet"
  /// Asks for the password of an administrator. An app of its own, but the system
  /// shows the same name and icon for it.
  case administrator = "Contents/Helpers/Polynet.app/Contents/MacOS/Polynet"
  case polynet = "Contents/Helpers/polynet"

  public func file(in app: URL) -> URL { app.appending(path: rawValue, directoryHint: .notDirectory) }
}

/// This process, whatever the one that started it wants it to be.
public enum OwnProcess {
  public struct Misplaced: Error, CustomStringConvertible {
    public let description: String
  }

  /// The program that runs, as the kernel knows it. Bundle.main does not do: a
  /// variable in the environment can make it another app before main begins,
  /// unless the hardened runtime prevents that.
  public static func program() throws -> URL {
    var path = [UInt8](repeating: 0, count: 4 * Int(MAXPATHLEN))
    let length = proc_pidpath(getpid(), &path, UInt32(path.count))
    guard length > 0 else { throw POSIXError(POSIXErrorCode(rawValue: errno) ?? .ENOENT) }
    return URL(filePath: String(decoding: path.prefix(Int(length)), as: UTF8.self), directoryHint: .notDirectory)
  }

  /// The app that the program is a part of, as this one of its programs, and where
  /// it is now: the user may have moved it since it was opened.
  public static func app(as own: AppProgram = .app) throws -> URL {
    let program = try program()
    let place = own.rawValue.split(separator: "/").map(String.init)
    guard program.pathComponents.suffix(place.count) == place[...] else {
      throw Misplaced(description: "the program is not at \(own.rawValue) in the app")
    }
    return place.reduce(program) { url, _ in url.deletingLastPathComponent() }
  }

  /// Drops the environment and the working directory, which the caller chose and
  /// which other programs would get from this one.
  public static func forgetCaller() {
    // All at once: unsetenv cannot remove what has no name or no equals sign, and
    // Foundation does not list every name.
    _NSGetEnviron().pointee?.pointee = nil
    chdir("/")
  }
}
