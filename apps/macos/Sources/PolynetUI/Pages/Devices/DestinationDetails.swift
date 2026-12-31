import PolynetModel
import SwiftUI

/// Where an address leads that is not a device's own: usually into the LAN
/// behind one.
struct DestinationDetails: View {
  let destination: Destination
  let network: Network
  /// The domain name that was looked up. Nil if it was the address itself.
  let domain: String?
  /// Where the same address leads in other networks.
  let others: [Destination]
  /// For the devices that the others go through.
  let networks: [Network]
  let back: () -> Void

  private var device: Device? { network.devices.first { $0.name == destination.device } }
  private var isThisMac: Bool { network.addresses.contains(destination.address) }

  var body: some View {
    PageScroll {
      BackButton(title: L10n.sidebarDevices, action: back).padding(.bottom, 12)
      PageHeader(Text(verbatim: destination.address), subtitle: subtitle) {
      } actions: {
        if !destination.localAddress.isEmpty {
          CopyButton(text: destination.localAddress, title: L10n.copyAddress, hasTitle: true).fixedSize()
        }
      }
      .truncationMode(.middle)
      .padding(.bottom, 16)
      if let device {
        let name = "\(device.name).\(network.name)"
        PathDiagram(
          device: Text(verbatim: name), end: Text(verbatim: destination.address),
          isOpen: device.isOnline && !destination.localAddress.isEmpty,
          description: L10n.destinationPathDescription(device: name, address: destination.address))
      }
      SectionHeader(L10n.destinationPath, space: device == nil ? 0 : 10)
      Card {
        if let domain { row(L10n.destinationDomain, domain) }
        row(L10n.destinationNetwork, network.name)
        if let device {
          row(L10n.destinationDevice, "\(device.name).\(network.name)")
          if let route = device.route(to: destination.address) { row(L10n.destinationRange, route) }
        }
        localAddress
        if device == nil, !isThisMac {
          NoteRow(title: Text(L10n.destinationOutside(network: network.name)), note: Text(L10n.destinationOutsideNote))
        }
      }
      if !others.isEmpty {
        SectionHeader(L10n.destinationOthers, space: 10)
        Card { ForEach(others, id: \.network) { other($0) } }
      }
    }
  }

  private var subtitle: Text {
    let place = Text(verbatim: "\(network.name) · \(network.kind.name)")
    if let device {
      let name = "\(device.name).\(network.name)"
      let way = device.isOnline ? L10n.destinationThrough(device: name) : L10n.destinationDeviceOffline(device: name)
      return Text("\(place) · \(Text(way))")
    }
    return isThisMac ? Text("\(place) · \(Text(L10n.thisMac))") : place
  }

  @ViewBuilder private var localAddress: some View {
    let title = Text(L10n.addressOnThisMac)
    if destination.localAddress.isEmpty {
      InfoRow(title) { Text(L10n.unreachableFromThisMac) }
    } else {
      CopyRow(
        title,
        detail: destination.localAddress == destination.address
          ? nil : Text(L10n.destinationMapped(address: destination.address)),
        value: destination.localAddress, copy: L10n.copyAddress)
    }
  }

  private func row(_ title: LocalizedStringResource, _ value: String) -> some View {
    InfoRow(Text(title)) { Text(verbatim: value).truncationMode(.middle) }
  }

  @ViewBuilder private func other(_ other: Destination) -> some View {
    let isDevice = networks.first { $0.id == other.network }?.devices
      .contains { $0.name == other.device && $0.addresses.contains(other.address) }
    let name = "\(other.device).\(other.network)"
    let title =
      if other.device.isEmpty {
        Text(verbatim: other.network)
      } else if isDevice == true {
        Text(verbatim: name)
      } else {
        Text(L10n.destinationOther(network: other.network, device: name))
      }
    if other.localAddress.isEmpty {
      InfoRow(title) { Text(L10n.unreachableFromThisMac) }
    } else {
      CopyRow(title, value: other.localAddress, copy: L10n.copyAddress)
    }
  }
}
