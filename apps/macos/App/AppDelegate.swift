import AppKit
import PolynetAPI
import PolynetModel
import PolynetUI
import SwiftUI

@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
  private let client: DaemonClient
  let model: Model
  private let mainWindow: MainWindowController
  private let menuBar: MenuBarController

  override init() {
    // For development, with a daemon that runs as yourself:
    //   polynet daemon --dev
    //   Polynet.app/Contents/MacOS/Polynet -socket <path of its polynet.sock>
    let socket = UserDefaults.standard.string(forKey: "socket")
    #if DEBUG
      // Or else it would use the daemon that is installed on this Mac.
      if socket == nil {
        FileHandle.standardError.write(Data("polynet: a debug build needs -socket <path>\n".utf8))
        exit(64)
      }
    #endif
    do {
      client = try DaemonClient(socket: socket ?? DaemonClient.installedSocket)
    } catch {
      fatalError("cannot create the client: \(error)")
    }
    let store = AppStore(daemon: client)
    let service = Service(
      store: store, manager: InstalledService(isDevelopment: socket != nil), bundledVersion: BundledProgram.version)
    let navigator = Navigator()
    model = Model(
      store: store, service: service, navigator: navigator, update: AppUpdate(store, service, navigator))
    mainWindow = MainWindowController(model: model)
    menuBar = MenuBarController(model: model, openMainWindow: mainWindow.show)
    super.init()
  }

  func applicationDidFinishLaunching(_ notification: Notification) {
    NSWindow.allowsAutomaticWindowTabbing = false
    // SwiftUI leaves this menu there although nothing is in it, and would add
    // it again.
    NSApp.mainMenu?.items.first { $0.submenu === NSApp.helpMenu }?.isHidden = true
    // As long as the app runs, with or without a window.
    Task { try? await client.run() }
    Task { await model.store.run() }
    Task { await model.service.followSwitch() }
    Task {
      await model.service.updateAutomatically(memory: Preferences()) {
        model.navigator.isOccupied || model.update?.isInstalling == true
      }
    }
    Task { await model.update?.checkAutomatically() }
    menuBar.show()
    mainWindow.show()
    showFailures()
  }

  /// Perhaps from System Settings.
  func applicationDidBecomeActive(_ notification: Notification) { model.service.lookWhetherTurnedOff() }

  /// The user clicked the icon in the Dock or opened the app again.
  func applicationShouldHandleReopen(_ app: NSApplication, hasVisibleWindows: Bool) -> Bool {
    mainWindow.show()
    return false
  }

  func applicationShouldTerminateAfterLastWindowClosed(_ app: NSApplication) -> Bool { false }

  func uninstall() {
    model.navigator.sheet = .uninstall
    mainWindow.show()
  }

  /// The main window says why something did not work, also if it was asked for
  /// in the panel, and what came of looking for a later version.
  private func showFailures() {
    let isSomethingToSay = withObservationTracking {
      model.navigator.failure != nil || model.update?.answer != nil
    } onChange: { [weak self] in
      Task { @MainActor in self?.showFailures() }
    }
    if isSomethingToSay, menuBar.isPanelOpen || !mainWindow.isOpen { mainWindow.show() }
  }
}

extension Navigator {
  /// What the user fills in or is asked is always in a sheet.
  fileprivate var isOccupied: Bool { sheet != nil }
}

extension AppUpdate {
  /// Nil if the app was built without a key for its updates. Then nothing of
  /// Sparkle is ever in use.
  fileprivate convenience init?(_ store: AppStore, _ service: Service, _ navigator: Navigator) {
    let app = Bundle.main
    guard let key = app.object(forInfoDictionaryKey: "SUPublicEDKey") as? String, !key.isEmpty,
      let version = app.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String
    else { return nil }
    self.init(of: version, by: SparkleUpdater(), memory: Preferences(), store: store, service: service) {
      navigator.isOccupied
    }
  }
}

/// The app's preferences.
private struct Preferences: UpdateMemory, AppUpdateMemory {
  var versionThatRan: String? {
    get { UserDefaults.standard.string(forKey: "versionThatRan") }
    nonmutating set { UserDefaults.standard.set(newValue, forKey: "versionThatRan") }
  }

  var checksAutomatically: Bool? {
    get { UserDefaults.standard.object(forKey: "checksForUpdates") as? Bool }
    nonmutating set { UserDefaults.standard.set(newValue, forKey: "checksForUpdates") }
  }

  var lastCheck: Date? {
    get { UserDefaults.standard.object(forKey: "lastCheckForUpdates") as? Date }
    nonmutating set { UserDefaults.standard.set(newValue, forKey: "lastCheckForUpdates") }
  }

  var newestVersion: String? {
    get { UserDefaults.standard.string(forKey: "newestVersion") }
    nonmutating set { UserDefaults.standard.set(newValue, forKey: "newestVersion") }
  }
}

/// What all windows share.
@MainActor
struct Model {
  let store: AppStore
  let service: Service
  let navigator: Navigator
  /// Nil if the app was built without a key for its updates.
  let update: AppUpdate?

  func host(_ view: some View) -> some View {
    view.environment(store).environment(service).environment(navigator).environment(update)
  }
}
