import PolynetModel
import SwiftUI

/// Every device as a tile, by network, or those that a search found. Above them
/// are the devices that are in use.
struct AllDevices: View {
  let status: DaemonStatus
  let search: DeviceSearch
  let answer: AddressLookUp.Answer?
  let scrolled: Scrolled
  @Binding var typed: String
  @Binding var open: Set<Network.ID>
  /// The device that the user comes back from.
  let returning: Shared?
  let show: (Shared) -> Void

  @Environment(AppStore.self) private var store
  @State private var position = ScrollPosition()
  /// Whether it is all there. The tile of the device that the user comes back
  /// from is first.
  @State private var isThere = false
  /// Where the arrow keys went in the results of the search.
  @State private var picked: DeviceItem?

  private var isSearching: Bool { !search.text.isEmpty }

  var body: some View {
    let listing =
      isSearching
      ? DeviceListing(status, search: search, destinations: answer?.destinations ?? []) : DeviceListing(status)
    let selected = isSearching ? listing.selected(picked) : nil
    let inUse = status.inUse(store.traffic)
    VStack(spacing: 0) {
      PageHeader(Text(L10n.sidebarDevices), subtitle: subtitle) {
      } actions: {
        SearchField(prompt: L10n.deviceSearchPrompt, text: $typed) { offset in
          if isSearching { picked = listing.item(offset, after: selected) }
        } submit: {
          if let selected { show(Shared(item: selected)) }
        }
        // It draws a bit beyond its edges.
        .frame(width: 188, height: 24)
        .padding(.horizontal, 1)
      }
      .padding(.init(top: 18, leading: 20, bottom: 12, trailing: 20))
      .follows(isThere)
      if listing.groups.isEmpty {
        nothing.frame(maxWidth: .infinity, maxHeight: .infinity).follows(isThere)
      } else {
        ScrollViewReader { scroll in
          ScrollView {
            LazyVStack(alignment: .leading, spacing: 18) {
              if !isSearching { DevicesInUse(devices: inUse, show: show) }
              ForEach(listing.groups) { group in
                DeviceGroup(
                  group: group, isSearching: isSearching, isOpen: open.contains(group.network), selected: selected,
                  show: show
                ) {
                  if open.remove(group.network) == nil { open.insert(group.network) }
                }
              }
            }
            .padding(.init(top: 6, leading: 20, bottom: 18, trailing: 20))
            .animated(Motion.short, value: open)
            .animated(Motion.long, value: isSearching ? [] : inUse.map(\.key))
          }
          .scrollBounceBehavior(.basedOnSize)
          .scrollPosition($position)
          .onScrollGeometryChange(for: CGFloat.self, of: { $0.contentOffset.y }) { _, offset in scrolled.offset = offset }
          .onAppear { if scrolled.offset > 0 { position.scrollTo(y: scrolled.offset) } }
          .onChange(of: selected) { if let selected { scroll.scrollTo(selected) } }
        }
      }
    }
    .onChange(of: typed) { picked = nil }
    .environment(\.returning, isThere ? nil : .some(returning))
    .onAppear { isThere = true }
  }

  private var subtitle: Text {
    let networks = status.networksWithDevices
    return networks.isEmpty ? Text(verbatim: "") : Text(L10n.devicesOnline(online: networks.reduce(0) { $0 + $1.onlineCount }))
  }

  @ViewBuilder private var nothing: some View {
    if !isSearching {
      NoDevices(status: status)
    } else if search.canBeResolved, answer == nil {
      Waiting()
    } else if case .failed(let error) = answer {
      EmptyState(Text(L10n.searchFailedTitle), message: Text(plain: error.lookUpText))
    } else {
      EmptyState(Text(L10n.searchNothingTitle), message: Text(L10n.searchNothingMessage))
    }
  }
}

extension EnvironmentValues {
  /// While the page appears: the device that the user comes back from, if they
  /// do. Nil afterwards.
  @Entry fileprivate var returning: Shared??
}

extension View {
  /// Comes a moment later, unless it is what the user comes back from.
  fileprivate func followsReturn(_ shared: Shared? = nil) -> some View { modifier(FollowsReturn(shared: shared)) }
}

