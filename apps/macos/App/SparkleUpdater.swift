import AppKit
import PolynetAPI
import PolynetModel
import PolynetProcess
import Sparkle

/// Has Sparkle find later versions of the app and install them. AppUpdate decides
/// when, and says to the user what happens: Sparkle does nothing by itself and
/// has no windows here (Info.plist).
@MainActor
final class SparkleUpdater: NSObject, AppUpdater {
  /// Ends when Sparkle is done with a check or an installation, with why it did
  /// not work. There is only one at a time.
  private var session: CheckedContinuation<(any Error)?, Never>?
  private var updater: SPUUpdater?

  /// What Sparkle found in this session.
  private var found: SUAppcastItem?

  /// The installation that the user asked for, if there is one.
  private var installation: Installation?

  private struct Installation {
    let progress: (AppUpdate.Step) -> Void
    let untilItMayQuit: () async -> Void
    var size: UInt64 = 0
    var received: UInt64 = 0
    var quitting: Task<Void, Never>?
  }

  var place: AppPlace {
    // Sparkle would replace what was there when the app was opened.
    let opened = Bundle.main.bundleURL
    guard Self.neverAsksForPassword, let app = try? OwnProcess.app(), Self.isSame(opened, app) else { return .fixed }
    return AppPlace(of: app)
  }

  // MARK: AppUpdater

  func newestVersion() async throws -> String? {
    let host = try Host(for: place)
    defer { host.remove() }
    let error = await run(on: host.bundle) { $0.checkForUpdateInformation() }
    if let error, Self.code(of: error) != .noUpdateError { throw error }
    return error == nil ? found?.versionString : nil
  }

  func install(
    progress: @escaping (AppUpdate.Step) -> Void, untilItMayQuit: @escaping () async -> Void
  ) async -> String {
    guard place == .replaceable else { return "The app cannot be replaced where it is." }
    installation = Installation(progress: progress, untilItMayQuit: untilItMayQuit)
    defer {
      installation?.quitting?.cancel()
      installation = nil
    }
    let error = await run(on: .main) { $0.checkForUpdates() }
    return error.map(Self.report) ?? "Sparkle ended without an error."
  }

  private func run(on host: Bundle, _ start: (SPUUpdater) -> Void) async -> (any Error)? {
    for _ in 1...5 {
      let error = await runOnce(on: host, start)
      guard Self.code(of: error) == .resumeAppcastError else { return error }
      // The installer of an update that failed takes a moment to end, and Sparkle
      // wants to go on with that one.
      try? await Task.sleep(for: .seconds(1))
    }
    return await runOnce(on: host, start)
  }

  private func runOnce(on host: Bundle, _ start: (SPUUpdater) -> Void) async -> (any Error)? {
    found = nil
    let updater = SPUUpdater(hostBundle: host, applicationBundle: .main, userDriver: self, delegate: self)
    // Without the version of the app and that of Sparkle.
    updater.userAgentString = "Polynet"
    do { try updater.start() } catch { return error }
    self.updater = updater
    defer { self.updater = nil }
    return await withCheckedContinuation { session in
      self.session = session
      start(updater)
    }
  }

  // MARK: What went wrong

  private static func code(of error: (any Error)?) -> SUError? {
    guard let error = error as NSError?, error.domain == SUSparkleErrorDomain else { return nil }
    return SUError(rawValue: OSStatus(error.code))
  }

  /// The error and what was behind it, without the paths that may be in it.
  private static func report(_ error: any Error) -> String {
    var lines: [String] = []
    var next: NSError? = error as NSError
    while let error = next, lines.count < 5 {
      lines.append("\(error.domain) \(error.code): \(error.localizedDescription)")
      next = error.userInfo[NSUnderlyingErrorKey] as? NSError
    }
    return lines.joined(separator: "\n").replacing(NSHomeDirectory(), with: "~")
  }

  private static func isSame(_ a: URL, _ b: URL) -> Bool {
    var (first, second) = (stat(), stat())
    return stat(a.path, &first) == 0 && stat(b.path, &second) == 0
      && first.st_dev == second.st_dev && first.st_ino == second.st_ino
  }

  // MARK: Never as root

  /// Takes away Sparkle's way of asking for the password of an administrator.
  /// AppPlace is asked before every installation, but another program can change
  /// the folder of the app after that, and what root would run then is a file in
  /// the app. Without this way, Sparkle gives up with
  /// SUInstallationAuthorizeLaterError instead, as it does for updates in the
  /// background.
  ///
  /// There is no setting for it, so this depends on the exact version of Sparkle
  /// in the project. If it cannot be done, the app only opens the download page.
  private static let neverAsksForPassword: Bool = {
    let name = Selector(
      ("launchInstallerWithHostBundlePath:mainBundlePath:installationType:allowingDriverInteraction:completion:"))
    guard let launcher = NSClassFromString("SUInstallerLauncher"), let method = class_getInstanceMethod(launcher, name)
    else { return false }
    typealias Launch = @convention(c) (AnyObject, Selector, NSString, NSString, NSString, ObjCBool, AnyObject) -> Void
    let launch = unsafeBitCast(method_getImplementation(method), to: Launch.self)
    let withoutPassword: @convention(block) (AnyObject, NSString, NSString, NSString, ObjCBool, AnyObject) -> Void = {
      launch($0, name, $1, $2, $3, false, $5)
    }
    method_setImplementation(method, imp_implementationWithBlock(withoutPassword))
    return true
  }()
}

