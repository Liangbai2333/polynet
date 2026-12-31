import PolynetModel
import SwiftUI

/// Everything about one device. Measures its latency while it is shown.
struct DeviceDetails: View {
  let network: Network
  let device: Device
  /// The full name of the device that this one's short name leads to.
  let shortNameOwner: String?
  /// What it was on the page with all devices.
  let shared: Shared?
  let back: () -> Void

  @Environment(AppStore.self) private var store
  @Environment(\.clock) private var clock
  @State private var latency = LatencyMonitor()
  @State private var isOpen = false
  /// Whether it is all there. When a tile opens, what was in the tile gets to its
  /// place first.
  @State private var isThere: Bool

  /// If it opens, it comes out of what is shared.
  init(
    network: Network, device: Device, shortNameOwner: String?, shared: Shared?, opens: Bool, back: @escaping () -> Void
  ) {
    self.network = network
    self.device = device
    self.shortNameOwner = shortNameOwner
    self.shared = shared
    self.back = back
    _isThere = State(initialValue: !opens)
  }

  private var fullName: String { "\(device.name).\(network.name)" }

  var body: some View {
    PageScroll {
      BackButton(title: L10n.sidebarDevices, action: back).padding(.bottom, 12).follows(isThere)
      HStack(spacing: 12) {
        DeviceIcon(symbol: device.symbol, size: 46).opacity(device.isOnline ? 1 : 0.5)
          .scaleEffect(isThere ? 1 : 0.6)
          .place(of: .symbol, shared)
        VStack(alignment: .leading, spacing: 0) {
          DeviceName(name: device.name, network: network.name).line(.pageTitle).truncationMode(.middle)
            // As large as it was in the tile.
            .scaleEffect(isThere ? 1 : 13 / 22, anchor: .leading)
            .place(of: .name, shared)
          subtitle.line(.body).foregroundStyle(.secondary).follows(isThere)
        }
      }
      .accessibilityElement(children: .combine)
      .accessibilityAddTraits(.isHeader)
      .padding(.bottom, 16)
      if device.isOnline {
        LatencyCard(device: device, latency: latency, traffic: traffic)
          .follows(isThere)
          .background { RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.card).place(of: .card, shared) }
        if device.isRelayed {
          Text(device.relayNote(in: network.kind)).paragraph(.caption).foregroundStyle(.secondary)
            .padding(.horizontal, 14)
            .padding(.top, 8)
            .follows(isThere)
            .transition(.opacity)
        }
        Spacer().frame(height: 14)
      }
      VStack(alignment: .leading, spacing: 0) { access }.follows(isThere)
    }
    .animated(Motion.short, value: device.path)
    .animated(Motion.short, value: device.isOnline)
    .animated(Motion.short, value: isOpen)
    .animated(Motion.short, value: traffic == nil)
    .animated(Motion.long, value: isThere)
    .onAppear { isThere = true }
    .task(id: device.isOnline) { if device.isOnline { await measure() } }
  }

  @ViewBuilder private var access: some View {
    Card {
      CopyRow(
        Text(L10n.deviceName), detail: Text(device.shortNameText(owner: shortNameOwner)), value: fullName,
        copy: L10n.copyName)
      ForEach(device.localAddresses, id: \.self) { address in
        CopyRow(Text(isMapped ? L10n.addressOnThisMac : L10n.deviceAddress), value: address, copy: L10n.copyAddress)
      }
      if device.localAddresses.isEmpty { addressesInNetwork }
    }
    if hasMore {
      Button {
        isOpen.toggle()
      } label: {
        HStack(spacing: 5) {
          Text(L10n.deviceDetails).line(.body)
          DisclosureChevron(isOpen: isOpen)
        }
        .foregroundStyle(.secondary)
        .contentShape(.rect.inset(by: -4))
      }
      .buttonStyle(.plain)
      .accessibilityValue(Text(isOpen ? L10n.expanded : L10n.collapsed))
      .padding(.init(top: 12, leading: 14, bottom: 8, trailing: 14))
      if isOpen { more.transition(.opacity.combined(with: .offset(y: -6))) }
    }
  }

  private func measure() async {
    let (daemon, clock, network, device) = (store.daemon, clock, network.id, device.id)
    await latency.run(clock: clock) { try await daemon.ping(device: device, network: network) }
  }

  private var subtitle: Text {
    var parts = [Text(verbatim: network.kind.name)]
    if !device.systemName.isEmpty { parts.append(Text(verbatim: device.systemName)) }
    if !device.isOnline { parts.append(Text(L10n.deviceOffline)) }
    return parts.dropFirst().reduce(parts[0]) { Text("\($0) · \($1)") }
  }

  /// Nil as long as nothing went to or came from it.
  private var traffic: (total: Bytes, speed: Speed)? {
    guard let total = store.traffic.latest?.networks[network.id]?.devices[device.id], total != Bytes() else { return nil }
    return (total, store.traffic.speed(network: network.id, device: device.id))
  }

  // MARK: What is only of use when something does not work

  private var endpoint: String? { device.isOnline && device.path == .direct && !device.endpoint.isEmpty ? device.endpoint : nil }
  private var isMapped: Bool { !device.unusableAddresses.isEmpty }
  private var hasMore: Bool {
    endpoint != nil || isMapped && !device.localAddresses.isEmpty || !device.routes.isEmpty
  }

  private var more: some View {
    Card {
      if let endpoint { CopyRow(Text(L10n.deviceEndpoint), value: endpoint, copy: L10n.copyAddress) }
      if !device.localAddresses.isEmpty { addressesInNetwork }
      if !device.routes.isEmpty { RoutesRow(network: network, device: device) }
    }
  }

  /// Those that do not lead to the device from this Mac.
  private var addressesInNetwork: some View {
    ForEach(device.unusableAddresses, id: \.self) { address in
      InfoRow(
        Text(L10n.deviceAddressInNetwork(network: network.name)),
        detail: Text(device.localAddresses.isEmpty ? L10n.unreachableFromThisMac : L10n.deviceAddressLeadsElsewhere)
      ) { Text(verbatim: address) }
    }
  }
}

