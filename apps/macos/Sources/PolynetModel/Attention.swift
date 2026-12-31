/// Something that works, but perhaps not as the user expects.
public enum Attention: Hashable, Sendable {
  /// A device that is only reached through a relay: "phone.home".
  case relayed(device: String)
  /// The short name of a device leads to the one in another network.
  case sameName(name: String, first: String, second: String)
  /// Devices of the second network have addresses that an earlier network has
  /// too. They get others on this Mac, except those for which there is no room.
  case duplicateAddresses(count: Int, first: String, second: String, unreachable: Int)
  /// The same, but the addresses are in the LAN that this Mac is in.
  case addressesInThisLAN(count: Int, network: String, unreachable: Int)
  /// A network's LAN range is already used by an earlier network. It is reached
  /// at another range on this Mac, or not at all if local is nil.
  case duplicateRange(range: String, first: String, second: String, local: String?)
  /// The same, but it is the LAN that this Mac is in.
  case rangeOfThisLAN(range: String, network: String, local: String?)
}

extension DaemonStatus {
  /// Everything to point out, the same kinds together.
  public var attention: [Attention] {
    var relayed: [Attention] = []
    var names: [Attention] = []
    var addresses: [Attention] = []
    var ranges: [Attention] = []
    var ownerOfName: [String: String] = [:]
    for network in networks {
      for device in network.devices where device.hasShortName { ownerOfName[device.name] = network.name }
    }
    for network in networks where network.state == .connected {
      for device in network.devices {
        if device.isOnline, device.isRelayed {
          relayed.append(.relayed(device: "\(device.name).\(network.name)"))
        }
        if !device.hasShortName, let owner = ownerOfName[device.name], owner != network.name {
          names.append(.sameName(name: device.name, first: owner, second: network.name))
        }
      }
      addresses += network.attentionToAddresses
      for mapping in network.mappings where !network.isOfDevice(mapping) {
        if let first = mapping.takenBy.first {
          ranges.append(
            .duplicateRange(range: mapping.remote, first: first, second: network.name, local: mapping.local))
        } else if mapping.isTakenByLAN {
          ranges.append(.rangeOfThisLAN(range: mapping.remote, network: network.name, local: mapping.local))
        }
      }
    }
    return relayed + names + addresses + ranges
  }
}

extension Network {
  /// Two networks that number their devices alike can have the same addresses
  /// for all of them, so there is one entry for each other network and not for
  /// each device.
  fileprivate var attentionToAddresses: [Attention] {
    var lan: [Mapping] = []
    var takenBy: [(network: String, mappings: [Mapping])] = []
    for mapping in mappings where isOfDevice(mapping) {
      if let first = mapping.takenBy.first {
        if let index = takenBy.firstIndex(where: { $0.network == first }) {
          takenBy[index].mappings.append(mapping)
        } else {
          takenBy.append((first, [mapping]))
        }
      } else if mapping.isTakenByLAN {
        lan.append(mapping)
      }
    }
    func unreachable(_ mappings: [Mapping]) -> Int { mappings.count { $0.local == nil } }
    var result = takenBy.map {
      Attention.duplicateAddresses(
        count: $0.mappings.count, first: $0.network, second: name, unreachable: unreachable($0.mappings))
    }
    if !lan.isEmpty {
      result.append(.addressesInThisLAN(count: lan.count, network: name, unreachable: unreachable(lan)))
    }
    return result
  }

  /// Whether the mapping is for the address of a device, "100.64.0.1/32", and
  /// not for a LAN behind one.
  fileprivate func isOfDevice(_ mapping: Mapping) -> Bool {
    guard mapping.remote.hasSuffix("/32") else { return false }
    let address = mapping.remote.dropLast(3)
    return devices.contains { $0.addresses.contains { $0 == address } }
  }
}
