import PolynetModel
import SwiftUI

/// One network.
struct NetworkPage: View {
  private let original: Network

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator

  init(network: Network) { original = network }

  var body: some View {
    let isOffline = store.status?.isOffline ?? false
    let network = original.reconnecting(isOffline)
    let content = NetworkContent(network, isOffline: isOffline)
    ZStack(alignment: .top) {
      switch content {
      case .details, .detailsWithoutServers:
        PageScroll {
          NetworkHeader(network: network)
          if case .detailsWithoutServers(let fakeIP) = content { ServersLost(fakeIP: fakeIP).padding(.bottom, 12) }
          NetworkDetails(network: network)
        }
      default:
        VStack(spacing: 0) {
          NetworkHeader(network: network)
          message(content, network.name)
        }
        .padding(.horizontal, 20)
        .padding(.vertical, 18)
      }
    }
    .animation(Motion.short, value: content)
  }

  @ViewBuilder private func message(_ content: NetworkContent, _ name: String) -> some View {
    switch content {
    case .details, .detailsWithoutServers:
      EmptyView()
    case .paused:
      EmptyState(Text(L10n.networkPausedTitle(network: name)), message: Text(L10n.networkPausedMessage))
    case .connecting:
      EmptyState(Text(L10n.networkConnectingTitle(network: name)), message: Text(L10n.networkConnectingMessage))
    case .offline:
      EmptyState(Text(L10n.offlineTitle), message: Text(L10n.offlineMessage))
    case .needsLogin:
      EmptyState(Text(L10n.networkNeedsLoginTitle), message: Text(L10n.networkNeedsLoginMessage)) { loginButton }
    case .loginExpired:
      EmptyState(Text(L10n.networkLoginExpiredTitle), message: Text(L10n.networkLoginExpiredMessage)) { loginButton }
    case .loginFailed(let detail):
      EmptyState(Text(L10n.networkLoginFailedTitle), message: Text(L10n.networkLoginFailedMessage)) {
        ActionWithDetail(detail: detail) { loginButton }
      }
    case .needsApproval:
      EmptyState(Text(L10n.networkNeedsApprovalTitle), message: Text(L10n.networkNeedsApprovalMessage))
    case .cannotConnect:
      EmptyState(
        Text(L10n.networkCannotConnectTitle(network: name)),
        message: Text(
          original.kind == .easyTier ? L10n.networkCannotConnectEasyTier : L10n.networkCannotConnectTailscale)
      ) { settingsButton }
    case .fakeIP(let fakeIP):
      EmptyState(
        Text(L10n.networkCannotConnectTitle(network: name)),
        message: Text(L10n.networkFakeIPMessage(host: fakeIP.host, address: fakeIP.address))
      ) { CopyButton(text: fakeIP.host, title: L10n.copyDomain, hasTitle: true) }
    case .startFailed(let detail):
      EmptyState(Text(L10n.networkStartFailedTitle(network: name)), message: Text(L10n.networkStartFailedMessage)) {
        ActionWithDetail(detail: detail) { settingsButton }
      }
    }
  }

  private var loginButton: some View {
    Button(L10n.networkLogIn) { navigator.sheet = .login(original.id) }
      .buttonStyle(.borderedProminent)
      .needsDaemon()
      .keyboardShortcut(.defaultAction)
  }

  private var settingsButton: some View {
    Button(L10n.changeSettings) { navigator.sheet = .settings(original.id) }
      .buttonStyle(.borderedProminent)
      .needsDaemon()
      .keyboardShortcut(.defaultAction)
  }
}

/// Reads the traffic itself, so that the rest of the page is not computed again
/// every second.
private struct NetworkHeader: View {
  let network: Network

  @Environment(AppStore.self) private var store

