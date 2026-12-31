import Foundation

/// An address like 10.0.5.20.
struct IPv4Address: Equatable {
  let bits: UInt32

  init?(_ text: String) {
    var address = in_addr()
    guard inet_pton(AF_INET, text, &address) == 1 else { return nil }
    bits = UInt32(bigEndian: address.s_addr)
  }
}

/// A range of addresses like 10.0.5.0/24.
public struct IPv4Range: Hashable, Comparable, CustomStringConvertible, Sendable {
  private let prefix: UInt32
  let length: Int

  private init(prefix: UInt32, length: Int) {
    self.prefix = prefix
    self.length = length
  }

  /// Nil if the text is anything else, such as an IPv6 range.
  public init?(_ text: String) {
    let parts = text.split(separator: "/", omittingEmptySubsequences: false)
    guard parts.count == 2, let address = IPv4Address(String(parts[0])), let length = Int(parts[1]), 0...32 ~= length
    else { return nil }
    self.init(prefix: address.bits & Self.mask(length), length: length)
  }

  public var description: String {
    [24, 16, 8, 0].map { String(prefix >> $0 & 0xff) }.joined(separator: ".") + "/\(length)"
  }

  public static func < (a: Self, b: Self) -> Bool { (a.prefix, a.length) < (b.prefix, b.length) }

  func contains(_ address: IPv4Address) -> Bool { address.bits & Self.mask(length) == prefix }

  public func contains(_ other: Self) -> Bool {
    other.length >= length && other.prefix & Self.mask(length) == prefix
  }

  /// The same place in another range of the same size.
  public func moved(from old: Self, to new: Self) -> Self {
    Self(prefix: new.prefix | prefix & ~Self.mask(old.length), length: length)
  }

  // Shifting by all 32 bits gives 0.
  private static func mask(_ length: Int) -> UInt32 { .max << (32 - length) }
}

extension Device {
  /// The narrowest LAN range behind this device that has the address, which is
  /// the one that counts. Nil if there is none.
  public func route(to address: String) -> String? {
    guard let address = IPv4Address(address) else { return nil }
    return routes.compactMap { text in IPv4Range(text).map { (text: text, range: $0) } }
      .filter { $0.range.contains(address) }
      .max { $0.range.length < $1.range.length }?.text
  }

  /// The addresses in the network that lead elsewhere from this Mac, because
  /// something else there has the same, or nowhere. Polynet knows only IPv4.
  public var unusableAddresses: [String] {
    addresses.filter { IPv4Address($0) != nil && !localAddresses.contains($0) }
  }
}