/// How far away the device is, how it is reached and what it is used for.
private struct LatencyCard: View {
  let device: Device
  let latency: LatencyMonitor
  let traffic: (total: Bytes, speed: Speed)?

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      HStack(alignment: .top, spacing: 12) {
        VStack(alignment: .leading, spacing: 0) {
          HStack(alignment: .firstTextBaseline, spacing: 4) {
            RollingNumber(
              text: current?.latencyNumber ?? "–", value: current.map { $0 / .milliseconds(1) } ?? 0, size: 34)
            if current != nil {
              Text(verbatim: "ms").font(.system(size: 15, weight: .medium, design: .rounded)).foregroundStyle(.secondary)
            }
          }
          .frame(height: 40)
          Text(explanation).line(.caption).foregroundStyle(.secondary)
        }
        .accessibilityElement(children: .combine)
        Spacer(minLength: 0)
        way
      }
      .padding(.init(top: 12, leading: 14, bottom: 6, trailing: 14))
      LatencyChart(samples: latency.samples).frame(height: 60)
      if let traffic {
        Rectangle().fill(Color.divider).frame(height: 1)
        HStack(spacing: 0) {
          figure(L10n.deviceDownload, traffic.speed.received, "/s")
          line
          figure(L10n.deviceUpload, traffic.speed.sent, "/s")
          line
          figure(L10n.deviceReceived, Double(traffic.total.received))
          line
          figure(L10n.deviceSent, Double(traffic.total.sent))
        }
        .fixedSize(horizontal: false, vertical: true)
      }
    }
    .clipShape(.rect(cornerRadius: 10, style: .continuous))
  }

  private var current: Duration? { latency.samples.last?.result.latency }

  private var explanation: LocalizedStringResource {
    switch latency.samples.last?.result {
    case .latency: L10n.deviceLatencyLastMinute
    case .noAnswer: L10n.deviceLatencyNoAnswer
    case .failed: L10n.deviceLatencyFailed
    case nil: L10n.deviceLatencyMeasuring
    }
  }

  private var way: some View {
    HStack(spacing: 5) {
      switch device.path {
      case .direct: Image(systemName: "arrow.left.and.right")
      case .relayed: Image(systemName: "point.topleft.down.to.point.bottomright.curvepath")
      case .unknown: EmptyView()
      }
      Text(device.pathText).line(.emphasized).truncationMode(.middle)
    }
    .imageScale(.small)
    .font(TextRole.caption.font.weight(.semibold))
    .padding(.horizontal, 10)
    .frame(height: 24)
    .background(device.isRelayed ? Color.honey.opacity(0.45) : Color.selection, in: .capsule)
    .accessibilityElement(children: .ignore)
    .accessibilityLabel(Text(description))
  }

  /// The same in one sentence.
  private var description: LocalizedStringResource {
    switch device.path {
    case .direct: L10n.devicePathDirect(device: device.name)
    case .relayed(let relay):
      relay?.name.map { L10n.devicePathRelayedVia(device: device.name, relay: $0) }
        ?? L10n.devicePathRelayed(device: device.name)
    case .unknown: L10n.devicePathConnecting(device: device.name)
    }
  }

  private var line: some View { Rectangle().fill(Color.divider).frame(width: 1) }

  private func figure(_ title: LocalizedStringResource, _ bytes: Double, _ unit: String = "") -> some View {
    VStack(alignment: .leading, spacing: 2) {
      // They change every second, and to roll takes much of the processor.
      Text(verbatim: ByteCount.text(bytes) + unit)
        .font(.system(size: 15, weight: .semibold, design: .rounded)).monospacedDigit().lineLimit(1)
      Text(title).line(.caption).foregroundStyle(.secondary)
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(.leading, 14)
    .padding(.vertical, 10)
    .accessibilityElement(children: .combine)
  }
}

/// The LANs behind a device.
private struct RoutesRow: View {
  let network: Network
  let device: Device

  var body: some View {
    HStack(alignment: .top, spacing: 12) {
      Text(L10n.deviceRoutes).line(.body)
      Spacer(minLength: 0)
      VStack(alignment: .trailing, spacing: 2) {
        ForEach(device.routes, id: \.self) { route in
          Text(verbatim: route).line(.body)
          if let mapping = network.mappings.first(where: { $0.remote == route }) {
            Text(mapping.local.map { L10n.deviceRouteMapped(range: $0) } ?? L10n.unreachableFromThisMac).line(.caption)
          }
        }
      }
      .foregroundStyle(.secondary)
    }
    .padding(.horizontal, 14)
    .padding(.vertical, 8)
    .accessibilityElement(children: .combine)
  }
}

/// A row in a card that explains something in a few lines.
struct NoteRow: View {
  let title: Text
  let note: Text

  var body: some View {
    VStack(alignment: .leading, spacing: 1) {
      title.line(.body)
      note.paragraph(.caption).foregroundStyle(.secondary)
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(.horizontal, 14)
    .padding(.vertical, 8)
    .accessibilityElement(children: .combine)
  }
}