  var body: some View {
    PageHeader(Text(verbatim: network.name), subtitle: subtitle) {
      KindLogo(kind: network.kind)
    } actions: {
      NetworkMenu(network: network)
      // Until the user logs in there is nothing to turn on.
      if network.condition != .needsLogin { PauseToggle(network: network) }
    }
    .padding(.bottom, 16)
  }

  private var subtitle: Text {
    let state = Text("\(Text(verbatim: network.kind.name)) · \(Text(network.condition.text))")
    if network.condition == .needsLogin { return state.foregroundStyle(Color.primary) }
    guard network.condition == .connected, store.traffic.latest != nil else { return state }
    return Text("\(state) · \(Text(store.traffic.speed(network: network.name).text))")
  }
}

/// What else can be done with a network.
private struct NetworkMenu: View {
  let network: Network

  @Environment(Navigator.self) private var navigator

  var body: some View {
    Menu {
      Button(L10n.changeSettings) { navigator.sheet = .settings(network.id) }
      Divider()
      if network.kind == .tailscale {
        Button(L10n.logOut) { navigator.sheet = .logOut(network.id) }
          // The daemon cannot log out of a network that does not run.
          .disabled(network.condition == .paused || network.condition == .needsLogin)
        Divider()
      }
      Button(L10n.removeNetwork) { navigator.sheet = .remove(network.id) }
    } label: {
      // As high as text, or else the button is lower than the others.
      Image(systemName: "ellipsis").frame(width: 8, height: 16)
    }
    .menuStyle(.button)
    .menuIndicator(.hidden)
    .buttonStyle(.bordered)
    .buttonBorderShape(.capsule)
    .fixedSize()
    .needsDaemon()
    .accessibilityLabel(Text(L10n.moreActions))
    .help(Text(L10n.moreActions))
  }
}

/// What still works in a network that has lost its servers. That it tries again
/// is in the header.
private struct ServersLost: View {
  let fakeIP: NetworkContent.FakeIP?

  var body: some View {
    Card {
      Text(L10n.networkServersLost)
        .paragraph(.body)
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
      if let fakeIP {
        HStack(spacing: 12) {
          Text(L10n.networkFakeIPMessage(host: fakeIP.host, address: fakeIP.address))
            .paragraph(.body)
            .frame(maxWidth: .infinity, alignment: .leading)
          CopyButton(text: fakeIP.host, title: L10n.copyDomain, hasTitle: true)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 9)
      }
    }
  }
}

/// A button, and below it what exactly went wrong, in English as the daemon
/// says it, for whoever can help.
private struct ActionWithDetail<Action: View>: View {
  let detail: String
  @ViewBuilder let action: Action

  var body: some View {
    VStack(spacing: 14) {
      action
      if !detail.isEmpty {
        DisclosureGroup {
          HStack(alignment: .top, spacing: 8) {
            Text(verbatim: detail)
              .paragraph(.caption)
              .lineLimit(8)
              .textSelection(.enabled)
              .frame(maxWidth: .infinity, alignment: .leading)
            CopyButton(text: detail, title: L10n.copyDetails)
          }
          .padding(10)
          .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
        } label: {
          Text(L10n.problemDetails).line(.body)
        }
        .disclosureGroupStyle(CenteredDisclosure())
        .foregroundStyle(.secondary)
        .frame(width: 360)
      }
    }
  }
}

/// The system's own has its label on the left, which does not go with the
/// centered text above it.
private struct CenteredDisclosure: DisclosureGroupStyle {
  func makeBody(configuration: Configuration) -> some View {
    VStack(spacing: 8) {
      Button {
        configuration.isExpanded.toggle()
      } label: {
        HStack(spacing: 4) {
          configuration.label
          DisclosureChevron(isOpen: configuration.isExpanded)
        }
        .contentShape(.rect)
      }
      .buttonStyle(.plain)
      .accessibilityValue(Text(configuration.isExpanded ? L10n.expanded : L10n.collapsed))
      if configuration.isExpanded { configuration.content }
    }
  }
}
