import PolynetModel
import SwiftUI

/// The contents of the panel under the menu bar icon.
public struct PanelView: View {
  public static let width: CGFloat = 340

  /// Shows the main window, which also closes the panel.
  private let openMainWindow: () -> Void
  @State private var query: String

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @Environment(Service.self) private var service

  /// The query is what is in the search field at first.
  public init(query: String = "", openMainWindow: @escaping () -> Void) {
    self.openMainWindow = openMainWindow
    _query = State(initialValue: query)
  }

  public var body: some View {
    content
      .frame(width: Self.width)
      .fixedSize(horizontal: false, vertical: true)
      .background(Color(nsColor: .textBackgroundColor))
      .clipShape(shape)
      .overlay { shape.strokeBorder(Shade.panelBorder) }
  }

  private var shape: RoundedRectangle { RoundedRectangle(cornerRadius: 18, style: .continuous) }

  @ViewBuilder private var content: some View {
    switch Shown(store, service) {
    case .nothing:
      ProgressView().controlSize(.small).padding(36)
    case .networks(let status, let isUpdating):
      networks(Headline(status, isUpdating: isUpdating), status.reconnecting(isUpdating).networks)
    case .welcome:
      FullPage(L10n.welcomeTitle, message: Text(L10n.welcomeMessage)) {
        Button(L10n.joinNetwork) { join() }.buttonStyle(.borderedProminent)
      }
      .padding(.horizontal, 50)
      .padding(.vertical, 36)
    case .service(let state):
      ServicePage(state: state)
        .padding(.horizontal, 24)
        .padding(.vertical, 36)
    }
  }

  private func networks(_ headline: Headline, _ networks: [Network]) -> some View {
    VStack(spacing: 0) {
      header(headline)
      VStack(spacing: 0) {
        PanelResults(query: $query, networks: networks) { match in
          open(.devices(.device(match.id)))
        } otherwise: {
          PanelList(rowHeight: NetworkRow.height, count: networks.count) {
            ForEach(networks) { network in
              NetworkRow(network: network) {
                open(.network(network.id))
              } logIn: {
                navigator.sheet = .login(network.id)
                open(.network(network.id))
              }
            }
          }
        }
        Rectangle().fill(Color.divider).frame(height: 1).padding(.horizontal, 8).padding(.vertical, 6)
        HStack(spacing: 0) {
          Button(L10n.joinNetwork) { join() }.needsDaemon()
          Spacer(minLength: 12)
          Button(L10n.panelOpenWindow) { openMainWindow() }
        }
        .buttonStyle(.textLink(.emphasized))
        .padding(.horizontal, 8)
        .frame(height: 24)
      }
      .padding(.init(top: 0, leading: 8, bottom: 8, trailing: 8))
    }
  }

  private func header(_ headline: Headline) -> some View {
    HStack(spacing: 12) {
      LiveIcon(networks: headline.dots, size: 36)
      VStack(alignment: .leading, spacing: 0) {
        Text(headline.title.text).line(.panelTitle).accessibilityAddTraits(.isHeader)
          .contentTransition(.numericText()).swaps(headline.title.topic)
        if let detail = headline.panelDetail {
          // Two lines are enough for a long name and what is wrong with it.
          Text(detail).paragraph(.body).lineLimit(2).truncationMode(.middle).foregroundStyle(.secondary)
            .frame(minHeight: TextRole.body.lineHeight)
            .swaps(headline.detail.topic)
        }
      }
      Spacer(minLength: 0)
    }
    .animated(Motion.long, value: headline.title)
    .padding(.init(top: 12, leading: 16, bottom: 10, trailing: 16))
  }

  private func open(_ page: Page) {
    navigator.page = page
    openMainWindow()
  }

  private func join() {
    // Not over a sheet for it that is open already and may be half filled in.
    if case .join = navigator.sheet {} else { navigator.sheet = .join(.tailscale) }
    openMainWindow()
  }
}

/// Rows that scroll if there are many.
private struct PanelList<Rows: View>: View {
  let rowHeight: CGFloat
  let count: Int
  @ViewBuilder let rows: Rows

  /// Half a row at the end shows that there are more.
  private static var rowsAtMost: Double { 8.5 }

  var body: some View {
    ScrollView {
      VStack(spacing: 0) { rows }
    }
    .scrollBounceBehavior(.basedOnSize)
    // Or else the shadow of the last switch ends at a line.
    .scrollClipDisabled(Double(count) <= Self.rowsAtMost)
    .frame(height: min(Double(count), Self.rowsAtMost) * rowHeight)
  }
}

/// The search field, and under it what it finds or, while it is empty,
/// something else.
private struct PanelResults<Otherwise: View>: View {
  @Binding var query: String
  let networks: [Network]
  let open: (PanelSearch.Match) -> Void
  @ViewBuilder let otherwise: Otherwise

  /// Nil is the first one.
  @State private var chosen: DeviceKey?

