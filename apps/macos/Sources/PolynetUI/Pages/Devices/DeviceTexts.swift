import Foundation
import PolynetModel

extension Device {
  /// The operating system as its maker writes it. One that is not known here is
  /// shown as the device reports it.
  var systemName: String {
    switch system {
    case "linux": "Linux"
    case "windows": "Windows"
    case "android": "Android"
    case "freebsd": "FreeBSD"
    case "openbsd": "OpenBSD"
    default: system
    }
  }

  /// What stands for it. Nobody says which kind of device it is, only the
  /// system, and that not in EasyTier networks.
  var symbol: String {
    switch system {
    case "macOS": "laptopcomputer"
    case "iOS": "iphone"
    case "tvOS": "appletv"
    case "windows": "pc"
    case "android": "smartphone"
    case "linux", "freebsd", "openbsd": "server.rack"
    default: "display"
    }
  }

  /// The shortest name that leads to it from this Mac.
  func usableName(in network: String) -> String { hasShortName ? name : "\(name).\(network)" }

  /// Where the device's name leads without its network's. The owner is the full
  /// name of the device that has it instead, if one does.
  func shortNameText(owner: String?) -> LocalizedStringResource {
    if hasShortName { return L10n.deviceShortNameHere(name: name) }
    // Even then something may have it, like a network that is not connected.
    return owner.map { L10n.deviceShortNameElsewhere(name: name, device: $0) } ?? L10n.deviceShortNameNowhere(name: name)
  }

  /// How it is reached.
  var pathText: LocalizedStringResource {
    switch path {
    case .direct: L10n.deviceDirect
    case .relayed(let relay): relay.text
    case .unknown: L10n.conditionConnecting
    }
  }

  /// What to say about the relay between this Mac and the device.
  func relayNote(in kind: Network.Kind) -> LocalizedStringResource {
    // Tailnets encrypt from device to device. What a relaying device in an
    // EasyTier network can see is not known, so nothing is promised.
    let isEncrypted = kind == .tailscale
    switch path {
    case .relayed(.server) where isEncrypted:
      return L10n.relayNoteServer
    case .relayed(.device(let name)) where !name.isEmpty:
      return isEncrypted ? L10n.relayNoteDeviceEncrypted(device: name) : L10n.relayNoteDevice(device: name)
    case .relayed(.device):
      return isEncrypted ? L10n.relayNoteAnotherEncrypted : L10n.relayNoteAnother
    case .relayed(nil), .relayed(.server), .direct, .unknown:
      return isEncrypted ? L10n.relayNoteUnknownEncrypted : L10n.relayNoteUnknown
    }
  }
}

extension Device.Relay? {
  /// For the relay in the picture of the way to a device.
  var text: LocalizedStringResource {
    self?.name.map { L10n.deviceRelayedVia(relay: $0) } ?? L10n.deviceRelayed
  }
}

extension Device.Relay {
  /// Where the relay is, or which device it is. Nil if it is not known.
  var name: String? {
    let name =
      switch self {
      case .server(let code, let name): name.isEmpty ? code : Self.regions[name].map { String(localized: $0) } ?? name
      case .device(let name): name
      }
    return name.isEmpty ? nil : name
  }

  /// The regions of Tailscale's own servers by their names in
  /// https://login.tailscale.com/derpmap/default, as of December 2026. Other
  /// servers are shown with the names that they have.
  static let regions: [String: LocalizedStringResource] = [
    "Amsterdam": L10n.regionAmsterdam,
    "Ashburn": L10n.regionAshburn,
    "Chicago": L10n.regionChicago,
    "Dallas": L10n.regionDallas,
    "Denver": L10n.regionDenver,
    "Dubai": L10n.regionDubai,
    "Frankfurt": L10n.regionFrankfurt,
    "Helsinki": L10n.regionHelsinki,
    "Hong Kong": L10n.regionHongKong,
    "Johannesburg": L10n.regionJohannesburg,
    "London": L10n.regionLondon,
    "Los Angeles": L10n.regionLosAngeles,
    "Madrid": L10n.regionMadrid,
    "Miami": L10n.regionMiami,
    "Mumbai": L10n.regionMumbai,
    "Nairobi": L10n.regionNairobi,
    "New York City": L10n.regionNewYorkCity,
    "Nuremberg": L10n.regionNuremberg,
    "Paris": L10n.regionParis,
    "San Francisco": L10n.regionSanFrancisco,
    "São Paulo": L10n.regionSaoPaulo,
    "Seattle": L10n.regionSeattle,
    "Singapore": L10n.regionSingapore,
    "Sydney": L10n.regionSydney,
    "Tokyo": L10n.regionTokyo,
    "Toronto": L10n.regionToronto,
    "Warsaw": L10n.regionWarsaw,
  ]
}

extension Duration {
  /// "8 ms"
  var latencyText: String { "\(latencyNumber) ms" }

  /// The same without the unit.
  var latencyNumber: String {
    let milliseconds = self / .milliseconds(1)
    return milliseconds < 1 ? "<1" : milliseconds.formatted(.number.precision(.fractionLength(0)))
  }
}
