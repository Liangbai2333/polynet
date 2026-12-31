import Foundation
import PolynetFixtures
import Synchronization
import Testing

@testable import PolynetModel
@testable import PolynetUI

// MARK: What a form accepts

/// The same examples as in internal/config/validate_test.go, with the same
/// answers.
@Suite struct FormRulesTests {
  private static func long(_ count: Int) -> String { String(repeating: "a", count: count) }

  @Test(arguments: ["home", "lab", "a", "a-b", "x1", "0", "corp", "internal", long(63)])
  func goodNames(_ name: String) {
    #expect(FormRules.label(name, capitals: false, limit: FormRules.nameLimit) == nil)
  }

  @Test(arguments: [
    ("", Mistake.missing), ("Home", .characters), ("-a", .hyphenAtEnd), ("a-", .hyphenAtEnd), ("a_b", .characters),
    ("a.b", .characters), ("a b", .characters), ("é", .characters), (long(64), .tooLong(63)),
  ])
  func badNames(_ name: String, _ mistake: Mistake) {
    #expect(FormRules.label(name, capitals: false, limit: FormRules.nameLimit) == mistake)
  }

  /// Only the daemon has the list of public domains.
  @Test(arguments: ["com", "work", "xn--p1ai", "local", "onion"])
  func reservedNamesAreLeftToTheDaemon(_ name: String) {
    #expect(FormRules.label(name, capitals: false, limit: FormRules.nameLimit) == nil)
  }

  @Test(arguments: ["", "my-mac", "MyMac", "m1"], [Network.Kind.tailscale, .easyTier])
  func goodHostNames(_ name: String, _ kind: Network.Kind) {
    #expect(hostNameMistake(name, kind) == nil)
  }

  @Test(arguments: ["-mac", "mac-", "my.mac", "my_mac", "my mac", "mäc"], [Network.Kind.tailscale, .easyTier])
  func badHostNames(_ name: String, _ kind: Network.Kind) {
    #expect(hostNameMistake(name, kind) != nil)
  }

  @Test func hostNamesCanBeShorterInEasyTierNetworks() {
    #expect(hostNameMistake(Self.long(63), .tailscale) == nil)
    #expect(hostNameMistake(Self.long(64), .tailscale) == .tooLong(63))
    #expect(hostNameMistake(Self.long(32), .easyTier) == nil)
    #expect(hostNameMistake(Self.long(33), .easyTier) == .tooLong(32))
  }

  private func hostNameMistake(_ name: String, _ kind: Network.Kind) -> Mistake? {
    var form = NetworkForm(
      changing: "lab", kind == .tailscale ? .tailscale(TailscaleSettings()) : .easyTier(Fixtures.workshopSettings))
    form.hostName = name
    form.check(networks: [])
    return form.mistakes[.hostName]
  }