  var body: some View {
    let matches = PanelSearch.matches(for: query, in: networks)
    let selected = matches.firstIndex { $0.id == chosen } ?? 0
    SearchField(prompt: L10n.panelSearch, text: $query, isInPanel: true) { step in
      guard !matches.isEmpty else { return }
      chosen = matches[min(max(selected + step, 0), matches.count - 1)].id
    } submit: {
      if !matches.isEmpty { open(matches[selected]) }
    }
    .frame(height: 24)
    .padding(.init(top: 0, leading: 8, bottom: 8, trailing: 8))
    .onChange(of: query) { chosen = nil }

    if query.allSatisfy(\.isWhitespace) {
      otherwise
    } else if matches.isEmpty {
      let isConnected = networks.contains { $0.state == .connected }
      VStack(spacing: 2) {
        Text(isConnected ? L10n.searchNothingTitle : L10n.devicesNotConnectedTitle).line(.headline)
        Text(isConnected ? L10n.searchNothingMessage : L10n.devicesNotConnectedMessage)
          .paragraph(.body).multilineTextAlignment(.center).foregroundStyle(.secondary)
      }
      .frame(maxWidth: .infinity)
      .padding(.vertical, 24)
      .accessibilityElement(children: .combine)
    } else {
      ScrollViewReader { scroll in
        PanelList(rowHeight: DeviceRow.height, count: matches.count) {
          ForEach(matches) { match in
            DeviceRow(match: match, isSelected: match.id == matches[selected].id) { open(match) }
          }
        }
        .onChange(of: matches[selected].id) { _, id in scroll.scrollTo(id) }
      }
    }
  }
}

private struct NetworkRow: View {
  static let height: CGFloat = 46

  let network: Network
  let open: () -> Void
  let logIn: () -> Void

  var body: some View {
    Button(action: open) {
      HStack(spacing: 8) {
        StatusDot(network: network)
        VStack(alignment: .leading, spacing: 1) {
          Text(verbatim: network.name).line(.headline)
          Text(network.panelDetail).line(.caption)
            .foregroundStyle(Headline.Trouble(network) == nil ? .secondary : .primary)
        }
        Spacer(minLength: 0)
        if network.condition == .connected {
          Image(systemName: "chevron.right").font(.system(size: 11, weight: .semibold)).foregroundStyle(.tertiary)
        }
        // Room for the real one, which cannot be inside of another button.
        control.hidden()
      }
      .padding(.horizontal, 8)
      .frame(height: Self.height)
    }
    .buttonStyle(RowButtonStyle.panel)
    // VoiceOver says what is in the row before what is in the overlay.
    .accessibilitySortPriority(1)
    .overlay(alignment: .trailing) { control.padding(.trailing, 8) }
    .accessibilityElement(children: .contain)
  }

  @ViewBuilder private var control: some View {
    if network.condition == .needsLogin {
      Button(L10n.panelLogIn, action: logIn).buttonStyle(.borderedProminent)
        .needsDaemon()
        .accessibilityLabel(Text(L10n.panelLogInTo(network: network.name)))
    } else {
      PauseToggle(network: network)
    }
  }
}

private struct DeviceRow: View {
  static let height: CGFloat = 32

  let match: PanelSearch.Match
  let isSelected: Bool
  let open: () -> Void

  var body: some View {
    Button(action: open) {
      HStack(spacing: 12) {
        // The end of a long name is what tells the devices apart.
        Text("\(Text(verbatim: match.device.name).fontWeight(.medium))\(network)")
          .line(.body)
          .truncationMode(.middle)
        Spacer(minLength: 0)
        Text(verbatim: match.address).line(.body).foregroundStyle(.secondary).monospacedDigit().layoutPriority(1)
      }
      .opacity(match.device.isOnline ? 1 : 0.4)
      .padding(.horizontal, 8)
      .frame(height: Self.height)
      .background(isSelected ? Color.selection : .clear, in: .rect(cornerRadius: 8, style: .continuous))
    }
    .buttonStyle(RowButtonStyle.panel)
    .accessibilityAddTraits(isSelected ? .isSelected : [])
  }

  private var network: Text { Text(verbatim: ".\(match.network)").foregroundStyle(.secondary) }
}

extension RowButtonStyle {
  /// Rows in the panel have no card around them.
  fileprivate static let panel = RowButtonStyle(inset: EdgeInsets(), cornerRadius: 8)
}

extension Headline {
  /// The panel has less room than the overview, and shows no devices.
  var panelDetail: LocalizedStringResource? {
    switch detail {
    case .devices(let online, _): L10n.overviewDevices(online: online)
    case .connecting: nil
    default: detail.text
    }
  }
}

extension Network {
  /// The line under the name in the panel.
  var panelDetail: LocalizedStringResource {
    switch condition {
    case .connected: L10n.panelNetworkConnected(kind: kind.name, online: onlineCount)
    case .paused: L10n.panelNetworkPaused
    case .needsLogin where isLoginExpired: L10n.loginExpired
    default: condition.text
    }
  }
}
