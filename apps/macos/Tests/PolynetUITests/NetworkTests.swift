import Foundation
import PolynetFixtures
import PolynetModel
import Testing

@testable import PolynetUI

private typealias Other = Fixtures.Other

@Suite struct TrafficHourTests {
  private func network(_ minutes: [Bytes]) -> Traffic.Network { .init(total: Bytes(), minutes: minutes) }

  @Test func aShortHourEndsNow() {
    let hour = TrafficHour([network([Bytes(sent: 1, received: 2), Bytes(sent: 3, received: 4)])])
    #expect(hour.minutes.count == 60)
    #expect(hour.minutes[..<58].allSatisfy { $0 == Bytes() })
    #expect(hour.minutes[58...] == [Bytes(sent: 1, received: 2), Bytes(sent: 3, received: 4)])
  }

  @Test func ofMoreThanAnHourTheLastCounts() {
    let hour = TrafficHour([network((1...61).map { Bytes(received: $0) })])
    #expect(hour.minutes.count == 60)
    #expect(hour.minutes.first == Bytes(received: 2))
    #expect(hour.minutes.last == Bytes(received: 61))
  }

  /// One was added later, so it has fewer minutes. Both end now.
  @Test func networksAreAdded() {
    let hour = TrafficHour([
      network(Array(repeating: Bytes(sent: 1, received: 10), count: 60)), network([Bytes(sent: 5, received: 7)]),
    ])
    #expect(hour.minutes[0] == Bytes(sent: 1, received: 10))
    #expect(hour.minutes[58] == Bytes(sent: 1, received: 10))
    #expect(hour.minutes[59] == Bytes(sent: 6, received: 17))
    #expect(hour.total == Bytes(sent: 65, received: 607))
    #expect(hour.highest == 23)
  }

  @Test(arguments: [[], [Traffic.Network(total: Bytes(sent: 9, received: 9), minutes: [Bytes(), Bytes()])]])
  func nothing(_ networks: [Traffic.Network]) {
    let hour = TrafficHour(networks)
    #expect(hour.minutes == Array(repeating: Bytes(), count: 60))
    #expect(hour.total == Bytes())
    #expect(hour.highest == 0)
    #expect(hour.bar(Bytes(), in: 70, top: hour.top) == (0, 0))
  }

  @Test(
    arguments: [
      (0, 1000), (1, 1000), (1000, 1000), (1001, 2000), (5_000_000, 5_000_000), (5_000_001, 6_000_000),
      (56_000_000, 60_000_000), (61_000_000, 80_000_000), (81_000_000, 100_000_000), (100_000_000, 100_000_000),
      (100_000_001, 200_000_000), (7_300_000_000, 8_000_000_000),
    ] as [(UInt64, Double)])
  func top(_ highest: UInt64, _ top: Double) {
    // Both directions count.
    #expect(TrafficHour([network([Bytes(sent: highest / 2, received: highest - highest / 2)])]).top == top)
  }

  @Test func barsArePartsOfTheTop() {
    let minute = Bytes(sent: 10_000_000, received: 30_000_000)
    let hour = TrafficHour([network([minute])])
    let bar = hour.bar(minute, in: 80, top: hour.top)
    #expect(bar.received == 60)
    #expect(bar.sent == 20)
  }

  @Test func aLittleTrafficCanBeSeen() {
    let little = Bytes(sent: 1, received: 1)
    let hour = TrafficHour([network([little, Bytes(received: 40_000_000)])])
    let bar = hour.bar(little, in: 70, top: hour.top)
    #expect(bar.received == 0.75)
    #expect(bar.sent == 0.75)
  }
}

@Test(arguments: [
  (Fixtures.home, NetworkContent.details),
  (Other.labPaused, .paused),
  (Other.workshopConnecting, .connecting),
  (Other.corpLoggedOut, .needsLogin),
  (Other.corpLoginExpired, .loginExpired),
  (
    Other.corpLoginFailed,
    .loginFailed(detail: "register request: http 401: invalid key: unable to validate API key")
  ),
  (Other.friendsNeedsApproval, .needsApproval),
  (Other.workshopCannotConnect, .cannotConnect),
  (Other.workshopFakeIP, .fakeIP(.init(host: "node.example.com", address: "198.18.0.5"))),
  // The devices stay.
  (Other.corpServersLost, .detailsWithoutServers(nil)),
  (Other.corpServersFakeIP, .detailsWithoutServers(.init(host: "controlplane.example.com", address: "198.18.0.7"))),
  (
    Other.workshopFailed,
    .startFailed(
      detail: "easytier: starting the instance: listen tcp 0.0.0.0:11010: bind: address already in use")
  ),
])
func contentOfANetworkPage(_ network: Network, _ content: NetworkContent) {
  #expect(NetworkContent(network, isOffline: false) == content)
}

