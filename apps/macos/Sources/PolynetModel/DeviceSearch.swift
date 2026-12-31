import Foundation

/// What the user typed to find a device: a part of a name or an address.
public struct DeviceSearch: Hashable, Sendable {
  /// In small letters, without spaces around it.
  public let text: String

  public init(_ typed: String) {
    var text = typed.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
    // A domain name may end with a dot.
    if text.hasSuffix(".") { text.removeLast() }
    self.text = text
  }

  /// How well a device fits, the best first.
  public enum Match: Int, CaseIterable, Sendable {
    /// This is its name, its full name or one of its addresses.
    case exact
    case startOfName, partOfName, startOfAddress
  }

  /// Nil if the device does not fit. An empty search fits none.
  public func match(_ device: Device, in network: Network) -> Match? {
    guard !text.isEmpty else { return nil }
    let name = device.name.lowercased()
    let fullName = "\(name).\(network.name.lowercased())"
    let addresses = device.localAddresses + device.addresses
    if text == name || text == fullName || addresses.contains(text) { return .exact }
    if fullName.hasPrefix(text) { return .startOfName }
    if fullName.contains(text) { return .partOfName }
    if addresses.contains(where: { $0.hasPrefix(text) }) { return .startOfAddress }
    return nil
  }

  public var isAddress: Bool { IPv4Address(text) != nil }

  /// Whether this is a whole address or looks like a domain name. The daemon
  /// may know where these lead even if no device is called that: into the LAN
  /// behind one, for example.
  public var canBeResolved: Bool {
    if isAddress { return true }
    let labels = text.split(separator: ".", omittingEmptySubsequences: false)
    // "10.0.5" is an address that is not finished yet.
    guard labels.count > 1, let last = labels.last, !last.allSatisfy(\.isNumber) else { return false }
    return labels.allSatisfy { label in
      (1...63).contains(label.count)
        && label.allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == "_") }
    }
  }
}

extension Network {
  /// The devices that fit, the best first and otherwise as in orderedDevices.
  public func devices(matching search: DeviceSearch) -> [(device: Device, match: DeviceSearch.Match)] {
    let found = orderedDevices.compactMap { device in
      search.match(device, in: self).map { (device: device, match: $0) }
    }
    return DeviceSearch.Match.allCases.flatMap { match in found.filter { $0.match == match } }
  }
}
