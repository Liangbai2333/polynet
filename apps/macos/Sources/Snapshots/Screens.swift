import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

/// A picture to draw. Each area of the app lists its own in a file
/// Screens+<Area>.swift.
@MainActor
struct Screen {
  let name: String
  let size: CGSize?
  let view: AnyView

  /// The main window with what this daemon says.
  static func window(
    _ name: String, _ daemon: FakeDaemon = FakeDaemon(), connection: AppStore.Connection? = nil,
    activity: Service.Activity = .idle, isInstalled: Bool = true, userName: String = "sam",
    isTurnedOff: Bool = false, page: Page = .overview, update: Update? = nil
  ) -> Screen {
    screen(
      name, size: MainWindow.size, daemon, connection: connection, activity: activity, isInstalled: isInstalled,
      userName: userName, isTurnedOff: isTurnedOff, page: page, update: update
    ) { MainWindow() }
  }

  /// A sheet alone: windows that are not on the screen cannot have one.
  static func sheet(_ name: String, _ daemon: FakeDaemon = FakeDaemon(), _ sheet: Sheet) -> Screen {
    screen(name, size: nil, daemon) { SheetContent(sheet: sheet).background(Color(nsColor: .windowBackgroundColor)) }
  }

  /// Any view. Without a size it is as large as it wants to be.
  static func screen(
    _ name: String, size: CGSize? = nil, _ daemon: FakeDaemon = FakeDaemon(), connection: AppStore.Connection? = nil,
    activity: Service.Activity = .idle, isInstalled: Bool = true, userName: String = "sam",
    isTurnedOff: Bool = false, page: Page = .overview, update: Update? = nil,
    @ViewBuilder _ view: () -> some View
  ) -> Screen {
    let store = AppStore(
      daemon: daemon, connection: connection ?? .connected(daemon.status), traffic: Fixtures.traffic(of: daemon.status))
    let service = Service(
      store: store,
      manager: FakeServiceManager(isInstalled: isInstalled, userName: userName, isTurnedOff: isTurnedOff),
      bundledVersion: "v0.2.0", activity: activity)
    let navigator = Navigator(page: page)
    return Screen(
      name: name, size: size,
      view: AnyView(
        view().environment(store).environment(service).environment(navigator)
          .environment(update?.model(store, service, navigator))))
  }
}

/// Makes its content again for every picture, so that each one starts over: a
/// search is still going on, and a sheet forgets the password when it closes.
struct Fresh<Content: View>: View {
  @ViewBuilder let content: () -> Content

  var body: some View { content() }
}

enum Screens {
  /// Every screen, with the numbers of the design.
  @MainActor static var all: [Screen] { overview + networks + devices + service + joining + updates }
}