  @Test(arguments: [
    "https://hs.example.com", "http://127.0.0.1:8080", "https://hs.example.com/path", "https://[fd00::1]:443",
  ])
  func goodControlServers(_ url: String) { #expect(FormRules.controlURL(url) == nil) }

  @Test(arguments: [
    "hs.example.com", "ftp://hs.example.com", "https://", "https://:443", "https:hs.example.com",
    "https://hs.example.com:0", "https://hs.example.com:65536", "https://hs.example.com:x", "http//hs.example.com",
    " https://hs.example.com",
  ])
  func badControlServers(_ url: String) { #expect(FormRules.controlURL(url) == .malformed) }

  @Test(arguments: [
    "tcp://node.example.com:11010", "udp://192.0.2.1:65535", "udp://[2001:db8::1]:443", "TCP://n.example.com:1",
    "Udp://n.example.com:1", "tcp://A.example.com:1", "tcp://a.example.com:2", "udp://a.example.com:1",
    "tcp://[fe80::1%25en0]:1", "tcp://n.example.com:01",
  ])
  func goodNodes(_ url: String) { #expect(FormRules.node(url) == nil) }

  @Test(arguments: [
    "tcp://node.example.com", "node.example.com:11010", "tcp://:11010", "tcp://node.example.com:0",
    "tcp://node.example.com:65536", "://node.example.com:1", "tcp:/node.example.com:1", "//node.example.com:11010",
    "wss://[2001:db8::1]:443", "ws://n.example.com:80", "quic://n.example.com:1", "faketcp://n.example.com:1",
    "http://n.example.com:1", "tcp://n.example.com:1/", "tcp://n.example.com:1/path", "tcp://n.example.com:1?x=1",
    "tcp://n.example.com:1?", "tcp://n.example.com:1#f", "tcp://n.example.com:1#", "tcp://u@n.example.com:1",
    "tcp://u:p@n.example.com:1", "tcp:n.example.com:1", " tcp://n.example.com:1", "tcp://n.example.com:1 ",
    "tcp://n.example.com:1\n",
  ])
  func badNodes(_ url: String) { #expect(FormRules.node(url) == .malformed) }

  @Test(arguments: [
    ("tcp://a.example.com:1", true), ("TCP://a.example.com:1", true), ("tCp://a.example.com:1", true),
    ("tcp://A.example.com:1", false), ("tcp://a.example.com:2", false), ("udp://a.example.com:1", false),
  ])
  func sameNodes(_ url: String, _ isSame: Bool) {
    var form = Fixtures.easyTierForm
    form.nodes[0].text = "tcp://a.example.com:1"
    let second = form.addNode()
    form.nodes[1].text = url
    form.check(networks: [])
    #expect(form.mistakes == (isSame ? [second: .duplicate] : [:]))
  }

  @Test(arguments: [
    "10.144.144.5/24", "10.0.0.1/31", "10.0.0.0/8", "100.64.0.1/10",
    // Polynet's own range is another one if the configuration file says so.
    "198.19.63.1/24", "198.18.0.1/15", "198.1.1.1/8", "10.200.1.1/24",
  ])
  func goodAddresses(_ address: String) { #expect(FormRules.address(address) == nil) }

  @Test(arguments: [
    ("", Mistake.missing), ("10.144.144.5", .malformed), ("fd00::1/64", .malformed),
    ("::ffff:10.0.0.1/120", .malformed), ("010.0.0.1/24", .malformed), ("10.0.0.1/24 ", .malformed),
    ("lab/24", .malformed), ("10.0.0.1/33", .prefixLength), ("10.0.0.1/32", .prefixLength),
    ("10.0.0.1/7", .prefixLength), ("0.0.0.1/8", .unusable), ("127.0.0.2/24", .unusable),
    ("169.254.1.1/16", .unusable), ("169.254.1.1/24", .unusable), ("169.1.1.1/8", .unusable),
    ("224.0.0.1/24", .unusable), ("240.0.0.1/24", .unusable),
  ])
  func badAddresses(_ address: String, _ mistake: Mistake) { #expect(FormRules.address(address) == mistake) }

  /// As in internal/config/servers_test.go.
  @Test(arguments: [
    ("https://hs.example.com", "hs.example.com"), ("http://hs.example.com:8080/x", "hs.example.com"),
    ("https://HS.Example.COM.:443", "hs.example.com"), ("UDP://Node2.example.org:11010", "node2.example.org"),
  ])
  func hosts(_ url: String, _ host: String) { #expect(FormRules.host(url) == host) }
}

// MARK: The form

@Suite struct NetworkFormTests {
  @Test func everythingIsMissingOnlyWhenItIsSent() {
    var form = NetworkForm(joining: .easyTier)
    for field in form.fields { form.check(field, networks: []) }
    #expect(form.mistakes.isEmpty)
    form.check(networks: [])
    #expect(form.fields.map { form.mistakes[$0] } == Array(repeating: .missing, count: 5))
    #expect(form.firstMistake == .name)
  }

  @Test func aFieldIsCheckedWhenTheUserLeavesIt() {
    var form = NetworkForm(joining: .easyTier)
    form.address = "10.200.0.5"
    #expect(form.mistakes.isEmpty)
    form.check(.address, networks: [])
    #expect(form.mistakes == [.address: .malformed])
  }

  @Test func aMistakeGoesAwayWithTheNextChange() {
    var form = Fixtures.easyTierForm
    form.name = "Workshop"
    form.address = "10.200.0.5"
    form.check(networks: [])
    form.address += "/"
    #expect(form.mistakes == [.name: .characters])
    form.name = "workshop"
    #expect(!form.hasMistakes)
  }

  @Test func theOtherKindKeepsWhatWasFilledIn() {
    var form = Fixtures.easyTierForm
    form.kind = .tailscale
    form.controlURL = "https://hs.example.com"
    form.kind = .easyTier
    var expected = Fixtures.workshopSettings
    expected.secret = "correct-horse"
    #expect(form.settings == .easyTier(expected))
    #expect(form.name == "workshop")
  }

  /// A mistake in a field that the user does not see would keep them from
  /// going on.
  @Test func mistakesOfTheOtherKindDoNotCount() {
    var form = Fixtures.tailscaleForm("friends")
    form.controlURL = "hs"
    form.check(networks: [])
    #expect(form.hasMistakes)
    form.kind = .easyTier
    #expect(!form.hasMistakes)
  }

  @Test func namesThatAreTaken() {
    var form = Fixtures.tailscaleForm(" corp ")
    form.check(networks: ["home", "corp"])
    #expect(form.mistakes == [.name: .taken])
  }

  @Test func spacesAndEmptyLinesAreNotSent() {
    var form = Fixtures.easyTierForm
    _ = form.addNode()
    _ = form.addNode()
    form.nodes[2].text = " udp://203.0.113.9:11010\n"
    form.address = " 10.200.0.5/24 "
    form.secret = " with spaces \n"
    form.check(networks: [])
    #expect(!form.hasMistakes)
    var expected = Fixtures.workshopSettings
    expected.nodes.append("udp://203.0.113.9:11010")
    expected.secret = " with spaces "
    #expect(form.settings == .easyTier(expected))
  }

  @Test func theLastNodeStays() {
    var form = Fixtures.easyTierForm
    form.removeNode(0)
    #expect(form.nodes.count == 1)
    _ = form.addNode()
    form.removeNode(0)
    #expect(form.nodes.map(\.id) == [1])
  }
}

// MARK: What the daemon refuses

private func invalid(_ field: String, _ reason: String) -> Problem {
  Problem(code: "invalid_config", params: ["field": field, "reason": reason])
}

@Suite struct RefusalTests {
  /// Everything that the daemon can say about a network that the user joins.
  @Test(arguments: [
    ("name", "missing", NetworkForm.Field.name, Mistake.missing), ("name", "invalid", .name, .malformed),
    ("name", "reserved_name", .name, .reserved), ("name", "duplicate", .name, .taken),
    ("name", "has_server", .name, .hidesServer), ("easytier.networkName", "missing", .networkName, .missing),
    ("easytier.networkSecret", "missing", .secret, .missing), ("easytier.peers", "missing", .node(0), .missing),
    ("easytier.peers[0]", "missing", .node(0), .missing), ("easytier.peers[1]", "invalid", .node(2), .malformed),
    ("easytier.peers[1]", "duplicate", .node(2), .duplicate), ("easytier.ipv4", "missing", .address, .missing),
    ("easytier.ipv4", "invalid", .address, .usedByPolynet),
  ])
  func easyTier(_ setting: String, _ reason: String, _ field: NetworkForm.Field, _ mistake: Mistake) {
    var form = Fixtures.easyTierForm
    // An empty line is not sent, so the daemon counts without it.
    _ = form.addNode()
    _ = form.addNode()
    form.nodes[2].text = "udp://203.0.113.9:11010"
    expectMistake(&form, setting, reason, field, mistake)
  }

  @Test(arguments: [
    ("name", "reserved_name", NetworkForm.Field.name, Mistake.reserved),
    ("tailscale.controlUrl", "invalid", .controlURL, .malformed),
  ])
  func tailscale(_ setting: String, _ reason: String, _ field: NetworkForm.Field, _ mistake: Mistake) {
    var form = Fixtures.tailscaleForm("corp")
    form.controlURL = "https://hs.example.com"
    expectMistake(&form, setting, reason, field, mistake)
  }

  private func expectMistake(
    _ form: inout NetworkForm, _ setting: String, _ reason: String, _ field: NetworkForm.Field, _ mistake: Mistake
  ) {
    // The new network comes after those that are there.
    form.refuse(.refused([invalid("networks[2].\(setting)", reason)]), networks: ["home", "lab"])
    #expect(form.mistakes == [field: mistake])
    #expect(form.failure == nil)
    #expect(mistake.text(in: field, of: form).key != "errorUnknown")
  }

  @Test(arguments: [
    (NetworkSettings.tailscale(TailscaleSettings()), "networks[1].tailscale.hostname"),
    (.easyTier(Fixtures.workshopSettings), "networks[1].easytier.hostname"),
  ])
  func hostNames(_ settings: NetworkSettings, _ path: String) {
    var form = NetworkForm(changing: "lab", settings)
    form.refuse(.refused([invalid(path, "invalid")]), networks: ["home", "lab"])
    #expect(form.mistakes == [.hostName: .malformed])
  }

  @Test func aNameThatIsTaken() {
    var form = Fixtures.tailscaleForm("friends")
    form.refuse(.refused([Problem(code: "network_exists", params: ["network": "friends"])]), networks: [])
    #expect(form.mistakes == [.name: .taken])
  }

  /// The daemon says that about the name of the other network, but the user can
  /// only change the server that they have just entered.
  @Test func aServerInTheDomainOfAnotherNetwork() {
    let error = DaemonError.refused([invalid("networks[1].name", "has_server")])
    var tailnet = Fixtures.tailscaleForm("friends")
    tailnet.controlURL = "https://hs.lab"
    tailnet.refuse(error, networks: ["home", "lab"])
    #expect(tailnet.mistakes == [.controlURL: .inNetwork("lab")])

    var easyTier = Fixtures.easyTierForm
    _ = easyTier.addNode()
    easyTier.nodes[1].text = "tcp://node.LAB:11010"
    easyTier.refuse(error, networks: ["home", "lab"])
    #expect(easyTier.mistakes == [.node(1): .inNetwork("lab")])

    var settings = NetworkForm(changing: "lab", .easyTier(Fixtures.workshopSettings))
    settings.nodes[0].text = "tcp://node.lab:11010"
    settings.refuse(error, networks: ["home", "lab"])
    #expect(settings.mistakes == [.node(0): .inNetwork("lab")])
  }

  /// Another control server may be the way out.
  @Test func theNameIsFineAgainAfterAnotherServer() {
    var form = Fixtures.tailscaleForm("friends")
    form.controlURL = "https://hs.friends"
    form.refuse(.refused([invalid("networks[0].name", "has_server")]), networks: [])
    form.controlURL = "https://hs.example.com"
    #expect(!form.hasMistakes)
  }

  @Test func mistakesOfOtherNetworksAreNotTheUsers() {
    var form = Fixtures.easyTierForm
    let problem = invalid("networks[0].easytier.ipv4", "invalid")
    form.refuse(.refused([problem]), networks: ["lab"])
    #expect(!form.hasMistakes)
    #expect(form.failure == .refused([problem]))
  }

  @Test func whatIsAboutNoFieldGoesAwayWithTheNextChange() {
    var form = Fixtures.tailscaleForm("friends")
    form.refuse(.unreachable, networks: [])
    #expect(form.failure == .unreachable)
    #expect(!form.hasMistakes)
    form.name += "s"
    #expect(form.failure == nil)
  }

  @Test func newReasonsShowTheCode() {
    var form = Fixtures.easyTierForm
    form.refuse(.refused([invalid("networks[0].easytier.ipv4", "too_blue")]), networks: [])
    let text = form.mistakes[.address].map { String(localized: $0.text(in: .address, of: form)) }
    #expect(text?.contains("too_blue") == true)
    #expect(text?.contains("invalid_config") == true)
  }
}

/// Every code that an operation can fail with, and every reason.
@Suite struct ErrorTextTests {
  @Test(arguments: [
    "permission_denied", "network_not_found", "network_exists", "login_not_supported", "network_paused",
    "network_not_connected", "network_start_failed", "login_failed",
  ])
  func codes(_ code: String) {
    let text = Problem(code: code, params: ["network": "friends", "detail": "out of paper"]).text
    #expect(text.key != "errorUnknown")
  }

  @Test(arguments: [
    "syntax", "unknown_field", "wrong_type", "missing", "invalid", "duplicate", "reserved_name", "has_server",
    "kind_count", "other_kind",
  ])
  func reasons(_ reason: String) {
    #expect(invalid("networks[0].easytier.ipv4", reason).text.key != "errorUnknown")
  }

  @Test func newCodesAreShownAsTheyAre() {
    let text = String(localized: Problem(code: "out_of_ink", params: ["network": "friends", "color": "blue"]).text)
    #expect(text.contains("out_of_ink color=blue network=friends"))
  }

  @Test func errorsHaveTheTextOfTheFirstProblem() {
    let problems = [Problem(code: "network_paused", params: ["network": "friends"]), Problem(code: "out_of_ink")]
    #expect(DaemonError.refused(problems).text.key == "problemNetworkPaused")
    #expect(DaemonError.unreachable.text.key == "errorUnreachable")
  }

  /// A name in a network that is not connected cannot be looked up, and trying
  /// again does not help.
  @Test(arguments: [
    (DaemonError.refused([Problem(code: "network_paused", params: ["network": "lab"])]), L10n.problemNetworkPaused(network: "lab")),
    (.refused([Problem(code: "network_not_connected", params: ["network": "lab"])]), L10n.problemNetworkNotConnected(network: "lab")),
    (.refused([Problem(code: "out_of_ink")]), L10n.searchFailedMessage), (.unreachable, L10n.searchFailedMessage),
    (.failed("internalError: no"), L10n.searchFailedMessage),
  ])
  func whyANameCannotBeLookedUp(_ error: DaemonError, _ text: LocalizedStringResource) {
    #expect(error.lookUpText == text)
  }
}

/// The password is only where it has to be.
@Suite struct SecretTests {
  private static let secret = "correct-horse"

  private func expectHidden(_ value: some Any) {
    var dumped = ""
    dump(value, to: &dumped)
    for text in [String(describing: value), String(reflecting: value), "\(value)", dumped] {
      #expect(!text.contains(Self.secret))
    }
  }

  @Test func isInNoDescription() {
    let form = Fixtures.easyTierForm
    guard case .easyTier(let settings) = form.settings else { return #expect(Bool(false)) }
    #expect(settings.secret == Self.secret)
    expectHidden(form)
    expectHidden(Optional(form))
    expectHidden(settings)
    expectHidden(form.settings)
    expectHidden(["workshop": form.settings])
  }

  @MainActor @Test func isInNoDescriptionOfWhatHoldsTheForm() {
    let joining = Joining(Fixtures.easyTierForm)
    expectHidden(joining)
    let service = Service(
      store: AppStore(daemon: FakeDaemon()), manager: FakeServiceManager(), bundledVersion: "v0.2.0")
    service.joining = joining
    expectHidden(service)
    let editor = SettingsEditor(network: "workshop")
    editor.show(.easyTier(Fixtures.workshopSettings), defaultHostName: "my-mac")
    editor.form?.secret = Self.secret
    expectHidden(editor)
  }

  @Test(arguments: ["missing", "invalid", "duplicate", "too_blue"])
  func isInNoErrorText(_ reason: String) {
    var form = Fixtures.easyTierForm
    form.refuse(.refused([invalid("networks[0].easytier.networkSecret", reason)]), networks: [])
    for (field, mistake) in form.mistakes {
      #expect(!String(localized: mistake.text(in: field, of: form)).contains(Self.secret))
    }
    #expect(form.mistakes[.secret] != nil)
  }
}

// MARK: A daemon with a script

/// Does what the test tells it, and remembers what it was asked.
private final class ScriptedDaemon: Daemon {
  private struct State {
    var status: DaemonStatus
    var settings: [Network.ID: NetworkSettings] = [:]
    var watchers: [Int: AsyncThrowingStream<DaemonStatus, any Error>.Continuation] = [:]
    var watcherCount = 0
    var isRunning = true
    var calls: [String] = []
    var errors: [String: DaemonError] = [:]
    var held: Set<String> = []
  }

  private let state: Mutex<State>

  init(_ networks: [Network] = [], settings: [Network.ID: NetworkSettings] = [:]) {
    state = Mutex(State(status: Fixtures.status(networks), settings: settings))
  }

  // MARK: The script

  var calls: [String] { state.withLock { $0.calls } }
  func settings(of network: Network.ID) -> NetworkSettings? { state.withLock { $0.settings[network] } }
  func fail(_ call: String, with error: DaemonError?) { state.withLock { $0.errors[call] = error } }

  /// The call gets no answer until release.
  func hold(_ call: String) { state.withLock { _ = $0.held.insert(call) } }
  func release(_ call: String) { state.withLock { _ = $0.held.remove(call) } }

  func change(_ change: (inout DaemonStatus) -> Void) {
    state.withLock {
      change(&$0.status)
      for watcher in $0.watchers.values { watcher.yield($0.status) }
    }
  }

  func change(_ network: Network.ID, _ change: (inout Network) -> Void) {
    self.change { status in
      if let index = status.networks.firstIndex(where: { $0.id == network }) { change(&status.networks[index]) }
    }
  }

  /// Changes something that nobody has heard of yet. Who asks from now on does.
  func changeQuietly(_ change: (inout DaemonStatus) -> Void) { state.withLock { change(&$0.status) } }

  func stop() {
    state.withLock {
      $0.isRunning = false
      for watcher in $0.watchers.values { watcher.finish(throwing: DaemonError.unreachable) }
      $0.watchers = [:]
    }
  }

  /// A daemon that starts knows nothing of the logins before.
  func start() {
    state.withLock {
      $0.isRunning = true
      $0.status.startedAt += 60
      for index in $0.status.networks.indices { $0.status.networks[index].loginURL = nil }
    }
  }

  // MARK: What the app asks

  private func call(_ name: String, _ network: Network.ID, _ change: (inout State) -> Void) async throws {
    state.withLock { $0.calls.append("\(name) \(network)") }
    while state.withLock({ $0.held.contains(name) }) { try? await Task.sleep(for: .milliseconds(1)) }
    try state.withLock {
      guard $0.isRunning else { throw DaemonError.unreachable }
      if let error = $0.errors[name] { throw error }
      change(&$0)
      for watcher in $0.watchers.values { watcher.yield($0.status) }
    }
  }

  func watchStatus() -> AsyncThrowingStream<DaemonStatus, any Error> {
    AsyncThrowingStream { continuation in
      state.withLock {
        guard $0.isRunning else { return continuation.finish(throwing: DaemonError.unreachable) }
        $0.watcherCount += 1
        let id = $0.watcherCount
        $0.watchers[id] = continuation
        continuation.yield($0.status)
      }
    }
  }

  func add(network: String, settings: NetworkSettings) async throws {
    try await call("add", network) {
      $0.settings[network] = settings
      let isTailnet = if case .tailscale = settings { true } else { false }
      $0.status.networks.append(
        Network(
          name: network, kind: isTailnet ? .tailscale : .easyTier, state: isTailnet ? .needsLogin : .connecting))
    }
  }

  func remove(network: String) async throws {
    try await call("remove", network) { state in state.status.networks.removeAll { $0.id == network } }
  }

  func login(network: String) async throws {
    try await call("login", network) { state in
      guard let index = state.status.networks.firstIndex(where: { $0.id == network }) else { return }
      state.status.networks[index].loginURL = nil
      state.status.networks[index].problems.removeAll { $0.code == "login_failed" }
    }
  }

  func settings(network: String) async throws -> (settings: NetworkSettings, defaultHostName: String) {
    try await call("settings", network) { _ in }
    return (settings(of: network) ?? .tailscale(TailscaleSettings()), "my-mac")
  }

  func update(network: String, settings: NetworkSettings) async throws {
    try await call("update", network) { $0.settings[network] = settings }
  }

  func watchTraffic() -> AsyncThrowingStream<Traffic, any Error> { AsyncThrowingStream { _ in } }
  func ping(device: Device.ID, network: String) async throws -> Duration? { nil }
  func resolve(_ query: String) async throws -> [Destination] { [] }
  func logout(network: String) async throws {}
  func setPaused(_ paused: Bool, network: String) async throws {}
  func setInbound(_ allowed: Bool, network: String) async throws {}
  func replaceDaemon(with program: SignedProgram) async throws {}
}

/// Remembers what it was told to open.
@MainActor
private final class Browser {
  var opened: [URL] = []
  var isThere = true

  func open(_ url: URL) -> Bool {
    opened.append(url)
    return isThere
  }
}

extension Login.Pace {
  /// Nothing happens by itself, but what has to be waited for is quick.
  fileprivate static var test: Login.Pace {
    var pace = Login.Pace()
    pace.link = .seconds(600)
    pace.connection = .seconds(600)
    pace.success = .milliseconds(1)
    pace.retry = .milliseconds(1)
    return pace
  }
}

private let page = Fixtures.loginPage
private let newPage = URL(string: "https://login.tailscale.com/a/5e6f7a8b")!
private let loginFailed = Problem(code: "login_failed", params: ["network": "friends", "detail": "not today"])

private func tailnet(_ state: Network.State = .needsLogin, problems: [Problem] = [], loginURL: URL? = nil) -> Network {
  Network(name: "friends", kind: .tailscale, state: state, loginURL: loginURL, problems: problems)
}

// MARK: Logging in

@MainActor
@Suite(.timeLimit(.minutes(1))) struct LoginTests {
  private let browser = Browser()

  private func start(_ login: Login, _ daemon: ScriptedDaemon) -> Task<Bool, Never> {
    Task { await login.run(daemon, open: browser.open) }
  }

  @Test func fromThePageToTheConnection() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    #expect(login.phase == .preparing(.usual))

    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    // Other news change nothing.
    daemon.change { $0.networks.append(Fixtures.lab) }
    try await Task.sleep(for: .milliseconds(20))
    #expect(login.phase == .waiting(page, .opened))
    daemon.change("friends") {
      $0.loginURL = nil
      $0.state = .connecting
    }
    try await eventually { login.phase == .connecting }
    daemon.change("friends") { $0.state = .connected }
    #expect(await running.value)
    #expect(login.phase == .connected)
    #expect(browser.opened == [page])
    #expect(daemon.calls == ["login friends"])
  }

  /// The page of the network says what to wait for.
  @Test func awaitingApprovalIsTheEnd() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    daemon.change("friends") {
      $0.loginURL = nil
      $0.state = .connecting
      $0.problems = [Problem(code: Problem.needsApproval)]
    }
    #expect(await running.value)
    #expect(login.phase != .connected)
  }

  /// A login that has expired is why the user logs in, not how that ends.
  @Test func onlyThisLoginCanFail() async throws {
    let expired = Problem(code: Problem.loginExpired)
    let daemon = ScriptedDaemon([tailnet(problems: [expired, loginFailed], loginURL: page)])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = newPage }
    try await eventually { login.phase == .waiting(newPage, .opened) }
    #expect(browser.opened == [newPage])

    daemon.change("friends") {
      $0.loginURL = nil
      $0.problems = [expired, loginFailed]
    }
    try await eventually { login.phase == .failed(.refused([loginFailed])) }

    login.retry()
    try await eventually { daemon.calls == ["login friends", "login friends"] }
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    login.cancel()
    #expect(await running.value == false)
  }

  /// The user may be away, and would come back to many pages.
  @Test func aNewPageDoesNotOpenByItself() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    daemon.change("friends") { $0.loginURL = newPage }
    try await eventually { login.phase == .waiting(newPage, .replaced) }
    #expect(browser.opened == [page])
    login.reopen(with: browser.open)
    #expect(login.phase == .waiting(newPage, .opened))
    #expect(browser.opened == [page, newPage])
    login.cancel()
    #expect(await running.value == false)
  }

  @Test func aNewDaemonIsAskedAgain() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    daemon.stop()
    try await eventually { login.phase == .interrupted }
    daemon.start()
    try await eventually { daemon.calls == ["login friends", "login friends"] }
    daemon.change("friends") { $0.loginURL = newPage }
    try await eventually { login.phase == .waiting(newPage, .replaced) }
    daemon.change("friends") { $0.state = .connected }
    #expect(await running.value)
    #expect(browser.opened == [page])
  }

  @Test func aBrowserThatDoesNotOpen() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    browser.isThere = false
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .notOpened) }
    login.cancel()
    #expect(await running.value == false)
  }

