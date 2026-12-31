import PolynetModel
import SwiftUI

/// The contents of the main window.
public struct MainWindow: View {
  /// How large the window is at first, and at least.
  public static let size = CGSize(width: 780, height: 520)

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @Environment(Service.self) private var service
  @Environment(AppUpdate.self) private var update: AppUpdate?
  @Environment(\.accessibilityReduceMotion) private var reduceMotion

  public init() {}

  public var body: some View {
    let shown = Shown(store, service)
    ZStack { content(shown).transition(.swap) }
      .animated(Motion.short, value: shown.kind)
      .overlay(alignment: .bottomLeading) { updateNotice(shown) }
      .frame(maxWidth: .infinity, maxHeight: .infinity)
      .frame(minWidth: Self.size.width, minHeight: Self.size.height)
      .background(Color(nsColor: .textBackgroundColor))
      .ignoresSafeArea()
      .sheet(item: sheet(over: shown)) { SheetContent(sheet: $0) }
      .alert(
        Text(L10n.failureTitle),
        isPresented: Binding(get: { navigator.failure != nil }, set: { _ in navigator.failure = nil }),
        presenting: navigator.failure
      ) { _ in
      } message: { failure in
        Text(plain: failure.error.text)
      }
      .alert(
        Text(L10n.commandNotCreatedTitle),
        isPresented: Binding(
          get: { service.warnings.commandNotCreated != nil && navigator.sheet == nil && !shown.hidesSheets },
          set: { _ in service.warnings = [] }),
        presenting: service.warnings.commandNotCreated
      ) { _ in
      } message: { _ in
        Text(L10n.commandNotCreatedMessage)
      }
      .alert(Text(L10n.updateNoneTitle), isPresented: isAnswer(.upToDate)) {
      } message: {
        Text(L10n.updateNoneMessage(version: update?.version ?? ""))
      }
      .alert(Text(L10n.updateCheckFailedTitle), isPresented: isAnswer(.failed)) {
      } message: {
        Text(L10n.updateCheckFailedMessage)
      }
  }

  private func isAnswer(_ answer: AppUpdate.Answer) -> Binding<Bool> {
    Binding {
      update?.answer == answer && navigator.sheet == nil
    } set: { _ in
      update?.answer = nil
    }
  }

  /// A later version of the app may be what helps when there is no sidebar, for
  /// example because the service does not run. Then it is where it would be
  /// there.
  private func updateNotice(_ shown: Shown) -> some View {
    ZStack {
      if shown.hasUpdateNotice, let notice = update?.notice {
        NoticeView(notice: .app(notice)).transition(.notice)
      }
    }
    .padding(10)
    .animated(Motion.short, value: update?.notice == nil)
  }

  /// A sheet that has to wait is still the one that is open, for whoever wants to
  /// open another.
  private func sheet(over shown: Shown) -> Binding<Sheet?> {
    Binding {
      shown.hidesSheets ? nil : navigator.sheet
    } set: {
      if !shown.hidesSheets { navigator.sheet = $0 }
    }
  }

  @ViewBuilder private func content(_ shown: Shown) -> some View {
    switch shown {
    case .nothing:
      Color.clear
    case .service(let state):
      ServicePage(state: state)
        .overlay(alignment: .topLeading) {
          // To the form, with everything that the user has filled in.
          if case .installFailed = state { BackButton(action: service.dismissFailure).disabled(service.isBusy).padding(BackButton.corner) }
        }
    case .welcome:
      WelcomePage(installsService: service.needsInstallation, isAdministrator: service.isAdministrator)
    case .networks(let status, let isUpdating):
      HStack(spacing: 0) {
        Sidebar(status: status.reconnecting(isUpdating))
        ZStack(alignment: .top) {
          page(status, isUpdating: isUpdating).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
            .id(navigator.page.kind)
            .transition(.page(isReduced: reduceMotion))
        }
        .animation(Motion.short, value: navigator.page.kind)
      }
      .task { await store.watchTraffic() }
    }
  }

  @ViewBuilder private func page(_ status: DaemonStatus, isUpdating: Bool) -> some View {
    switch navigator.page {
    case .overview:
      OverviewPage(status: status, isUpdating: isUpdating)
    case .devices(let selection):
      DevicesPage(status: status.reconnecting(isUpdating), selection: selection)
    case .network(let id):
      if let network = status.reconnecting(isUpdating).networks.first(where: { $0.id == id }) {
        NetworkPage(network: network)
      } else {
        // The network was removed, perhaps by the command line.
        Color.clear.onAppear { navigator.page = .overview }
      }
    }
  }
}

/// What is in each sheet.
public struct SheetContent: View {
  private let sheet: Sheet

  @Environment(Service.self) private var service

  public init(sheet: Sheet) { self.sheet = sheet }

  public var body: some View { content.modifier(SmoothHeight()) }

  @ViewBuilder private var content: some View {
    switch sheet {
    case .join(let kind): JoinSheet(service.joining ?? Joining(NetworkForm(joining: kind)))
    case .login(let network): LoginSheet(network: network)
    case .settings(let network): SettingsSheet(network: network)
    case .remove(let network): RemoveSheet(network: network)
    case .logOut(let network): LogOutSheet(network: network)
    case .uninstall: UninstallSheet()
    }
  }
}

/// Lets a sheet grow and shrink when what is in it does. All that is in it is in
/// its place at once, because the system's controls do not move together with
/// the rest.
private struct SmoothHeight: ViewModifier {
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  /// Nil until it is known, and then at once: the sheet opens with its size.
  @State private var height: CGFloat?

  func body(content: Content) -> some View {
    content
      .fixedSize(horizontal: false, vertical: true)
      .onGeometryChange(for: CGFloat.self) {
        $0.size.height
      } action: { new in
        withAnimation(height == nil || reduceMotion ? nil : Motion.short) { height = new }
      }
      .modifier(Height(height: height))
  }

  /// SwiftUI asks for every height in between only if it is computed like this.
  /// Otherwise the window would have the last one at once.
  private struct Height: ViewModifier, Animatable {
    var height: CGFloat?

    nonisolated var animatableData: CGFloat {
      get { height ?? 0 }
      set { if height != nil { height = newValue } }
    }

    func body(content: Content) -> some View { content.frame(height: height, alignment: .top).clipped() }
  }
}

/// A page that scrolls if it is longer than the window.
struct PageScroll<Content: View>: View {
  @ViewBuilder var content: Content

  var body: some View {
    ScrollView {
      VStack(alignment: .leading, spacing: 0) { content }
        .padding(.horizontal, 20)
        .padding(.vertical, 18)
    }
    .scrollBounceBehavior(.basedOnSize)
  }
}