private struct FollowsReturn: ViewModifier {
  let shared: Shared?

  @Environment(\.returning) private var returning

  func body(content: Content) -> some View {
    content.follows(returning == nil || shared != nil && returning == .some(shared))
  }
}

/// A network with its devices.
private struct DeviceGroup: View {
  let group: DeviceListing.Group
  let isSearching: Bool
  let isOpen: Bool
  let selected: DeviceItem?
  let show: (Shared) -> Void
  let toggle: () -> Void

  @Environment(\.accessibilityReduceMotion) private var reduceMotion

  var body: some View {
    VStack(alignment: .leading, spacing: 8) {
      HStack(spacing: 6) {
        Text(verbatim: group.network).line(.headline)
        Text(verbatim: group.kind.name).line(.body).foregroundStyle(.secondary).layoutPriority(1)
        Spacer(minLength: 12)
        if !group.offline.isEmpty {
          Button(action: toggle) {
            HStack(spacing: 5) {
              Text(L10n.devicesOffline(count: group.offline.count)).line(.caption)
              DisclosureChevron(isOpen: isOpen)
            }
            .foregroundStyle(.secondary)
            .contentShape(.rect.inset(by: -6))
          }
          .buttonStyle(.plain)
          .accessibilityValue(Text(isOpen ? L10n.expanded : L10n.collapsed))
          .layoutPriority(1)
        }
      }
      .accessibilityElement(children: .contain)
      .followsReturn()
      let devices = group.devices + (isOpen ? group.offline : [])
      if !devices.isEmpty || !group.addresses.isEmpty {
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 170), spacing: 8)], spacing: 8) {
          ForEach(devices) { device in
            let item = DeviceItem.device(DeviceKey(network: group.network, device: device.id))
            DeviceTile(
              shared: Shared(item: item), symbol: device.symbol, title: device.usableName(in: group.network),
              isSelected: item == selected, show: show)
            .opacity(device.isOnline ? 1 : 0.5)
            .accessibilityValue(device.isOnline ? Text(verbatim: "") : Text(L10n.deviceOffline))
            .help(Text(verbatim: "\(device.name).\(group.network)"))
            .transition(appear(device))
            .id(item)
          }
          ForEach(group.addresses, id: \.address) { destination in
            let item = DeviceItem.address(network: group.network, destination.address)
            DeviceTile(
              shared: Shared(item: item), symbol: "network", title: destination.address,
              detail: destination.device.isEmpty ? nil : Text(L10n.destinationVia(device: destination.device)),
              isSelected: item == selected, show: show
            )
            .id(item)
          }
        }
      }
    }
  }

  /// Those that are offline come one after the other, but nobody waits for the
  /// last of many.
  private func appear(_ device: Device) -> AnyTransition {
    guard let index = group.offline.firstIndex(where: { $0.id == device.id }), !reduceMotion else { return .opacity }
    return .asymmetric(
      insertion: .opacity.combined(with: .offset(y: 12)).animation(
        .smooth(duration: 0.32).delay(Double(min(index, 8)) * 0.03)),
      removal: .opacity.animation(.easeOut(duration: 0.12)))
  }
}

private struct DeviceTile: View {
  let shared: Shared
  let symbol: String
  let title: String
  var detail: Text?
  let isSelected: Bool
  let show: (Shared) -> Void

  var body: some View {
    Button {
      show(shared)
    } label: {
      HStack(spacing: 8) {
        Image(systemName: symbol).font(.system(size: 13)).foregroundStyle(.secondary).frame(width: 20)
          .place(of: .symbol, shared)
          .accessibilityHidden(true)
        // The end of a long name is what tells the devices apart.
        Text(verbatim: title).line(.body).truncationMode(.middle)
          .place(of: .name, shared)
        Spacer(minLength: 0)
        detail?.line(.caption).truncationMode(.middle).foregroundStyle(.secondary)
      }
      .padding(.horizontal, 10)
      .frame(height: 38)
      .background { RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.card).place(of: .card, shared) }
      .background(isSelected ? Color.selection : .clear, in: .rect(cornerRadius: 10, style: .continuous))
    }
    .buttonStyle(RowButtonStyle.card)
    .followsReturn(shared)
    .accessibilityAddTraits(isSelected ? .isSelected : [])
  }
}