  @Test func aControlServerThatDoesNotAnswer() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    var pace = Login.Pace.test
    pace.link = .milliseconds(20)
    let login = Login(network: "friends", pace: pace)
    let running = start(login, daemon)
    try await eventually { login.phase == .preparing(.long) }
    // It may still answer.
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    login.cancel()
    #expect(await running.value == false)
  }

  /// Then it is not the control server that does not answer.
  @Test func aMacThatIsOffline() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    daemon.change { $0.isOffline = true }
    var pace = Login.Pace.test
    pace.link = .milliseconds(20)
    let login = Login(network: "friends", pace: pace)
    let running = start(login, daemon)
    try await eventually { login.phase == .preparing(.offline) }
    try await Task.sleep(for: .milliseconds(60))
    #expect(login.phase == .preparing(.offline))
    daemon.change { $0.isOffline = false }
    try await eventually { login.phase == .preparing(.usual) }
    login.cancel()
    #expect(await running.value == false)
  }

  /// The page of the network says why it does not connect.
  @Test func aConnectionThatTakesLong() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    var pace = Login.Pace.test
    pace.connection = .milliseconds(20)
    let login = Login(network: "friends", pace: pace)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = page }
    try await eventually { login.phase == .waiting(page, .opened) }
    daemon.change("friends") {
      $0.loginURL = nil
      $0.state = .connecting
    }
    #expect(await running.value)
  }

  @Test func aDaemonThatRefuses() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let error = DaemonError.refused([Problem(code: "permission_denied")])
    daemon.fail("login", with: error)
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { login.phase == .failed(error) }
    daemon.fail("login", with: nil)
    login.retry()
    try await eventually { login.phase == .preparing(.usual) }
    login.cancel()
    #expect(await running.value == false)
    #expect(daemon.calls == ["login friends", "login friends"])
  }

  @Test func aNetworkThatIsRemovedMeanwhile() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change { $0.networks = [] }
    try await eventually {
      login.phase == .failed(.refused([Problem(code: "network_not_found", params: ["network": "friends"])]))
    }
    login.cancel()
    #expect(await running.value == false)
  }

  @Test func aNetworkStaysWhenTheUserCancels() async throws {
    let daemon = ScriptedDaemon([tailnet()])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    login.cancel()
    #expect(await running.value == false)
    #expect(daemon.calls == ["login friends"])
  }

  @Test(arguments: [
    ("https://login.tailscale.com/a/1a2b3c4d", "", true), ("HTTPS://hs.example.com/a", "http://hs.example.com", true),
    ("http://hs.example.com/a", "http://hs.example.com:8080", true), ("http://hs.example.com/a", "HTTP://hs.lan", true),
    ("http://hs.example.com/a", "", false), ("http://hs.example.com/a", "https://hs.example.com", false),
    ("file:///Applications/Calculator.app", "http://hs.example.com", false), ("javascript:alert(1)", "", false),
    ("ssh://hs.example.com", "", false), ("x-apple.systempreferences:com.apple.preference", "", false),
    ("https:", "", false), ("https:///a", "", false),
  ])
  func links(_ link: String, _ controlURL: String, _ isFine: Bool) throws {
    #expect(Login.mayOpen(try #require(URL(string: link)), controlURL: controlURL) == isFine)
  }

  @Test(arguments: ["file:///Applications/Calculator.app", "http://hs.example.com/a", "ssh://hs.example.com"])
  func otherLinksAreNotOpened(_ link: String) async throws {
    let url = try #require(URL(string: link))
    let daemon = ScriptedDaemon([tailnet()], settings: ["friends": .tailscale(TailscaleSettings())])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = url }
    try await eventually { login.phase == .unsafeLink(url) }
    login.reopen(with: browser.open)
    #expect(browser.opened.isEmpty)
    login.cancel()
    #expect(await running.value == false)
  }

  /// When the user logs in to a network that is there already, only the daemon
  /// knows the control server.
  @Test func aControlServerWithoutHTTPS() async throws {
    let url = try #require(URL(string: "http://hs.example.com/a"))
    let settings = TailscaleSettings(controlURL: "http://hs.example.com")
    let daemon = ScriptedDaemon([tailnet()], settings: ["friends": .tailscale(settings)])
    let login = Login(network: "friends", pace: .test)
    let running = start(login, daemon)
    try await eventually { daemon.calls == ["login friends"] }
    daemon.change("friends") { $0.loginURL = url }
    try await eventually { login.phase == .waiting(url, .opened) }
    login.cancel()
    #expect(await running.value == false)
  }
}

