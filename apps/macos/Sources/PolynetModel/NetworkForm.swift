import Foundation

/// What the user fills in to join a network or to change its settings, and what
/// is wrong with it.
///
/// A mistake goes away as soon as the user changes the field that it is about.
public struct NetworkForm: Equatable, Sendable {
  public enum Field: Hashable, Sendable {
    case name, controlURL, networkName, secret, node(Node.ID), address, hostName
  }

  /// A line for a node of an EasyTier network. Lines that are left empty do not
  /// count.
  public struct Node: Identifiable, Equatable, Sendable {
    public let id: Int
    public var text: String
  }

  public var kind: Network.Kind { didSet { if kind != oldValue { failure = nil } } }

  /// What the network is called on this Mac.
  public var name = "" { didSet { if name != oldValue { changed(.name) } } }
  public var controlURL = "" { didSet { if controlURL != oldValue { changed(.controlURL) } } }
  public var networkName = "" { didSet { if networkName != oldValue { changed(.networkName) } } }
  public var secret = "" { didSet { if secret != oldValue { changed(.secret) } } }
  public var nodes = [Node(id: 0, text: "")] { didSet { nodesChanged(from: oldValue) } }
  public var address = "" { didSet { if address != oldValue { changed(.address) } } }
  public var hostName = "" { didSet { if hostName != oldValue { changed(.hostName) } } }
  public var acceptsRoutes = true { didSet { if acceptsRoutes != oldValue { failure = nil } } }

  public private(set) var mistakes: [Field: Mistake] = [:]
  /// Why the daemon refused the whole, if that is about none of the fields.
  public private(set) var failure: DaemonError?

  /// The network whose settings change. Nil for a new one.
  private let existing: Network.ID?
  /// The app does not show these, but saving must not lose them.
  private var publicRoutes: [String] = []
  private var nextNode = 1

  /// An empty form for a new network.
  public init(joining kind: Network.Kind) {
    self.kind = kind
    existing = nil
  }

  /// The settings of a network that is there.
  public init(changing network: Network.ID, _ settings: NetworkSettings) {
    existing = network
    name = network
    switch settings {
    case .tailscale(let settings):
      kind = .tailscale
      controlURL = settings.controlURL
      hostName = settings.hostName
      acceptsRoutes = settings.acceptsRoutes
    case .easyTier(let settings):
      kind = .easyTier
      networkName = settings.networkName
      nodes = settings.nodes.enumerated().map { Node(id: $0.offset, text: $0.element) }
      address = settings.address
      hostName = settings.hostName
      acceptsRoutes = settings.acceptsRoutes
      publicRoutes = settings.publicRoutes
      if nodes.isEmpty { nodes = [Node(id: 0, text: "")] }
      nextNode = nodes.count
    }
  }

  public var isNew: Bool { existing == nil }

  /// The fields that the user sees, from top to bottom.
  public var fields: [Field] {
    switch (kind, isNew) {
    case (.tailscale, true): [.name, .controlURL]
    case (.tailscale, false): [.controlURL, .hostName]
    case (.easyTier, true): [.name, .networkName, .secret] + nodes.map { .node($0.id) } + [.address]
    case (.easyTier, false): [.networkName, .secret] + nodes.map { .node($0.id) } + [.address, .hostName]
    }
  }

  public var firstMistake: Field? { fields.first { mistakes[$0] != nil } }

  /// Whether the form shows something that the user has to change first.
  public var hasMistakes: Bool { firstMistake != nil }

  // MARK: Nodes

  /// Adds an empty line for a node and returns its field.
  public mutating func addNode() -> Field {
    defer { nextNode += 1 }
    nodes.append(Node(id: nextNode, text: ""))
    return .node(nextNode)
  }

  public mutating func removeNode(_ id: Node.ID) {
    guard nodes.count > 1 else { return }
    nodes.removeAll { $0.id == id }
  }

  // MARK: What is sent

  public var network: Network.ID { existing ?? Self.trim(name) }