/// The second attempt after the login expired: the refusal says more.
@Test func aFailedLoginIsShownBeforeAnExpiredOne() {
  var network = Other.corpLoginFailed
  network.problems.insert(Problem(code: Problem.loginExpired), at: 0)
  #expect(NetworkContent(network, isOffline: false) != .loginExpired)
}

@Test(arguments: [
  (Fixtures.offline.networks[0], NetworkContent.offline), (Other.workshopConnecting, .offline),
  (Other.workshopCannotConnect, .offline), (Other.workshopFakeIP, .offline),
  // These would not connect even if this Mac were online.
  (Other.labPaused, .paused), (Other.corpLoggedOut, .needsLogin), (Other.friendsNeedsApproval, .needsApproval),
])
func contentWithoutANetworkConnection(_ network: Network, _ content: NetworkContent) {
  #expect(NetworkContent(network.reconnecting(true), isOffline: true) == content)
}

/// The status is the last one from before the update.
@Test(arguments: [
  (Fixtures.home, Network.Condition.connecting), (Other.corpServersLost, .connecting),
  (Other.workshopConnecting, .connecting), (Other.workshopCannotConnect, .connecting), (Other.labPaused, .paused),
  (Other.corpLoggedOut, .needsLogin), (Other.friendsNeedsApproval, .needsApproval), (Other.workshopFailed, .failed),
])
func conditionDuringAnUpdate(_ network: Network, _ condition: Network.Condition) {
  #expect(network.reconnecting(true).condition == condition)
  #expect(network.reconnecting(false) == network)
}

@Suite struct HeadlineTests {
  private func headline(_ networks: [Network], isOffline: Bool = false, isUpdating: Bool = false) -> Headline {
    var status = Fixtures.status(networks)
    status.isOffline = isOffline
    return Headline(status, isUpdating: isUpdating)
  }

  private func expect(
    _ headline: Headline, _ title: Headline.Title, _ detail: Headline.Detail,
    sourceLocation: SourceLocation = #_sourceLocation
  ) {
    #expect(headline.title == title, sourceLocation: sourceLocation)
    #expect(headline.detail == detail, sourceLocation: sourceLocation)
  }

  @Test func allIsWell() {
    let all = headline([Fixtures.home, Fixtures.corp, Fixtures.lab])
    expect(all, .connected(count: 3), .devices(online: 11, offline: 1))
    #expect(all.connected == 3)
    #expect(all.dots == [true, true, true])
  }

  @Test func someArePaused() {
    var second = Other.labPaused
    second.name = "workshop"
    expect(
      headline([Fixtures.home, Fixtures.corp, Other.labPaused]), .connected(count: 2),
      .paused(network: "lab", online: 8))
    expect(
      headline([Fixtures.home, Other.labPaused, second]), .connected(count: 1), .severalPaused(count: 2, online: 3))
    expect(headline([Other.labPaused, second]), .allPaused, .allPaused)
    // Being online would not change anything.
    expect(headline([Other.labPaused], isOffline: true), .allPaused, .allPaused)
  }

  @Test(arguments: [
    (Other.corpLoggedOut, Headline.Trouble.needsLogin), (Other.corpLoginExpired, .loginExpired),
    (Other.friendsNeedsApproval, .needsApproval), (Other.workshopCannotConnect, .cannotConnect),
    (Other.corpServersLost, .cannotConnect), (Other.workshopFailed, .failed),
  ])
  func troubleComesBeforeTheDevices(_ network: Network, _ trouble: Headline.Trouble) {
    expect(
      headline([Fixtures.home, Other.labPaused, network]), .connected(count: 1),
      .trouble(network: network.name, trouble))
    expect(headline([network]), .noneConnected, .trouble(network: network.name, trouble))
    #expect(headline([network, Other.corpLoggedOut]).detail == .severalTroubles(count: 2))
    #expect(headline([Fixtures.home, network]).dots == [true, false])
  }