// MARK: Joining

@MainActor
@Suite(.timeLimit(.minutes(1))) struct JoiningTests {
  private let browser = Browser()

  /// Submits the form to a daemon that has these networks, and does something
  /// meanwhile. Returns how it ended.
  private func submit(
    _ joining: Joining, to daemon: ScriptedDaemon, meanwhile: () async throws -> Void = {}
  ) async throws -> Joining.Outcome {
    let store = AppStore(daemon: daemon, retryDelay: .milliseconds(1))
    let following = Task { await store.run() }
    defer { following.cancel() }
    try await eventually { store.status != nil }
    let service = Service(store: store, manager: FakeServiceManager(), bundledVersion: "v0.2.0")
    let running = Task { await joining.submit(to: store, with: service, open: browser.open) }
    try await meanwhile()
    let outcome = await running.value
    if case .joined(let network) = outcome { #expect(store.networks.contains(network)) }
    return outcome
  }

  @Test func aTailnet() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    var form = Fixtures.tailscaleForm("friends")
    form.controlURL = "http://hs.example.com"
    let link = URL(string: "http://hs.example.com/a/1")!
    let outcome = try await submit(Joining(form, pace: .test), to: daemon) {
      try await eventually { daemon.calls.last == "login friends" }
      daemon.change("friends") { $0.loginURL = link }
      try await eventually { !browser.opened.isEmpty }
      daemon.change("friends") { $0.state = .connected }
    }
    #expect(outcome == .joined("friends"))
    #expect(browser.opened == [link])
    #expect(daemon.calls == ["add friends", "login friends"])
    #expect(daemon.settings(of: "friends") == .tailscale(TailscaleSettings(controlURL: "http://hs.example.com")))
  }

  @Test func anEasyTierNetwork() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    let joining = Joining(Fixtures.easyTierForm, pace: .test)
    #expect(try await submit(joining, to: daemon) == .joined("workshop"))
    #expect(daemon.calls == ["add workshop"])
    var expected = Fixtures.workshopSettings
    expected.secret = "correct-horse"
    #expect(daemon.settings(of: "workshop") == .easyTier(expected))
    #expect(joining.form.secret.isEmpty)
  }

  @Test func aFormWithAMistakeIsNotSent() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    let joining = Joining(Fixtures.tailscaleForm("home"), pace: .test)
    #expect(try await submit(joining, to: daemon) == .refused)
    #expect(joining.form.mistakes == [.name: .taken])
    #expect(daemon.calls.isEmpty)
  }

  /// Everything is still there, so the user only has to change what is wrong.
  @Test func aFormThatTheDaemonRefuses() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    daemon.fail("add", with: .refused([invalid("networks[1].easytier.ipv4", "invalid")]))
    let joining = Joining(Fixtures.easyTierForm, pace: .test)
    #expect(try await submit(joining, to: daemon) == .refused)
    #expect(joining.form.mistakes == [.address: .usedByPolynet])
    #expect(joining.form.secret == "correct-horse")
    guard case .form = joining.step else { return #expect(Bool(false), "the form does not come back") }

    daemon.fail("add", with: nil)
    joining.form.address = "10.201.0.5/24"
    #expect(try await submit(joining, to: daemon) == .joined("workshop"))
  }

  @Test func nothingIsLeftAfterCancelling() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    let joining = Joining(Fixtures.tailscaleForm("friends"), pace: .test)
    let outcome = try await submit(joining, to: daemon) {
      try await eventually { daemon.calls.last == "login friends" }
      daemon.change("friends") { $0.loginURL = page }
      try await eventually { !browser.opened.isEmpty }
      joining.cancel()
    }
    #expect(outcome == .cancelled(nil))
    #expect(daemon.calls == ["add friends", "login friends", "remove friends"])
  }

  /// The daemon is still adding the network, so there is nothing to remove yet.
  @Test func cancellingEarly() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    daemon.hold("add")
    let joining = Joining(Fixtures.tailscaleForm("friends"), pace: .test)
    let outcome = try await submit(joining, to: daemon) {
      try await eventually { daemon.calls == ["add friends"] }
      joining.cancel()
      daemon.release("add")
    }
    #expect(outcome == .cancelled(nil))
    #expect(daemon.calls == ["add friends", "remove friends"])
  }

  /// The tailnet has this Mac now, so the network stays.
  @Test func cancellingAtTheMomentOfTheLogin() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    let joining = Joining(Fixtures.tailscaleForm("friends"), pace: .test)
    let outcome = try await submit(joining, to: daemon) {
      try await eventually { daemon.calls.last == "login friends" }
      daemon.change("friends") { $0.loginURL = page }
      try await eventually { !browser.opened.isEmpty }
      // The app does not know yet that the user is done.
      daemon.changeQuietly { $0.networks[1].state = .connected }
      joining.cancel()
    }
    #expect(outcome == .joined("friends"))
    #expect(daemon.calls == ["add friends", "login friends"])
  }

  @Test func aNetworkThatCannotBeRemoved() async throws {
    let daemon = ScriptedDaemon([Fixtures.home])
    daemon.fail("remove", with: .failed("disk full"))
    let joining = Joining(Fixtures.tailscaleForm("friends"), pace: .test)
    let outcome = try await submit(joining, to: daemon) {
      try await eventually { daemon.calls.last == "login friends" }
      joining.cancel()
    }
    #expect(outcome == .cancelled(.failed("disk full")))
  }
}