  /// What the daemon gets. Spaces around a value are never meant, and come from
  /// copying it. In the network name and the password they may be, so only line
  /// breaks go.
  public var settings: NetworkSettings {
    switch kind {
    case .tailscale:
      .tailscale(
        TailscaleSettings(
          controlURL: Self.trim(controlURL), hostName: Self.trim(hostName), acceptsRoutes: acceptsRoutes))
    case .easyTier:
      .easyTier(
        EasyTierSettings(
          networkName: networkName.trimmingCharacters(in: .newlines), secret: secret.trimmingCharacters(in: .newlines),
          nodes: sentNodes.map(\.text), address: Self.trim(address), hostName: Self.trim(hostName),
          acceptsRoutes: acceptsRoutes, publicRoutes: publicRoutes))
    }
  }

  private var sentNodes: [Node] {
    nodes.map { Node(id: $0.id, text: Self.trim($0.text)) }.filter { !$0.text.isEmpty }
  }

  private static func trim(_ text: String) -> String { text.trimmingCharacters(in: .whitespacesAndNewlines) }

  // MARK: Checking

  /// Checks a field that the user has left. An empty one is not a mistake yet:
  /// the user may come back to it.
  public mutating func check(_ field: Field, networks: [Network.ID]) {
    guard !isEmpty(field) else { return }
    mistakes[field] = mistake(in: field, networks: networks)
  }

  /// Checks everything that the user sees. Networks are those that are there
  /// already, whose names are taken.
  public mutating func check(networks: [Network.ID]) {
    failure = nil
    mistakes = [:]
    for field in fields { mistakes[field] = mistake(in: field, networks: networks) }
  }

  private func isEmpty(_ field: Field) -> Bool {
    switch field {
    case .name: Self.trim(name).isEmpty
    case .controlURL: Self.trim(controlURL).isEmpty
    case .networkName: networkName.isEmpty
    case .secret: secret.isEmpty
    case .node(let id): !sentNodes.contains { $0.id == id }
    case .address: Self.trim(address).isEmpty
    case .hostName: Self.trim(hostName).isEmpty
    }
  }

  private func mistake(in field: Field, networks: [Network.ID]) -> Mistake? {
    let isEmpty = isEmpty(field)
    switch field {
    case .name:
      if let mistake = FormRules.label(network, capitals: false, limit: FormRules.nameLimit) { return mistake }
      return networks.contains(network) ? .taken : nil
    case .controlURL:
      return isEmpty ? nil : FormRules.controlURL(Self.trim(controlURL))
    case .networkName:
      return isEmpty ? .missing : nil
    case .secret:
      return isEmpty && isNew ? .missing : nil
    case .node(let id):
      let sent = sentNodes
      guard let index = sent.firstIndex(where: { $0.id == id }) else {
        return sent.isEmpty && id == nodes.first?.id ? .missing : nil
      }
      if let mistake = FormRules.node(sent[index].text) { return mistake }
      let key = FormRules.nodeKey(sent[index].text)
      return sent[..<index].contains { FormRules.nodeKey($0.text) == key } ? .duplicate : nil
    case .address:
      return FormRules.address(Self.trim(address))
    case .hostName:
      return isEmpty
        ? nil : FormRules.label(Self.trim(hostName), capitals: true, limit: FormRules.hostNameLimit(kind))
    }
  }

  // MARK: What the daemon refused

  /// Puts what the daemon refused under the fields that it is about, and the
  /// rest into failure. Networks are those that were there before, in the order
  /// of the configuration.
  public mutating func refuse(_ error: DaemonError, networks: [Network.ID]) {
    guard case .refused(let problems) = error else {
      failure = error
      return
    }
    var others: [Problem] = []
    for problem in problems {
      if let (field, mistake) = place(problem, networks: networks), fields.contains(field) {
        if mistakes[field] == nil { mistakes[field] = mistake }
      } else {
        others.append(problem)
      }
    }
    failure = others.isEmpty && hasMistakes ? nil : .refused(others)
  }

  private func place(_ problem: Problem, networks: [Network.ID]) -> (Field, Mistake)? {
    if problem.code == Problem.networkExists { return (.name, .taken) }
    guard problem.code == Problem.invalidConfig, let path = problem.params["field"],
      let match = path.wholeMatch(of: /networks\[([0-9]+)\]\.(.+)/), let index = Int(match.1)
    else { return nil }
    let reason = problem.params["reason"] ?? ""
    let owner = networks.indices.contains(index) ? networks[index] : network
    let isServer = match.2 == "name" && reason == "has_server"
    if isServer, owner != network || !isNew {
      // The name is fine where it is. The server that the user has just entered
      // is in the domain of that network.
      return (serverField(in: owner), .inNetwork(owner))
    }
    guard owner == network, let field = field(String(match.2)) else { return nil }
    return (field, mistake(reason: reason, in: field) ?? .refused(problem))
  }