/// The devices that this Mac exchanges something with now. They are in their
/// networks too, so that nothing changes its place there.
private struct DevicesInUse: View {
  let devices: [(key: DeviceKey, network: Network, device: Device)]
  let show: (Shared) -> Void

  var body: some View {
    if !devices.isEmpty {
      VStack(alignment: .leading, spacing: 8) {
        Text(L10n.devicesInUse).line(.headline).accessibilityAddTraits(.isHeader).followsReturn()
        LazyVGrid(columns: [GridItem(.adaptive(minimum: 260), spacing: 8)], spacing: 8) {
          ForEach(devices, id: \.key) { key, network, device in
            let shared = Shared(item: .device(key), isInUse: true)
            Button {
              show(shared)
            } label: {
              DeviceCard(network: network, device: device, shared: shared)
            }
            .buttonStyle(RowButtonStyle.card)
            .followsReturn(shared)
            .transition(.opacity.combined(with: .scale(scale: 0.96)))
          }
        }
      }
      .transition(.opacity)
    }
  }
}

private struct DeviceCard: View {
  let network: Network
  let device: Device
  let shared: Shared

  @Environment(AppStore.self) private var store
  @Environment(\.clock) private var clock
  @State private var latency = LatencyMonitor()

  var body: some View {
    HStack(spacing: 10) {
      DeviceIcon(symbol: device.symbol, size: 34).place(of: .symbol, shared)
      VStack(alignment: .leading, spacing: 0) {
        DeviceName(name: device.name, network: network.name).line(.emphasized).truncationMode(.middle)
          .place(of: .name, shared)
        HStack(spacing: 8) {
          way.line(.caption).truncationMode(.middle)
          Spacer(minLength: 0)
          speed
        }
        .foregroundStyle(.secondary)
      }
    }
    .padding(10)
    .background { RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.card).place(of: .card, shared) }
    .accessibilityElement(children: .combine)
    .task {
      let (daemon, clock, network, device) = (store.daemon, clock, network.id, device.id)
      await latency.run(clock: clock) { try await daemon.ping(device: device, network: network) }
    }
  }

  private var way: Text {
    let path = Text(device.pathText)
    guard let latency = latency.samples.last?.result.latency else { return path }
    return Text("\(path) · \(Text(verbatim: latency.latencyText))")
  }

  /// Only of the direction in which there is more.
  @ViewBuilder private var speed: some View {
    let speed = store.traffic.speed(network: network.id, device: device.id)
    let more = max(speed.received, speed.sent)
    if more > 0 {
      Text(verbatim: "\(speed.received >= speed.sent ? "↓" : "↑") \(ByteCount.text(more))/s")
        .line(.caption).monospacedDigit().layoutPriority(1)
        .accessibilityLabel(Text(speed.text))
    }
  }
}

private struct NoDevices: View {
  let status: DaemonStatus

  var body: some View {
    if status.isOffline {
      EmptyState(Text(L10n.offlineTitle), message: Text(L10n.offlineMessage))
    } else if status.networks.allSatisfy(\.isPaused) {
      EmptyState(Text(L10n.devicesPausedTitle), message: Text(L10n.devicesPausedMessage))
    } else if status.networks.contains(where: { $0.state == .connected }) {
      EmptyState(Text(L10n.devicesNoneTitle), message: Text(L10n.devicesNoneMessage))
    } else {
      EmptyState(Text(L10n.devicesNotConnectedTitle), message: Text(L10n.devicesNotConnectedMessage))
    }
  }
}

/// While the daemon has not answered. That rarely takes long enough to be seen.
private struct Waiting: View {
  @State private var isLate = false

  var body: some View {
    ProgressView().controlSize(.small).opacity(isLate ? 1 : 0).task {
      try? await Task.sleep(for: .seconds(1))
      isLate = true
    }
  }
}
