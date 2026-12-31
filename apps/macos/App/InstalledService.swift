import Foundation
import PolynetAPI
import PolynetCommands
import PolynetModel
import PolynetProcess
import ServiceManagement

/// The service that `polynet install` sets up (internal/service).
struct InstalledService: ServiceManager {
  private static let plist = "/Library/LaunchDaemons/io.github.liangbai2333.polynet.plist"

  /// The daemon is one that somebody started by hand, so whether the service is
  /// installed says nothing about it. It is left alone, too.
  let isDevelopment: Bool

  var isInstalled: Bool { isDevelopment || FileManager.default.fileExists(atPath: Self.plist) }

  var configurationFile: String? { isDevelopment ? nil : "/Library/Application Support/Polynet/config.json" }

  var isAdministrator: Bool { Account.isAdministrator }

  var userName: String { Account.name }

  /// The way that Apple has for a plist that no app has registered. launchctl does
  /// not know of the switch.
  var isTurnedOff: Bool {
    !isDevelopment && SMAppService.statusForLegacyPlist(at: URL(filePath: Self.plist)) == .requiresApproval
  }

  func openSystemSettings() { SMAppService.openSystemSettingsLoginItems() }

  func run(
    _ command: ServiceCommand, started: @escaping @MainActor @Sendable () -> Void
  ) async -> ServiceOutcome {
    if isDevelopment { return .failed(ServiceFailure(.noResult, detail: "The app was started with -socket.")) }
    let request = AdministratorRequest(command)
    let folder = request.folder
    let input = Pipe()
    // The other process hears nothing of the command until that is done.
    let watch = Task {
      while !Task.isCancelled {
        if Self.isRoots(folder) { return await started() }
        try? await Task.sleep(for: .milliseconds(100))
      }
    }
    let outcome = await withTaskCancellationHandler {
      await withCheckedContinuation { continuation in
        DispatchQueue.global(qos: .userInitiated).async {
          continuation.resume(returning: request.ask(input: input) { try OwnProcess.app() })
        }
      }
    } onCancel: {
      if !Self.isRoots(folder) { try? input.fileHandleForWriting.close() }
    }
    watch.cancel()
    await watch.value
    return outcome
  }

  func openSignedProgram() -> SignedProgram? {
    guard !isDevelopment, let app = try? OwnProcess.app(),
      let signature = try? Data(contentsOf: app.appending(path: "Contents/Resources/polynet.sig")),
      let file = try? FileHandle(forReadingFrom: AppProgram.polynet.file(in: app))
    else { return nil }
    return SignedProgram(signature: signature, file: file)
  }

  private static func isRoots(_ folder: String) -> Bool {
    var information = stat()
    return lstat(folder, &information) == 0 && information.st_uid == 0
  }
}