  /// The field for a setting, like "easytier.peers[1]".
  private func field(_ setting: String) -> Field? {
    switch setting {
    case "name": return .name
    case "tailscale.controlUrl": return .controlURL
    case "tailscale.hostname", "easytier.hostname": return .hostName
    case "easytier.networkName": return .networkName
    case "easytier.networkSecret": return .secret
    case "easytier.ipv4": return .address
    case "easytier.peers": return nodes.first.map { .node($0.id) }
    default:
      guard let match = setting.wholeMatch(of: /easytier\.peers\[([0-9]+)\]/), let index = Int(match.1),
        sentNodes.indices.contains(index)
      else { return nil }
      return .node(sentNodes[index].id)
    }
  }

  /// Nil for a reason that this version of the app does not know.
  private func mistake(reason: String, in field: Field) -> Mistake? {
    switch (reason, field) {
    case ("missing", _): .missing
    case ("invalid", .address):
      // It looks right, so the only thing left that can be wrong is that Polynet
      // has the range for itself.
      FormRules.address(Self.trim(address)) ?? .usedByPolynet
    case ("invalid", _): .malformed
    case ("duplicate", .name): .taken
    case ("duplicate", .node): .duplicate
    case ("reserved_name", .name): .reserved
    case ("has_server", .name): .hidesServer
    default: nil
    }
  }

  private func serverField(in network: Network.ID) -> Field {
    guard kind == .easyTier else { return .controlURL }
    let node = sentNodes.first {
      let host = FormRules.host($0.text)
      return host == network || host.hasSuffix(".\(network)")
    }
    return .node((node ?? nodes[0]).id)
  }

  // MARK: Changes

  private mutating func changed(_ field: Field) {
    failure = nil
    mistakes[field] = nil
    if field == .controlURL, mistakes[.name] == .hidesServer { mistakes[.name] = nil }
  }

  private mutating func nodesChanged(from old: [Node]) {
    guard nodes != old else { return }
    failure = nil
    if mistakes[.name] == .hidesServer { mistakes[.name] = nil }
    for case (.node(let id), let mistake) in mistakes {
      let isSame = nodes.first { $0.id == id }?.text == old.first { $0.id == id }?.text
      // These two are about the other lines as well.
      if !isSame || mistake == .duplicate || mistake == .missing { mistakes[.node(id)] = nil }
    }
  }
}

/// Why a field of a NetworkForm cannot stay as it is.
public enum Mistake: Hashable, Sendable {
  case missing
  /// Not what the field needs. It shows an example.
  case malformed

  /// A name with something else than letters, digits and hyphens.
  case characters
  case hyphenAtEnd
  case tooLong(Int)
  /// Another network has the name.
  case taken
  /// The name is a public domain, like "com", or has a meaning, like "local".
  case reserved
  /// A server that a network needs is in the domain that the name stands for, so
  /// nobody could find it any more.
  case hidesServer
  /// The same, but it is the server that was entered, and the domain of a
  /// network that is there already.
  case inNetwork(Network.ID)

  /// The same node is in a line above.
  case duplicate

  /// The network would be too large or have no room for other devices.
  case prefixLength
  /// No device can have the address.
  case unusable
  case usedByPolynet

  /// For a reason that this version of the app does not know.
  case refused(Problem)
}

// The password must not get into a log by accident, whatever prints it: String,
// a debugger or dump.

extension NetworkForm: CustomReflectable {
  public var customMirror: Mirror {
    Mirror(self, children: ["kind": kind, "network": network, "mistakes": mistakes], displayStyle: .struct)
  }
}

extension EasyTierSettings: CustomReflectable {
  public var customMirror: Mirror {
    Mirror(
      self,
      children: [
        "networkName": networkName, "nodes": nodes, "address": address, "hostName": hostName,
        "acceptsRoutes": acceptsRoutes, "publicRoutes": publicRoutes,
      ], displayStyle: .struct)
  }
}
