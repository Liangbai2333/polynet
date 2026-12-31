import PolynetModel
import SwiftUI

/// All networks together.
struct OverviewPage: View {
  /// While the daemon is being updated, what it said last.
  let status: DaemonStatus
  var isUpdating = false

  @Environment(Navigator.self) private var navigator

  var body: some View {
    PageScroll {
      OverviewHeader(status: status, isUpdating: isUpdating).padding(.bottom, 16)
      LazyVGrid(
        columns: Array(
          repeating: GridItem(.flexible(), spacing: 10), count: Self.columns(for: status.networks.count)),
        spacing: 10
      ) {
        ForEach(status.networks) { network in
          Button {
            navigator.page = .network(network.id)
          } label: {
            NetworkCard(network: network.reconnecting(isUpdating || status.isOffline))
          }
          .buttonStyle(RowButtonStyle.card)
          .transition(.opacity.combined(with: .scale(scale: 0.96)))
        }
      }
      // The blocks of this page are a little closer together than elsewhere.
      TrafficSection(networks: status.networks.map(\.id), height: 120).padding(.top, -4)
      let attention = status.isOffline ? [] : status.attention
      if !attention.isEmpty {
        SectionHeader(L10n.attentionTitle, space: 14).transition(.opacity)
        Card {
          ForEach(attention, id: \.self) { item in
            Button {
              navigator.page = status.page(for: item)
            } label: {
              AttentionRow(attention: item)
            }
            .buttonStyle(RowButtonStyle())
          }
        }
        .transition(.opacity)
      }
    }
    .animated(Motion.long, value: status.networks.map(\.id))
    .animated(Motion.short, value: status.isOffline ? [] : status.attention)
  }

  /// Rows without gaps as long as there are few networks.
  nonisolated static func columns(for networks: Int) -> Int {
    switch networks {
    case ...3: max(networks, 1)
    case 4: 2
    default: 3
    }
  }
}

extension DaemonStatus {
  /// Where to read more about it.
  func page(for attention: Attention) -> Page {
    switch attention {
    case .relayed(let name):
      for network in networks {
        for device in network.devices where "\(device.name).\(network.name)" == name {
          return .devices(.device(DeviceKey(network: network.id, device: device.id)))
        }
      }
      return .devices(nil)
    case .sameName(let name, _, let second):
      // The one that the name alone does not lead to.
      let device = networks.first { $0.name == second }?.devices.first { $0.name == name }
      return .devices(device.map { .device(DeviceKey(network: second, device: $0.id)) })
    case .duplicateRange(_, _, let network, _), .rangeOfThisLAN(_, let network, _),
      .duplicateAddresses(_, _, let network, _), .addressesInThisLAN(_, let network, _):
      return .network(network)
    }
  }
}

/// Reads the traffic itself, so that the rest of the page is not computed again
/// every second.
private struct OverviewHeader: View {
  let status: DaemonStatus
  let isUpdating: Bool

  @Environment(AppStore.self) private var store

  var body: some View {
    let headline = Headline(status, isUpdating: isUpdating)
    PageHeader(
      Text(headline.title.text), subtitle: subtitle(headline), topics: [headline.title.topic, headline.detail.topic]
    ) {
      LiveIcon(networks: headline.dots)
    }
    .animated(Motion.long, value: headline.dots)
  }

  private func subtitle(_ headline: Headline) -> Text {
    let detail = Text(headline.detail.text)
    guard headline.connected > 0, store.traffic.latest != nil else { return detail }
    return Text("\(detail) · \(Text(store.traffic.totalSpeed.text))")
  }
}

private struct NetworkCard: View {
  let network: Network

  private var state: LocalizedStringResource {
    switch network.condition {
    case .connected where network.offlineCount == 0: L10n.devicesOnline(online: network.onlineCount)
    case .connected: L10n.devicesOnlineOffline(online: network.onlineCount, offline: network.offlineCount)
    case .cannotConnect: L10n.cardCannotConnect
    case .needsLogin where network.isLoginExpired: L10n.loginExpired
    default: network.condition.text
    }
  }

  /// This Mac's address is only of use in a network that is connected, or will
  /// be in a moment.
  private var address: String? {
    switch network.condition {
    case .connected, .connecting: network.addresses.first
    // It has only lost its servers if it was connected.
    case .cannotConnect: network.state == .connected ? network.addresses.first : nil
    case .paused, .needsLogin, .needsApproval, .failed: nil
    }
  }

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      HStack(spacing: 3) {
        StatusDot(network: network).padding(.leading, -4)
        Text(verbatim: network.name).line(.headline)
        Spacer(minLength: 4)
        Text(verbatim: network.kind.name).line(.caption).foregroundStyle(.secondary).layoutPriority(1)
      }
      .padding(.bottom, 3)
      Text(state).line(.body).swaps(network.condition)
      // Keeps its place, so that all cards are equally high.
      Text(address.map { L10n.networkThisMac(address: $0) } ?? "")
        .line(.caption).monospacedDigit().truncationMode(.middle).foregroundStyle(.secondary)
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(.horizontal, 14)
    .padding(.vertical, 12)
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
    .accessibilityElement(children: .combine)
  }
}

/// Like an InfoRow, but it takes several lines if the names are long: without
/// its end a sentence says nothing.
private struct AttentionRow: View {
  let attention: Attention

  var body: some View {
    HStack(alignment: .firstTextBaseline, spacing: 12) {
      Text(title).paragraph(.body)
      Spacer(minLength: 0)
      Text(detail).paragraph(.body).foregroundStyle(.secondary).multilineTextAlignment(.trailing)
    }
    .padding(.horizontal, 14)
    .padding(.vertical, 7)
    .frame(minHeight: 34)
    .accessibilityElement(children: .combine)
  }

  private var title: LocalizedStringResource {
    switch attention {
    case .relayed(let device): L10n.attentionRelayed(device: device)
    case .sameName(let name, let first, let second):
      L10n.attentionSameName(first: first, second: second, name: name)
    case .duplicateRange(let range, let first, let second, _):
      L10n.attentionDuplicateRange(first: first, second: second, range: range)
    case .rangeOfThisLAN(let range, let network, _):
      L10n.attentionRangeOfThisLAN(network: network, range: range)
    case .duplicateAddresses(let count, let first, let second, _):
      L10n.attentionDuplicateAddresses(first: first, second: second, count: count)
    case .addressesInThisLAN(let count, let network, _):
      L10n.attentionAddressesInThisLAN(count: count, network: network)
    }
  }

  private var detail: LocalizedStringResource {
    switch attention {
    case .relayed: L10n.attentionRelayedDetail
    case .sameName(let name, let first, _):
      L10n.attentionSameNameDetail(name: name, device: "\(name).\(first)")
    case .duplicateRange(_, _, let network, let local?), .rangeOfThisLAN(_, let network, let local?):
      L10n.attentionDuplicateRangeMapped(range: local, network: network)
    case .duplicateRange(_, _, let network, nil), .rangeOfThisLAN(_, let network, nil):
      L10n.attentionRangeUnreachable(network: network)
    case .duplicateAddresses(_, _, _, let unreachable), .addressesInThisLAN(_, _, let unreachable):
      unreachable == 0 ? L10n.attentionAddressesMapped : L10n.attentionAddressesUnreachable(count: unreachable)
    }
  }
}