/// The app that Sparkle compares the newest version with.
private struct Host {
  let bundle: Bundle
  private var folder: URL?

  /// Sparkle does not even check from an app that cannot be replaced because it
  /// was never moved. That one is only checked, never installed over, so its
  /// Info.plist is enough, in another place.
  init(for place: AppPlace) throws {
    guard place == .notMoved else {
      bundle = .main
      return
    }
    let files = FileManager.default
    let folder = files.temporaryDirectory.appending(path: "polynet-\(UUID().uuidString)")
    let contents = folder.appending(path: "Polynet.app/Contents")
    try files.createDirectory(at: contents, withIntermediateDirectories: true)
    try files.copyItem(
      at: Bundle.main.bundleURL.appending(path: "Contents/Info.plist"), to: contents.appending(path: "Info.plist"))
    guard let bundle = Bundle(url: contents.deletingLastPathComponent()) else { throw CocoaError(.fileReadCorruptFile) }
    self.bundle = bundle
    self.folder = folder
  }

  func remove() {
    if let folder { try? FileManager.default.removeItem(at: folder) }
  }
}

extension SparkleUpdater: SPUUpdaterDelegate {
  /// Not the one in the preferences, which Sparkle would prefer.
  func feedURLString(for updater: SPUUpdater) -> String? {
    Bundle.main.object(forInfoDictionaryKey: "SUFeedURL") as? String
  }

  /// Nothing about this Mac is sent, whatever is in the preferences.
  func allowedSystemProfileKeys(for updater: SPUUpdater) -> [String]? { [] }

  /// AppUpdate asks.
  func updaterShouldPromptForPermissionToCheck(forUpdates updater: SPUUpdater) -> Bool { false }

  func updater(_ updater: SPUUpdater, shouldDownloadReleaseNotesForUpdate update: SUAppcastItem) -> Bool { false }

  func updater(_ updater: SPUUpdater, didFindValidUpdate item: SUAppcastItem) { found = item }

  func updater(_ updater: SPUUpdater, didFinishUpdateCycleFor check: SPUUpdateCheck, error: (any Error)?) {
    session?.resume(returning: error)
    session = nil
  }
}

/// Sparkle only gets here after the user has clicked Update.
extension SparkleUpdater: SPUUserDriver {
  func showUpdateFound(
    with item: SUAppcastItem, state: SPUUserUpdateState, reply: @escaping (SPUUserUpdateChoice) -> Void
  ) {
    reply(installation == nil ? .dismiss : .install)
  }

  func showDownloadInitiated(cancellation: @escaping () -> Void) { installation?.progress(.downloading(nil)) }

  func showDownloadDidReceiveExpectedContentLength(_ length: UInt64) {
    installation?.size = length
    installation?.received = 0
  }

  func showDownloadDidReceiveData(ofLength length: UInt64) {
    installation?.received += length
    guard let installation, installation.size > 0 else { return }
    // In whole percents, so that the window is not drawn for every packet.
    let percent = min(installation.received * 100 / installation.size, 100)
    installation.progress(.downloading(Double(percent) / 100))
  }

  func showDownloadDidStartExtractingUpdate() { installation?.progress(.installing) }

  func showReady(toInstallAndRelaunch reply: @escaping (SPUUserUpdateChoice) -> Void) {
    guard let installation else { return reply(.skip) }
    Task {
      await installation.untilItMayQuit()
      reply(.install)
    }
  }

  /// The app was asked to quit, which it does not while a sheet is open. That can
  /// have been opened in the last moment.
  func showInstallingUpdate(withApplicationTerminated isGone: Bool, retryTerminatingApplication quit: @escaping () -> Void) {
    guard let untilItMayQuit = installation?.untilItMayQuit else { return }
    installation?.quitting?.cancel()
    installation?.quitting = Task {
      while true {
        do { try await Task.sleep(for: .seconds(3)) } catch { return }
        await untilItMayQuit()
        quit()
      }
    }
  }

  // The end of the session says all of this.
  func showUpdateNotFoundWithError(_ error: any Error, acknowledgement: @escaping () -> Void) { acknowledgement() }
  func showUpdaterError(_ error: any Error, acknowledgement: @escaping () -> Void) { acknowledgement() }
  func showUpdateInstalledAndRelaunched(_ relaunched: Bool, acknowledgement: @escaping () -> Void) { acknowledgement() }
  func dismissUpdateInstallation() {}

  func showUserInitiatedUpdateCheck(cancellation: @escaping () -> Void) {}
  func showExtractionReceivedProgress(_ progress: Double) {}

  // Never happens.
  func show(_ request: SPUUpdatePermissionRequest, reply: @escaping (SUUpdatePermissionResponse) -> Void) {
    reply(SUUpdatePermissionResponse(automaticUpdateChecks: false, sendSystemProfile: false))
  }
  func showUpdateReleaseNotes(with data: SPUDownloadData) {}
  func showUpdateReleaseNotesFailedToDownloadWithError(_ error: any Error) {}
}
