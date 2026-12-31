import PolynetModel

/// A LAN that this Mac reaches through devices of a network.
struct SharedLAN: Identifiable, Equatable {
  /// Addresses of the LAN that something else has too.
  struct Overlap: Hashable {
    /// Nil if it is the whole LAN.
    var part: String?
    /// The earlier network that has the addresses. Nil if it is the LAN that
    /// this Mac is in.
    var network: String?
    /// What stands for them on this Mac. Nil if they cannot be reached.
    var local: String?
  }

  var id: String { range }
  /// "10.0.5.0/24"
  var range: String
  /// The names of the devices that lead there. Only those that are online, if
  /// there are any.
  var devices: [String]
  var isOnline: Bool
  var overlaps: [Overlap]
}

extension Network {
  /// The LANs behind the network's devices, sorted by address.
  var sharedLANs: [SharedLAN] {
    var devicesOfRange: [IPv4Range: [Device]] = [:]
    for device in devices {
      for route in Set(device.routes) {
        // Polynet does not lead to IPv6 LANs.
        if let range = IPv4Range(route) { devicesOfRange[range, default: []].append(device) }
      }
    }
    return devicesOfRange.sorted { $0.key < $1.key }.map { range, devices in
      let online = devices.filter(\.isOnline)
      return SharedLAN(
        range: range.description, devices: (online.isEmpty ? devices : online).map(\.name), isOnline: !online.isEmpty,
        overlaps: mappings.compactMap { overlap(of: range, with: $0) })
    }
  }

  /// A mapping can be for a part of a range, if only that is taken, or for more
  /// than the range, if another device shares a larger one.
  private func overlap(of range: IPv4Range, with mapping: Mapping) -> SharedLAN.Overlap? {
    guard let remote = IPv4Range(mapping.remote), mapping.isTakenByLAN || !mapping.takenBy.isEmpty else { return nil }
    if remote.contains(range) {
      let local = mapping.local.flatMap(IPv4Range.init).map { range.moved(from: remote, to: $0) }
      return .init(network: mapping.takenBy.first, local: local?.description)
    }
    guard range.contains(remote) else { return nil }
    return .init(part: remote.description, network: mapping.takenBy.first, local: mapping.local)
  }
}
