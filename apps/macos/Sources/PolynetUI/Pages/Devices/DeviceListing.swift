import PolynetModel

/// What the devices page has on it, by network.
struct DeviceListing: Equatable {
  struct Group: Equatable, Identifiable {
    let network: Network.ID
    let kind: Network.Kind
    var devices: [Device]
    /// Those that are offline, if they are apart from the others.
    var offline: [Device] = []
    var addresses: [Destination] = []

    var id: Network.ID { network }

    fileprivate var items: [DeviceItem] {
      (devices + offline).map { .device(DeviceKey(network: network, device: $0.id)) }
        + addresses.map { .address(network: network, $0.address) }
    }
  }

  let groups: [Group]

  /// All devices.
  init(_ status: DaemonStatus) {
    groups = status.networksWithDevices.map { network in
      Group(
        network: network.id, kind: network.kind, devices: network.devices.filter(\.isOnline),
        offline: network.devices.filter { !$0.isOnline })
    }
  }

  /// The devices that fit a search and the addresses that the daemon found for
  /// it. The network with the best match comes first.
  init(_ status: DaemonStatus, search: DeviceSearch, destinations: [Destination]) {
    let connected = status.networks.filter { $0.state == .connected }
    let found = connected.compactMap { network -> (match: DeviceSearch.Match, group: Group)? in
      let found = destinations.filter { $0.network == network.id }
      let matches = network.devices(matching: search)
      // The daemon also knows devices by names that are not in the status.
      let others = network.orderedDevices.filter { device in
        found.contains { device.addresses.contains($0.address) } && !matches.contains { $0.device.id == device.id }
      }
      let addresses = found.filter { destination in
        !network.devices.contains { $0.addresses.contains(destination.address) }
      }
      guard let best = others.isEmpty && addresses.isEmpty ? matches.first?.match : .exact else { return nil }
      return (
        best,
        Group(network: network.id, kind: network.kind, devices: others + matches.map(\.device), addresses: addresses)
      )
    }
    groups = DeviceSearch.Match.allCases.flatMap { match in found.filter { $0.match == match }.map(\.group) }
  }

  var items: [DeviceItem] { groups.flatMap(\.items) }

  /// The one that many further on, or the last one on the way.
  func item(_ offset: Int, after item: DeviceItem?) -> DeviceItem? {
    let items = items
    guard let index = items.firstIndex(where: { $0 == item }) else { return items.first }
    return items[min(max(index + offset, 0), items.count - 1)]
  }

  /// What the Return key opens after a search: what the user went to with the
  /// arrow keys, or else the best.
  func selected(_ picked: DeviceItem?) -> DeviceItem? {
    let items = items
    return items.first { $0 == picked } ?? items.first
  }
}

/// The device whose details the user wants to see. It may not be there at the
/// moment.
struct ChosenDevice: Equatable {
  var key: DeviceKey
  /// Nil if it has not been there yet.
  var name: String?
}

extension DaemonStatus {
  /// A network that is not connected may still list devices from before.
  var networksWithDevices: [Network] { networks.filter { $0.state == .connected && !$0.devices.isEmpty } }

  func device(_ key: DeviceKey) -> (network: Network, device: Device)? {
    guard let network = networksWithDevices.first(where: { $0.id == key.network }),
      let device = network.devices.first(where: { $0.id == key.device })
    else { return nil }
    return (network, device)
  }

  /// The same device after the status changed. One that is gone stays chosen as
  /// long as it may come back, so that the page does not go away whenever a
  /// network reconnects. Nil if the network is gone, or if the device never was
  /// there.
  func chosen(_ chosen: ChosenDevice) -> ChosenDevice? {
    guard let network = networks.first(where: { $0.id == chosen.key.network }) else { return nil }
    let devices = network.state == .connected ? network.devices : []
    // A device has another ID in an EasyTier network whenever it restarts.
    if let device = devices.first(where: { $0.id == chosen.key.device }) ?? devices.first(where: { $0.name == chosen.name })
    {
      return ChosenDevice(key: DeviceKey(network: network.id, device: device.id), name: device.name)
    }
    return chosen.name == nil ? nil : chosen
  }

  /// The full name of the device that a name leads to without its network's.
  /// Nil if no device that is there now has it.
  func owner(ofShortName name: String) -> String? {
    let network = networksWithDevices.first { $0.devices.contains { $0.name == name && $0.hasShortName } }
    return network.map { "\(name).\($0.name)" }
  }

  /// The devices that this Mac exchanges something with, as many as there is
  /// room for.
  func inUse(_ meter: TrafficMeter) -> [(key: DeviceKey, network: Network, device: Device)] {
    let there = meter.inUse.compactMap { use in
      let key = DeviceKey(network: use.network, device: use.device)
      return device(key).map { (key: key, network: $0.network, device: $0.device) }
    }
    return Array(there.filter(\.device.isOnline).prefix(4))
  }
}
