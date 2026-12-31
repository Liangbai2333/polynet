import Foundation
import PolynetModel

/// Finds devices in all networks, the best match first.
enum PanelSearch {
  struct Match: Equatable, Identifiable {
    let network: Network.ID
    let device: Device
    /// The one that was searched for, or else the one to use on this Mac.
    let address: String

    var id: DeviceKey { DeviceKey(network: network, device: device.id) }
  }

  static func matches(for typed: String, in networks: [Network]) -> [Match] {
    let search = DeviceSearch(typed)
    // The others may still list devices from before.
    let found = networks.filter { $0.state == .connected }.flatMap { network in
      network.devices(matching: search).map { (network: network.id, device: $0.device, match: $0.match) }
    }
    return DeviceSearch.Match.allCases.flatMap { match in
      let found = found.filter { $0.match == match }
      return found.filter(\.device.isOnline) + found.filter { !$0.device.isOnline }
    }.map { found in
      let addresses = found.device.localAddresses + found.device.addresses
      let address = addresses.first { $0.hasPrefix(search.text) } ?? addresses.first ?? ""
      return Match(network: found.network, device: found.device, address: address)
    }
  }
}
