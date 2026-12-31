import PolynetModel
import SwiftUI

/// What the page of a connected network shows.
struct NetworkDetails: View {
  let network: Network

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      Card {
        ThisMacRow(network: network)
        if let magicDNS = network.magicDNS {
          InfoRow(Text(verbatim: "MagicDNS")) {
            if magicDNS.isEnabled { Text(verbatim: magicDNS.suffix) } else { Text(L10n.networkMagicDNSOff) }
          }
          .accessibilityElement(children: .combine)
        }
        InboundRow(network: network)
      }
      TrafficSection(networks: [network.id], height: 92)
      SectionHeader(L10n.networkDevices)
      DeviceTable(network: network)
      let lans = network.sharedLANs
      if !lans.isEmpty {
        SectionHeader(L10n.networkLANs)
        Card {
          ForEach(lans) { LANRow(lan: $0, network: network.name) }
        }
      }
    }
  }
}

/// The name and the address of this Mac in the network.
private struct ThisMacRow: View {
  let network: Network

  private var name: String { "\(network.hostName).\(network.name)" }

  var body: some View {
    HStack(spacing: 16) {
      VStack(alignment: .leading, spacing: 2) {
        Text(L10n.thisMac).line(.body)
        HStack(spacing: 4) {
          Text(verbatim: name).line(.caption).truncationMode(.middle).foregroundStyle(.secondary)
          CopyButton(text: name, title: L10n.copyName)
        }
        // The button is a little higher than the line.
        .frame(height: TextRole.caption.lineHeight)
      }
      Spacer(minLength: 0)
      if let address = network.addresses.first {
        HStack(spacing: 4) {
          CopyButton(text: address, title: L10n.copyAddress)
          Text(verbatim: address).line(.body).monospacedDigit().foregroundStyle(.secondary)
        }
        .layoutPriority(1)
      }
    }
    .padding(.horizontal, 14)
    .padding(.vertical, 9)
  }
}

/// Whether the network's devices may connect to this Mac.
private struct InboundRow: View {
  let network: Network

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  /// What the user chose, until the daemon says the same.
  @State private var wanted: Bool?

  private var isOn: Bool { wanted ?? network.allowsInbound }

  var body: some View {
    InfoRow(Text(L10n.networkInbound), detail: explanation) {
      Toggle(isOn: Binding(get: { isOn }, set: set)) { Text(L10n.networkInbound) }
        .labelsHidden()
        .toggleStyle(.switch)
        .disabled(wanted != nil)
        .accessibilityHint(explanation)
    }
    .contentTransition(.opacity)
    .animated(Motion.short, value: isOn)
    .onChange(of: network.allowsInbound) { wanted = nil }
  }

  private var explanation: Text {
    switch network.kind {
    case .tailscale: Text(L10n.networkInboundTailscale)
    case .easyTier:
      // Nothing else keeps anyone out, so this is not only a side note.
      isOn ? Text(L10n.networkInboundEasyTierOn).foregroundStyle(Color.primary) : Text(L10n.networkInboundEasyTierOff)
    }
  }

  private func set(_ on: Bool) {
    wanted = on
    let (daemon, name) = (store.daemon, network.name)
    Task {
      await navigator.perform {
        try await daemon.setInbound(on, network: name)
        // The new status comes a moment after the answer.
        try? await Task.sleep(for: .seconds(1))
      }
      wanted = nil
    }
  }
}

/// The devices as rows of a card. Unlike in a Card, only those that can be seen
/// are there: a network can have hundreds.
private struct DeviceTable: View {
  let network: Network

  @Environment(Navigator.self) private var navigator
  /// Whether the devices that are offline are there too.
  @State private var isOpen = false