  @Test func connecting() {
    expect(headline([Other.workshopConnecting]), .connecting, .connecting)
    expect(headline([Other.workshopConnecting, Other.labPaused]), .connecting, .connecting)
    expect(headline([Other.workshopConnecting, Fixtures.lab]), .connected(count: 1), .devices(online: 3, offline: 0))
  }

  @Test func nothingIsConnectedWhileOfflineOrUpdating() {
    let offline = headline([Fixtures.home, Other.workshopCannotConnect], isOffline: true)
    expect(offline, .offline, .offline)
    #expect(offline.connected == 0)
    #expect(offline.dots == [false, false])
    let updating = headline([Fixtures.home, Fixtures.corp], isUpdating: true)
    expect(updating, .updating, .updating)
    #expect(updating.connected == 0)
    #expect(updating.dots == [])
  }
}

@Test(arguments: [(1, 1), (2, 2), (3, 3), (4, 2), (5, 3), (9, 3)])
func columnsOfTheOverview(_ networks: Int, _ columns: Int) {
  #expect(OverviewPage.columns(for: networks) == columns)
}

@Suite struct AttentionTests {
  @Test func rangesOfTheLAN() {
    var lab = Fixtures.lab
    lab.devices = []
    lab.mappings = [
      Mapping(remote: "10.0.5.0/24", local: "198.19.63.0/24", isTakenByLAN: true),
      Mapping(remote: "10.0.6.0/24", local: nil, isTakenByLAN: true),
      // The other network says more than that the LAN has it too.
      Mapping(remote: "10.0.7.0/24", local: nil, isTakenByLAN: true, takenBy: ["home", "corp"]),
    ]
    #expect(
      Fixtures.status([lab]).attention == [
        .rangeOfThisLAN(range: "10.0.5.0/24", network: "lab", local: "198.19.63.0/24"),
        .rangeOfThisLAN(range: "10.0.6.0/24", network: "lab", local: nil),
        .duplicateRange(range: "10.0.7.0/24", first: "home", second: "lab", local: nil),
      ])
  }

  /// Two networks that number their devices from 1.
  @Test func addressesOfDevicesAreCounted() {
    var campus = Other.large(5)
    campus.mappings = (1...4).map {
      Mapping(
        remote: "100.64.1.\($0)/32", local: $0 == 4 ? nil : "198.19.0.\($0)/32", takenBy: [$0 == 1 ? "corp" : "home"])
    }
    campus.mappings.append(Mapping(remote: "100.64.1.5/32", local: "198.19.0.5/32", isTakenByLAN: true))
    // No device has this one: somebody shares a single address of a LAN.
    campus.mappings.append(Mapping(remote: "10.0.5.7/32", local: "198.19.0.6/32", takenBy: ["home"]))
    #expect(
      Fixtures.status([campus]).attention == [
        .duplicateAddresses(count: 1, first: "corp", second: "campus", unreachable: 0),
        .duplicateAddresses(count: 3, first: "home", second: "campus", unreachable: 1),
        .addressesInThisLAN(count: 1, network: "campus", unreachable: 0),
        .duplicateRange(range: "10.0.5.7/32", first: "home", second: "campus", local: "198.19.0.6/32"),
      ])
  }

  @Test func leadsToWhereItIsExplained() {
    let status = Fixtures.status()
    #expect(
      status.attention.map(status.page) == [
        .devices(.device(DeviceKey(network: "home", device: "phone"))),
        .devices(.device(DeviceKey(network: "lab", device: "nas"))),
        .network("lab"),
      ])
    #expect(
      status.page(for: .rangeOfThisLAN(range: "10.0.5.0/24", network: "corp", local: nil)) == .network("corp"))
    // The device went away in this moment.
    #expect(status.page(for: .relayed(device: "gone.home")) == .devices(nil))
  }
}

