import AppKit
import PolynetAdministrator
import PolynetCommands
import PolynetProcess

// The program in the app that asks for the password of an administrator and has
// polynet do something as root (docs/decisions.md ADR-040).
//
// It is an app of its own, because AppleScript blocks the main thread until the
// user has entered the password and the command is done, and because the app
// itself has to load Sparkle, which this one must not (Polynet.entitlements). It
// has the name and the icon of the app, and so has the system's dialog. Its
// Info.plist keeps it out of the Dock and in the background, so that the dialog
// gets the keyboard.
//
// Any program of the user can start this. So it takes nothing but which of a few
// things to do, and finds out everything else by itself.

typealias Answer = AdministratorRequest.Answer

/// Whoever develops the app has the released one installed. check-release.sh looks
/// for the text.
#if DEBUG
  let refusal: String? = "a debug build does not change the service"
#else
  let refusal: String? = nil
#endif

func end(_ answer: Answer, _ text: String) -> Never {
  try? FileHandle.standardOutput.write(contentsOf: Data(text.utf8))
  exit(answer.rawValue)
}

/// The app has the other end of the input. It is closed when the user does not
/// want this any more or when the app is gone. That takes the dialog away, but not
/// a command that runs already.
func endWithInput() {
  Thread.detachNewThread {
    var byte: UInt8 = 0
    while read(STDIN_FILENO, &byte, 1) > 0 {}
    _exit(Answer.cancelled.rawValue)
  }
}

guard let request = AdministratorRequest(arguments: Array(CommandLine.arguments.dropFirst())) else { exit(EX_USAGE) }
if let refusal { end(.failed, refusal) }
// The shell that runs as root gets these from here.
OwnProcess.forgetCaller()
endWithInput()

let app: URL
let program: URL
do {
  app = try AppSignature.checkSelf(as: .administrator)
  program = AppProgram.polynet.file(in: app)
  guard try sha256(of: program) == BundledProgram.digest else {
    end(.changed, "the polynet in the app is another one")
  }
} catch {
  end(.changed, String(describing: error))
}
let command = RootCommand(
  program: program.path, digest: BundledProgram.digest, folder: request.folder,
  arguments: request.command.arguments(user: Account.name))
let reason = request.command.reason(isAdministrator: Account.isAdministrator, languages: languages(of: app))

// The system only knows the name of a program that is an app to it.
_ = NSApplication.shared
do {
  end(.done, try ShellScript.run(command.line, asAdministratorFor: reason))
} catch {
  switch error {
  case .cancelled: end(.cancelled, "")
  case .failed(let text): end(.failed, text)
  }
}