// MARK: Settings

@MainActor
@Suite(.timeLimit(.minutes(1))) struct SettingsEditorTests {
  private func open(
    _ network: Network, _ settings: NetworkSettings
  ) async -> (SettingsEditor, ScriptedDaemon, AppStore) {
    let daemon = ScriptedDaemon([Fixtures.home, Fixtures.workshop], settings: [network.id: settings])
    let editor = SettingsEditor(network: network.id)
    await editor.load(from: daemon)
    let status = Fixtures.status([Fixtures.home, Fixtures.workshop])
    return (editor, daemon, AppStore(daemon: daemon, connection: .connected(status)))
  }

  @Test func nothingToSave() async {
    let (editor, daemon, store) = await open(Fixtures.home, .tailscale(TailscaleSettings(hostName: "my-mac")))
    #expect(!editor.canSave)
    #expect(await !editor.save(to: store))
    editor.form?.hostName = "workshop-mac"
    #expect(editor.canSave)
    editor.form?.hostName = "my-mac"
    #expect(!editor.canSave)
    #expect(daemon.calls == ["settings home"])
  }

  @Test func whatTheUserDoesNotSeeStays() async {
    var settings = Fixtures.workshopSettings
    settings.publicRoutes = ["203.0.113.0/24"]
    let (editor, daemon, store) = await open(Fixtures.workshop, .easyTier(settings))
    editor.form?.address = "10.200.0.6/24"
    #expect(await editor.save(to: store))
    settings.address = "10.200.0.6/24"
    // An empty password means the same one as before.
    #expect(settings.secret.isEmpty)
    #expect(daemon.settings(of: "workshop") == .easyTier(settings))
    #expect(!editor.changesTailnet)
  }

  @Test func aNewPassword() async {
    let (editor, daemon, store) = await open(Fixtures.workshop, .easyTier(Fixtures.workshopSettings))
    editor.form?.secret = "battery-staple"
    #expect(editor.canSave)
    #expect(await editor.save(to: store))
    var expected = Fixtures.workshopSettings
    expected.secret = "battery-staple"
    #expect(daemon.settings(of: "workshop") == .easyTier(expected))
    #expect(editor.form?.secret == "")
  }

  @Test func anotherControlServerIsAnotherTailnet() async {
    let (editor, daemon, store) = await open(Fixtures.home, .tailscale(TailscaleSettings()))
    #expect(!editor.changesTailnet)
    editor.form?.controlURL = "https://hs.example.com"
    #expect(await editor.save(to: store))
    #expect(editor.changesTailnet)
    #expect(daemon.settings(of: "home") == .tailscale(TailscaleSettings(controlURL: "https://hs.example.com")))
  }

  @Test(arguments: ["https://HS.example.com", "https://hs.example.com/"])
  func theSameControlServerInAnotherWay(_ url: String) async {
    let (editor, _, _) = await open(
      Fixtures.home, .tailscale(TailscaleSettings(controlURL: "https://hs.example.com")))
    editor.form?.controlURL = url
    #expect(!editor.changesTailnet)
  }

  /// Logging out of the old tailnet can take the daemon some seconds.
  @Test func savingTakesTime() async throws {
    let (editor, daemon, store) = await open(Fixtures.home, .tailscale(TailscaleSettings()))
    editor.form?.controlURL = "https://hs.example.com"
    daemon.hold("update")
    let saving = Task { await editor.save(to: store) }
    try await eventually { daemon.calls.last == "update home" }
    #expect(editor.isSaving)
    #expect(!editor.canSave)
    #expect(await !editor.save(to: store))
    daemon.release("update")
    #expect(await saving.value)
    #expect(daemon.calls == ["settings home", "update home"])
  }

  @Test func aMistakeIsNotSent() async {
    let (editor, daemon, store) = await open(Fixtures.workshop, .easyTier(Fixtures.workshopSettings))
    editor.form?.nodes[0].text = "node.example.com"
    #expect(await !editor.save(to: store))
    #expect(editor.form?.mistakes == [.node(0): .malformed])
    #expect(!editor.canSave)
    #expect(daemon.calls == ["settings workshop"])
  }

  @Test func whatTheDaemonRefuses() async {
    let (editor, daemon, store) = await open(Fixtures.workshop, .easyTier(Fixtures.workshopSettings))
    daemon.fail("update", with: .refused([invalid("networks[1].easytier.ipv4", "invalid")]))
    editor.form?.address = "198.19.0.5/24"
    #expect(await !editor.save(to: store))
    #expect(editor.form?.mistakes == [.address: .usedByPolynet])
    #expect(!editor.isSaving)
  }

  @Test func settingsThatCannotBeRead() async {
    let daemon = ScriptedDaemon([Fixtures.home])
    daemon.fail("settings", with: .failed("no answer"))
    let editor = SettingsEditor(network: "home")
    await editor.load(from: daemon)
    #expect(editor.form == nil)
    #expect(editor.failure == .failed("no answer"))
    daemon.fail("settings", with: nil)
    await editor.load(from: daemon)
    #expect(editor.form?.fields == [.controlURL, .hostName])
    #expect(editor.defaultHostName == "my-mac")
    #expect(editor.failure == nil)
  }
}
