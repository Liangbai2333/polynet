/// What a field of a NetworkForm has to look like. These are the daemon's rules
/// (internal/config/validate.go), so that a mistake shows before anything is
/// sent. They never refuse what the daemon takes. Where the daemon knows more,
/// such as the list of public domains, they let the value pass and the daemon
/// decides.
enum FormRules {
  static let nameLimit = 63

  /// The longest name of this Mac that each kind of network takes.
  static func hostNameLimit(_ kind: Network.Kind) -> Int {
    switch kind {
    case .tailscale: 63
    case .easyTier: 32
    }
  }

  /// A DNS label.
  static func label(_ text: String, capitals: Bool, limit: Int) -> Mistake? {
    let isAllowed = { (byte: UInt8) in
      switch byte {
      case UInt8(ascii: "a")...UInt8(ascii: "z"), UInt8(ascii: "0")...UInt8(ascii: "9"), UInt8(ascii: "-"): true
      case UInt8(ascii: "A")...UInt8(ascii: "Z"): capitals
      default: false
      }
    }
    if text.isEmpty { return .missing }
    if !text.utf8.allSatisfy(isAllowed) { return .characters }
    if text.hasPrefix("-") || text.hasSuffix("-") { return .hyphenAtEnd }
    if text.utf8.count > limit { return .tooLong(limit) }
    return nil
  }

  /// An http or https URL with a host. The port may be left out.
  static func controlURL(_ text: String) -> Mistake? {
    guard let (scheme, rest) = splitScheme(text), scheme == "http" || scheme == "https" else { return .malformed }
    let authority = rest.prefix { !"/?#".contains($0) }
    // Go cuts the user's name off at the last @, and does not mind it.
    let server = authority.split(separator: "@", omittingEmptySubsequences: false).last ?? ""
    guard let (host, port) = splitPort(server), !host.isEmpty, port.isEmpty || isPort(port) else { return .malformed }
    return nil
  }

  /// A tcp or udp URL with a host and a port, and nothing else.
  static func node(_ text: String) -> Mistake? {
    if text.isEmpty { return .missing }
    guard let (scheme, rest) = splitScheme(text), scheme == "tcp" || scheme == "udp",
      !rest.contains(where: { "/?#@".contains($0) }),
      let (host, port) = splitPort(rest), !host.isEmpty, isPort(port)
    else { return .malformed }
    return nil
  }

  /// Two nodes are the same if they only differ in how the scheme is written.
  static func nodeKey(_ text: String) -> String {
    guard let (scheme, rest) = splitScheme(text) else { return text }
    return "\(scheme)://\(rest)"
  }

  /// The name or address in a URL, without a port, in small letters: as in
  /// Network.ServerHosts in internal/config.
  static func host(_ text: String) -> String {
    guard let (_, rest) = splitScheme(text) else { return "" }
    let authority = rest.prefix { !"/?#".contains($0) }
    let server = authority.split(separator: "@", omittingEmptySubsequences: false).last ?? ""
    let host = splitPort(server)?.host.lowercased() ?? ""
    return host.hasSuffix(".") ? String(host.dropLast()) : host
  }

  /// An IPv4 address with the length of its network's prefix, "10.200.0.5/24".
  /// The daemon also refuses Polynet's own range, but that can be changed in the
  /// configuration file, so only the daemon knows it.
  static func address(_ text: String) -> Mistake? {
    if text.isEmpty { return .missing }
    guard let slash = text.lastIndex(of: "/"), let address = ipv4(text[..<slash]),
      let length = number(text[text.index(after: slash)...])
    else { return .malformed }
    guard 8..<32 ~= length else { return .prefixLength }
    let isSpecial = specialRanges.contains { range in
      let shift = UInt32(32 - min(length, range.length))
      return address >> shift == range.start >> shift
    }
    return isSpecial ? .unusable : nil
  }

  /// "This network", loopback, link-local, and multicast with what is above it.
  private static let specialRanges: [(start: UInt32, length: Int)] = [
    (0, 8), (127 << 24, 8), (169 << 24 | 254 << 16, 16), (224 << 24, 3),
  ]

  private static func ipv4(_ text: Substring) -> UInt32? {
    let parts = text.split(separator: ".", omittingEmptySubsequences: false)
    guard parts.count == 4 else { return nil }
    var address: UInt32 = 0
    for part in parts {
      guard let byte = number(part), byte <= 255 else { return nil }
      address = address << 8 | UInt32(byte)
    }
    return address
  }

  /// A number without zeros or signs before it.
  private static func number(_ text: Substring) -> Int? {
    guard isDigits(text), text == "0" || !text.hasPrefix("0") else { return nil }
    return Int(text)
  }

  private static func isPort(_ text: Substring) -> Bool {
    isDigits(text) && Int(text).map { 1...65535 ~= $0 } ?? false
  }

  private static func isDigits(_ text: Substring) -> Bool {
    !text.isEmpty && text.utf8.allSatisfy { UInt8(ascii: "0")...UInt8(ascii: "9") ~= $0 }
  }

  /// The scheme in small letters and what comes after "://". Nil if there is
  /// something that no URL has, such as a line break.
  private static func splitScheme(_ text: String) -> (scheme: String, rest: Substring)? {
    guard !text.unicodeScalars.contains(where: { $0.value < 0x20 || $0.value == 0x7f }),
      let colon = text.firstRange(of: "://")
    else { return nil }
    return (text[..<colon.lowerBound].lowercased(), text[colon.upperBound...])
  }

  /// "example.com:443" and "[2001:db8::1]:443" in two parts, without brackets.
  /// The port is empty if there is none. Nil if a host cannot look like that.
  private static func splitPort(_ text: Substring) -> (host: Substring, port: Substring)? {
    if text.contains(" ") { return nil }
    if text.hasPrefix("[") {
      guard let end = text.lastIndex(of: "]") else { return nil }
      let rest = text[text.index(after: end)...]
      guard rest.isEmpty || rest.hasPrefix(":") else { return nil }
      return (text[text.index(after: text.startIndex)..<end], rest.dropFirst())
    }
    guard let colon = text.lastIndex(of: ":") else { return (text, "") }
    return (text[..<colon], text[text.index(after: colon)...])
  }
}