  var body: some View {
    let online = network.devices.filter(\.isOnline)
    let offline = network.devices.filter { !$0.isOnline }
    LazyVStack(spacing: 0) {
      if network.devices.isEmpty {
        Text(L10n.networkNoDevices).line(.body).foregroundStyle(.secondary)
          .frame(maxWidth: .infinity, alignment: .leading)
          .padding(.horizontal, 14)
          .frame(height: 36)
      }
      ForEach(online) { device in
        if device.id != online.first?.id { divider }
        row(device)
      }
      if !offline.isEmpty {
        if !online.isEmpty { divider }
        Button {
          isOpen.toggle()
        } label: {
          HStack(spacing: 6) {
            Text(L10n.deviceOffline)
            Spacer(minLength: 0)
            Text(offline.count, format: .number)
            DisclosureChevron(isOpen: isOpen)
          }
          .line(.body)
          .foregroundStyle(.secondary)
          .padding(.horizontal, 14)
          .frame(height: 36)
        }
        .buttonStyle(RowButtonStyle())
        .accessibilityValue(Text(isOpen ? L10n.expanded : L10n.collapsed))
        if isOpen {
          ForEach(offline) { device in
            divider.transition(.opacity)
            row(device).transition(.opacity.combined(with: .offset(y: -8)))
          }
        }
      }
    }
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
    .animated(Motion.short, value: isOpen)
  }

  private var divider: some View { Rectangle().fill(Color.divider).frame(height: 1).padding(.horizontal, 14) }

  private func row(_ device: Device) -> some View {
    Button {
      navigator.page = .devices(.device(DeviceKey(network: network.id, device: device.id)))
    } label: {
      DeviceRow(device: device, name: device.usableName(in: network.name))
    }
    .buttonStyle(RowButtonStyle())
  }
}

private struct DeviceRow: View {
  let device: Device
  let name: String

  var body: some View {
    HStack(spacing: 0) {
      Text(verbatim: name).line(.body).truncationMode(.middle)
        .foregroundStyle(device.isOnline ? .primary : .tertiary)
      Spacer(minLength: 12)
      // What leads to the device from this Mac.
      Text(verbatim: device.localAddresses.first ?? device.addresses.first ?? "")
        .line(.body)
        .monospacedDigit()
        .layoutPriority(1)
    }
    .foregroundStyle(device.isOnline ? .secondary : .tertiary)
    .padding(.horizontal, 14)
    .frame(height: 36)
    .accessibilityElement(children: .combine)
  }
}

private struct LANRow: View {
  let lan: SharedLAN
  let network: String

  var body: some View {
    HStack(spacing: 12) {
      VStack(alignment: .leading, spacing: 2) {
        Text(verbatim: lan.range).line(.body).monospacedDigit()
        ForEach(lan.overlaps, id: \.self) { overlap in
          Text(overlap.text).paragraph(.caption).monospacedDigit().foregroundStyle(.secondary)
        }
      }
      Spacer(minLength: 0)
      Text(through).line(.body).truncationMode(.middle).foregroundStyle(.secondary)
    }
    .foregroundStyle(lan.isOnline ? .primary : .tertiary)
    .padding(.horizontal, 14)
    .padding(.vertical, lan.overlaps.isEmpty ? 8 : 9)
    .accessibilityElement(children: .combine)
  }

  private var through: LocalizedStringResource {
    let first = "\(lan.devices[0]).\(network)"
    if !lan.isOnline { return L10n.lanDeviceOffline(device: first) }
    return lan.devices.count == 1
      ? L10n.lanThrough(device: first) : L10n.lanThroughSeveral(device: first, others: lan.devices.count - 1)
  }
}

extension SharedLAN.Overlap {
  fileprivate var text: LocalizedStringResource {
    switch (part, network, local) {
    case (nil, let network?, let local?): L10n.lanDuplicate(network: network, range: local)
    case (let part?, let network?, let local?): L10n.lanPartDuplicate(part: part, network: network, range: local)
    case (nil, nil, let local?): L10n.lanOfThisMac(range: local)
    case (let part?, nil, let local?): L10n.lanPartOfThisMac(part: part, range: local)
    case (nil, let network?, nil): L10n.lanDuplicateUnreachable(network: network)
    case (let part?, let network?, nil): L10n.lanPartDuplicateUnreachable(part: part, network: network)
    case (nil, nil, nil): L10n.lanOfThisMacUnreachable
    case (let part?, nil, nil): L10n.lanPartOfThisMacUnreachable(part: part)
    }
  }
}