@Suite struct SharedLANTests {
  @Test func overlapsInEveryWay() {
    #expect(
      Other.overlaps.sharedLANs == [
        SharedLAN(
          range: "10.0.5.0/24", devices: ["gate-a", "gate-b"], isOnline: true,
          overlaps: [.init(network: "home", local: "198.19.64.0/24")]),
        SharedLAN(
          range: "172.16.8.0/24", devices: ["gate-b"], isOnline: true, overlaps: [.init(network: "lab", local: nil)]),
        SharedLAN(range: "172.20.0.0/16", devices: ["old-gate"], isOnline: false, overlaps: []),
        SharedLAN(
          range: "192.168.0.0/16", devices: ["gate-a"], isOnline: true,
          overlaps: [.init(part: "192.168.1.0/24", network: nil, local: "198.19.65.0/24")]),
      ])
  }

  private func lans(_ devices: [Device], _ mappings: [Mapping] = []) -> [SharedLAN] {
    Network(name: "lab", kind: .easyTier, state: .connected, devices: devices, mappings: mappings).sharedLANs
  }

  private func device(_ name: String, _ routes: [String], isOnline: Bool = true) -> Device {
    Device(id: name, name: name, addresses: [], routes: routes, isOnline: isOnline)
  }

  @Test func devicesThatAreOfflineDoNotCountIfOthersAreOnline() {
    let lans = lans([device("a", ["10.0.5.0/24"], isOnline: false), device("b", ["10.0.5.0/24"])])
    #expect(lans.map(\.devices) == [["b"]])
    #expect(lans.map(\.isOnline) == [true])
  }

  /// Another device shares a larger range, and the mapping is for all of it.
  @Test func partOfALargerRangeThatIsMapped() {
    let lans = lans(
      [device("a", ["10.0.0.0/16"]), device("b", ["10.0.5.0/24"])],
      [Mapping(remote: "10.0.0.0/16", local: "198.19.0.0/16", takenBy: ["home"])])
    #expect(
      lans.map(\.overlaps) == [
        [.init(network: "home", local: "198.19.0.0/16")], [.init(network: "home", local: "198.19.5.0/24")],
      ])
  }

  @Test func mappingsOfOtherRangesDoNotMatter() {
    let lans = lans(
      [device("a", ["10.0.5.0/24"])], [Mapping(remote: "10.0.6.0/24", local: "198.19.63.0/24", takenBy: ["home"])])
    #expect(lans.map(\.overlaps) == [[]])
  }

  /// As numbers and not as text, and without IPv6, where Polynet does not lead.
  @Test func areSortedByAddress() {
    let lans = lans([device("a", ["192.168.7.0/24", "10.0.5.0/24", "fd00:1::/64", "9.0.0.0/8", "10.0.5.0/24"])])
    #expect(lans.map(\.range) == ["9.0.0.0/8", "10.0.5.0/24", "192.168.7.0/24"])
    #expect(lans[1].devices == ["a"])
  }

  @Test(arguments: ["", "10.0.5.0", "10.0.5/24", "10.0.5.0/33", "10.0.5.256/24", "10.0.5.0/", "fd00::/8", "a.b.c.d/8"])
  func notARange(_ text: String) {
    #expect(IPv4Range(text) == nil)
  }

  @Test func ranges() throws {
    let all = try #require(IPv4Range("0.0.0.0/0"))
    let one = try #require(IPv4Range("255.255.255.255/32"))
    #expect(all.contains(one) && !one.contains(all))
    #expect(try #require(IPv4Range("10.0.5.9/24")).description == "10.0.5.0/24")
  }
}

@MainActor
@Suite struct ConfirmedRequestTests {
  @Test func saysWhyItFailedAndCanBeTriedAgain() async {
    let request = ConfirmedRequest()
    var daemon = FakeDaemon()
    daemon.error = .failed("no")
    let failing = daemon
    let failed = await request.run { try await failing.remove(network: "home") }
    #expect(!failed)
    #expect(request.error == .failed("no"))
    #expect(!request.isRunning)

    let worked = await request.run {
      // The old reason is gone as soon as the user tries again.
      #expect(request.error == nil)
      #expect(request.isRunning)
    }
    #expect(worked)
    #expect(!request.isRunning)
  }

  @Test func runsOnlyOnceAtATime() async {
    let request = ConfirmedRequest()
    var second = 0
    _ = await request.run {
      let worked = await request.run { second += 1 }
      #expect(!worked)
      #expect(request.isRunning)
    }
    #expect(second == 0)
  }
}

@Suite struct KindLogoTests {
  /// The app has the files of assets/brands, which says where they are from.
  @Test(arguments: ["easytier.png", "tailscale.svg"])
  func theOriginals(_ name: String) throws {
    let original = URL(filePath: #filePath).appending(path: "../../../../../assets/brands/\(name)").standardized
    let copy = try #require(L10n.resources.resourceURL).appending(path: name)
    #expect(try Data(contentsOf: copy) == Data(contentsOf: original))
  }
}
