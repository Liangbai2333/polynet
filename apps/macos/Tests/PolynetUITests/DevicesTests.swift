import Foundation
import PolynetFixtures
import PolynetModel
import Testing

@testable import PolynetUI

/// The text in a language, not in the one of whoever runs the tests.
private func text(_ resource: LocalizedStringResource, in language: String = "zh-Hans") -> String {
  var resource = resource
  resource.locale = Locale(identifier: language)
  return String(localized: resource)
}

// MARK: Searching

@Suite struct DeviceSearchTests {
  private let nas = Device(id: "nas", name: "nas", addresses: ["10.144.144.2"], localAddresses: ["198.19.1.2"])

  @Test(arguments: [
    ("nas", DeviceSearch.Match.exact), ("NAS", .exact), (" nas ", .exact), ("nas.lab", .exact), ("Nas.Lab.", .exact),
    ("10.144.144.2", .exact), ("198.19.1.2", .exact), ("n", .startOfName), ("nas.l", .startOfName),
    ("as", .partOfName), ("lab", .partOfName), ("10.144", .startOfAddress), ("198.19.1", .startOfAddress),
    ("", nil), (" ", nil), ("nas.home", nil), ("nasty", nil), ("144.2", nil),
  ])
  func matches(_ typed: String, _ match: DeviceSearch.Match?) {
    #expect(DeviceSearch(typed).match(nas, in: Fixtures.lab) == match)
  }

  @Test func theBestComesFirst() {
    let names = ["my-nas", "nas-2", "old", "nas"]
    let devices = names.map { Device(id: $0, name: $0, addresses: ["10.0.0.1"], isOnline: $0 != "nas") }
    let network = Network(name: "home", kind: .tailscale, state: .connected, devices: devices)
    #expect(network.devices(matching: DeviceSearch("nas")).map(\.device.name) == ["nas", "nas-2", "my-nas"])
  }

  @Test(arguments: [
    ("10.0.5.20", true), ("camera.home", true), ("nas.example.com.", true), ("_http.local", true), ("nas", false),
    ("10.0.5", false), ("10.0.5.", false), ("10.0.5.256", false), ("a..b", false), (".home", false),
    ("my nas.home", false), ("书房.home", false), ("", false),
  ])
  func onlyWholeAddressesAndDomainsAreLookedUp(_ typed: String, _ canBeResolved: Bool) {
    #expect(DeviceSearch(typed).canBeResolved == canBeResolved)
  }
}

@Test(arguments: [
  ("10.0.5.20", "10.0.5.0/24"), ("10.0.6.1", "10.0.0.0/16"), ("10.9.9.9", "10.0.0.0/8"), ("192.168.1.1", nil),
  ("nas.home", nil),
])
func theNarrowestRouteCounts(_ address: String, _ route: String?) {
  let routes = ["10.0.0.0/16", "10.0.5.0/24", "10.0.0.0/8", "fd00::/64", "10.0.5.20/33"]
  #expect(Device(id: "pi", name: "pi", addresses: [], routes: routes).route(to: address) == route)
}

@Test func addressesThatLeadElsewhere() {
  let device = Device(
    id: "nas", name: "nas", addresses: ["10.144.144.2", "10.144.144.3", "2001:db8::1"],
    localAddresses: ["198.19.1.2", "10.144.144.3"])
  #expect(device.unusableAddresses == ["10.144.144.2"])
}

// MARK: Asking the daemon

@MainActor
@Suite struct AddressLookUpTests {
  private let clock = InstantClock()

  /// Answers when it is told to.
  @MainActor
  private final class SlowDaemon {
    var waiting: [String: CheckedContinuation<[Destination], any Error>] = [:]
    var daemon: ScriptedDaemon {
      ScriptedDaemon(resolve: { query in try await withCheckedThrowingContinuation { self.waiting[query] = $0 } })
    }

    func isAsked(_ query: String) async {
      while waiting[query] == nil { await Task.yield() }
    }
  }

  private func destination(_ address: String) -> Destination {
    Destination(network: "home", device: "nas", address: address, localAddress: address)
  }

  @Test func aLateAnswerDoesNotReplaceANewerOne() async {
    let (lookUp, slow) = (AddressLookUp(), SlowDaemon())
    let (old, new) = (DeviceSearch("10.0.5.2"), DeviceSearch("10.0.5.20"))
    let first = Task { await lookUp.ask(old, of: slow.daemon, clock: clock) }
    await slow.isAsked("10.0.5.2")
    let second = Task { await lookUp.ask(new, of: slow.daemon, clock: clock) }
    await slow.isAsked("10.0.5.20")
    #expect(lookUp.answer(to: new) == nil)

    slow.waiting["10.0.5.20"]?.resume(returning: [destination("10.0.5.20")])
    await second.value
    slow.waiting["10.0.5.2"]?.resume(returning: [destination("10.0.5.2")])
    await first.value
    #expect(lookUp.answer(to: new) == .destinations([destination("10.0.5.20")]))
    #expect(lookUp.answer(to: old) == nil)
  }

  /// The old question ends in time, but after the new one was typed.
  @Test func anEarlyAnswerToSomethingElseIsNotShown() async {
    let (lookUp, slow) = (AddressLookUp(), SlowDaemon())
    let first = Task { await lookUp.ask(DeviceSearch("a.home"), of: slow.daemon, clock: clock) }
    await slow.isAsked("a.home")
    let second = Task { await lookUp.ask(DeviceSearch("b.home"), of: slow.daemon, clock: clock) }
    await slow.isAsked("b.home")
    slow.waiting["a.home"]?.resume(returning: [destination("10.0.5.1")])
    await first.value
    #expect(lookUp.answer(to: DeviceSearch("a.home")) == nil)
    #expect(lookUp.answer(to: DeviceSearch("b.home")) == nil)
    slow.waiting["b.home"]?.resume(throwing: DaemonError.unreachable)
    await second.value
    #expect(lookUp.answer(to: DeviceSearch("b.home")) == .failed(.unreachable))
  }

  @Test func asksAfterAPauseAndOnlyWhatCanBeResolved() async {
    let lookUp = AddressLookUp()
    var asked: [String: Duration] = [:]
    let (clock, start) = (clock, clock.now)
    let daemon = ScriptedDaemon(resolve: { query in
      asked[query] = start.duration(to: clock.now)
      return []
    })
    await lookUp.ask(DeviceSearch("nas"), of: daemon, clock: clock)
    let typing = Task { await lookUp.ask(DeviceSearch("nas.ho"), of: daemon, clock: clock) }
    typing.cancel()
    await typing.value
    await lookUp.ask(DeviceSearch("NAS.home"), of: daemon, clock: clock)
    #expect(asked == ["nas.home": .milliseconds(300)])
    #expect(lookUp.answer(to: DeviceSearch("nas.home")) == .destinations([]))
  }
}

// MARK: Latency

@MainActor
@Suite struct LatencyMonitorTests {
  private let clock = InstantClock()
  private let monitor = LatencyMonitor()

  /// Measures until the results are used up.
  private func run(_ results: [(takes: Duration, result: Result<Duration?, DaemonError>)]) async {
    var left = results[...]
    let clock = clock
    await Task {
      await monitor.run(clock: clock) {
        guard let next = left.popFirst() else {
          withUnsafeCurrentTask { $0?.cancel() }
          return .seconds(99)
        }
        clock.advance(by: next.takes)
        await Task.yield()
        return try next.result.get()
      }
    }.value
  }

  @Test func atOnceAndThenEverySecond() async {
    await run([
      (.milliseconds(8), .success(.milliseconds(8))), (.milliseconds(900), .success(nil)),
      (.zero, .failure(.unreachable)),
      (.milliseconds(9), .success(.milliseconds(9))),
    ])
    #expect(
      monitor.samples == [
        .init(time: .zero, result: .latency(.milliseconds(8))), .init(time: .seconds(1), result: .noAnswer),
        .init(time: .seconds(2), result: .failed), .init(time: .seconds(3), result: .latency(.milliseconds(9))),
      ])
  }

  @Test func aSlowOneDelaysTheNext() async {
    await run([(.seconds(3), .success(nil)), (.zero, .success(nil)), (.zero, .success(nil))])
    #expect(monitor.samples.map(\.time) == [.zero, .seconds(3), .seconds(4)])
  }

  @Test func keepsOneMinute() async {
    await run(Array(repeating: (.zero, .success(.milliseconds(8))), count: 100))
    #expect(monitor.samples.map(\.time) == (39...99).map { .seconds($0) })
  }

  /// The page went to another device while the first had not answered.
  @Test func nothingMoreAfterItIsStopped() async {
    var answer: CheckedContinuation<Duration?, Never>?
    var pings = 0
    let (monitor, clock) = (monitor, clock)
    let first = Task {
      await monitor.run(clock: clock) {
        pings += 1
        return await withCheckedContinuation { answer = $0 }
      }
    }
    while answer == nil { await Task.yield() }
    first.cancel()
    await run([(.zero, .success(.milliseconds(20)))])
    answer?.resume(returning: .milliseconds(8))
    await first.value
    #expect(pings == 1)
    #expect(monitor.samples == [.init(time: .zero, result: .latency(.milliseconds(20)))])
  }
}

@Test func theLineOfTheLatencies() {
  func points(_ milliseconds: [Double?], every seconds: Int = 30) -> [CGPoint?]? {
    let samples = milliseconds.enumerated().map { index, milliseconds in
      LatencyMonitor.Sample(
        time: .seconds(index * seconds), result: milliseconds.map { .latency(.milliseconds($0)) } ?? .noAnswer)
    }
    return LatencyChart.Scale(samples).map { scale in samples.map { scale.point($0, in: 10) } }
  }
  // The latest is at the right and a minute earlier is at the left.
  #expect(points([10, 10, 10]) == [CGPoint(x: 0, y: 5), CGPoint(x: 0.5, y: 5), CGPoint(x: 1, y: 5)])
  // Longer is higher. The usual latency stays halfway up.
  #expect(points([10, 30, 5]) == [CGPoint(x: 0, y: 5), CGPoint(x: 0.5, y: 0), CGPoint(x: 1, y: 6.25)])
  // A small difference is not drawn as a large one.
  #expect(points([10, 11, 10])?[1] == CGPoint(x: 0.5, y: 4))
  #expect(points([10, nil, 10]) == [CGPoint(x: 0, y: 5), nil, CGPoint(x: 1, y: 5)])
  #expect(points([nil]) == nil)
  // There are 15 seconds at least, and no more than there have been.
  #expect(points([10, 10], every: 3) == [CGPoint(x: 0.8, y: 5), CGPoint(x: 1, y: 5)])
  #expect(points([10, 10], every: 20) == [CGPoint(x: 0, y: 5), CGPoint(x: 1, y: 5)])
}

// MARK: Which device is shown

@Suite struct ChosenDeviceTests {
  private func status(_ devices: [Device], state: Network.State = .connected) -> DaemonStatus {
    Fixtures.status([Network(name: "lab", kind: .easyTier, state: state, devices: devices), Fixtures.home])
  }
  private func device(_ id: String, _ name: String, isOnline: Bool = true) -> Device {
    Device(id: id, name: name, addresses: [], isOnline: isOnline)
  }
  private let pi = ChosenDevice(key: DeviceKey(network: "lab", device: "2"), name: "pi")

  @Test func staysWhenItGoesOffline() {
    let offline = status([device("1", "nas"), device("2", "pi", isOnline: false)])
    #expect(offline.chosen(pi) == pi)
    #expect(offline.chosen(ChosenDevice(key: pi.key)) == pi)
    #expect(offline.device(pi.key)?.device.isOnline == false)
  }

  @Test func staysWhenItIsRenamed() {
    let renamed = status([device("1", "nas"), device("2", "raspberry")]).chosen(pi)
    #expect(renamed == ChosenDevice(key: pi.key, name: "raspberry"))
  }

  @Test func staysWhenItIsGone() {
    #expect(status([device("1", "nas")]).chosen(pi) == pi)
    #expect(status([], state: .connecting).chosen(pi) == pi)
    // What the network listed before is not there now.
    #expect(status([device("3", "pi")], state: .connecting).chosen(pi) == pi)
    #expect(status([device("1", "nas")]).device(pi.key) == nil)
  }

  @Test func isFoundAgainAfterItRestarted() {
    let restarted = status([device("1", "nas"), device("3", "pi")]).chosen(pi)
    #expect(restarted == ChosenDevice(key: DeviceKey(network: "lab", device: "3"), name: "pi"))
  }

  /// Then the page shows all devices.
  @Test func noneWithoutTheNetwork() {
    #expect(Fixtures.status([Fixtures.home]).chosen(pi) == nil)
    // It never was there, so nothing could be said about it.
    let unknown = ChosenDevice(key: DeviceKey(network: "home", device: "unknown"))
    #expect(Fixtures.status([Fixtures.home]).chosen(unknown) == nil)
  }
}

// MARK: All devices

@Suite struct DeviceListingTests {
  private func names(_ listing: DeviceListing) -> [String] {
    listing.groups.map { group in
      let offline = group.offline.isEmpty ? [] : ["(" + group.offline.map(\.name).joined(separator: " ") + ")"]
      return ([group.network + ":"] + group.devices.map(\.name) + offline + group.addresses.map(\.address))
        .joined(separator: " ")
    }
  }
  private func device(_ network: String, _ id: String) -> DeviceItem { .device(DeviceKey(network: network, device: id)) }

  @Test func onlyConnectedNetworksWithDevices() {
    var paused = Fixtures.corp
    paused.state = .stopped
    let empty = Network(name: "friends", kind: .tailscale, state: .connected)
    #expect(names(DeviceListing(Fixtures.status([paused, empty, Fixtures.home]))) == ["home: mac-mini nas phone (old-laptop)"])
  }

  /// Those with a direct path may still work.
  @Test func aTailnetThatLostItsServersKeepsItsDevices() {
    var home = Fixtures.home
    home.problems = [Problem(code: Problem.cannotConnect)]
    let status = Fixtures.status([home])
    #expect(home.condition == .cannotConnect)
    #expect(names(DeviceListing(status)) == ["home: mac-mini nas phone (old-laptop)"])
    #expect(names(DeviceListing(status, search: DeviceSearch("nas"), destinations: [])) == ["home: nas"])
    #expect(status.owner(ofShortName: "nas") == "nas.home")
  }

  /// In a search they are not apart, so that nobody has to look for them.
  @Test func aSearchFindsDevicesThatAreOffline() {
    let listing = DeviceListing(Fixtures.status(), search: DeviceSearch("old"), destinations: [])
    #expect(names(listing) == ["home: old-laptop"])
  }

  @Test func theNetworkWithTheBestMatchComesFirst() {
    let home = Network(
      name: "home", kind: .tailscale, state: .connected, devices: [Device(id: "1", name: "nas-2", addresses: [])])
    let listing = DeviceListing(Fixtures.status([home, Fixtures.lab]), search: DeviceSearch("nas"), destinations: [])
    #expect(names(listing) == ["lab: nas", "home: nas-2"])
  }

  @Test func addressesBehindDevices() {
    let listing = DeviceListing(
      Fixtures.status(), search: DeviceSearch("10.0.5.20"), destinations: Fixtures.sharedAddress)
    #expect(names(listing) == ["home: 10.0.5.20", "lab: 10.0.5.20"])
    #expect(listing.selected(nil) == .address(network: "home", "10.0.5.20"))
  }

  /// The daemon finds the address of a device too, which is there already.
  @Test func aDeviceIsThereOnce() {
    let found = [Destination(network: "home", device: "nas", address: "100.64.0.2", localAddress: "100.64.0.2")]
    let address = DeviceListing(Fixtures.status(), search: DeviceSearch("100.64.0.2"), destinations: found)
    #expect(names(address).first == "home: nas")
    let fullName = DeviceSearch("nas.tail1234.ts.net")
    #expect(names(DeviceListing(Fixtures.status(), search: fullName, destinations: found)) == ["home: nas"])
  }

  @Test func oneAfterTheOther() {
    let listing = DeviceListing(Fixtures.status([Fixtures.home, Fixtures.lab]))
    #expect(listing.item(1, after: device("home", "nas")) == device("home", "phone"))
    #expect(listing.item(1, after: device("home", "phone")) == device("home", "old-laptop"))
    #expect(listing.item(1, after: device("home", "old-laptop")) == device("lab", "nas"))
    #expect(listing.item(-1, after: device("home", "mac-mini")) == device("home", "mac-mini"))
    #expect(listing.item(1, after: device("lab", "router")) == device("lab", "router"))
    #expect(listing.selected(nil) == device("home", "mac-mini"))
    #expect(listing.selected(device("lab", "pi")) == device("lab", "pi"))
    #expect(listing.selected(device("lab", "gone")) == device("home", "mac-mini"))
    #expect(DeviceListing(Fixtures.status([])).item(1, after: nil) == nil)
  }

  @Test func thoseInUse() {
    func meter(_ used: [(network: String, device: String)]) -> TrafficMeter {
      var meter = TrafficMeter()
      meter.add(Traffic(elapsed: .seconds(1), networks: [:]))
      for (index, use) in used.enumerated() {
        var networks = meter.latest!.networks
        networks[use.network, default: .init(total: Bytes())].devices[use.device] = Bytes(sent: 1)
        meter.add(Traffic(elapsed: .seconds(index + 2), networks: networks))
      }
      return meter
    }
    func keys(_ status: DaemonStatus, _ used: [(network: String, device: String)]) -> [String] {
      status.inUse(meter(used)).map { "\($0.device.name).\($0.network.name)" }
    }
    let status = Fixtures.status()
    #expect(keys(status, [("lab", "nas"), ("home", "nas")]) == ["nas.lab", "nas.home"])
    // There is room for four, and those that are gone or offline are not shown.
    let many = [("home", "gone"), ("home", "old-laptop"), ("home", "nas"), ("corp", "ci"), ("corp", "db"), ("lab", "pi")]
    #expect(keys(status, many + [("lab", "nas")]) == ["nas.home", "ci.corp", "db.corp", "pi.lab"])
    #expect(keys(Fixtures.status([Fixtures.lab]), [("home", "nas")]).isEmpty)
  }
}

// MARK: Texts

@Suite struct DeviceTextTests {
  @Test func whereTheShortNameLeads() {
    let status = Fixtures.status()
    func shortName(_ device: Device, in status: DaemonStatus) -> String {
      text(device.shortNameText(owner: status.owner(ofShortName: device.name)))
    }
    #expect(shortName(Fixtures.home.devices[1], in: status) == "也可使用短名称 nas")
    #expect(shortName(Fixtures.lab.devices[0], in: status) == "短名称 nas 指向 nas.home")
    #expect(Fixtures.home.devices[1].usableName(in: "home") == "nas")
    #expect(Fixtures.lab.devices[0].usableName(in: "lab") == "nas.lab")
    #expect(status.attention.contains(.sameName(name: "nas", first: "home", second: "lab")))
    // The network that has the name is not connected, or the name is one that
    // Polynet does not give to anyone.
    var home = Fixtures.home
    home.state = .connecting
    #expect(shortName(Fixtures.lab.devices[0], in: Fixtures.status([home, Fixtures.lab])) == "短名称 nas 不指向此设备")
  }

  @Test(arguments: [
    (Device.Relay.server(code: "tok", name: "Tokyo"), "Tokyo"), (.server(code: "home", name: "My Relay"), "My Relay"),
    (.server(code: "900", name: ""), "900"), (.device(name: "pi"), "pi"), (.device(name: ""), nil), (nil, nil),
  ])
  func relays(_ relay: Device.Relay?, _ name: String?) {
    #expect(text(relay.text, in: "en") == name.map { "Relay: \($0)" } ?? "Relayed")
    #expect(text(relay.text) == name.map { "中转：\($0)" } ?? "中转")
  }

  @Test func regionsAreTranslated() {
    #expect(Device.Relay.regions.count == 27)
    #expect(Device.Relay.regions["Tokyo"].map { text($0) } == "东京")
    for (name, region) in Device.Relay.regions {
      #expect(text(region, in: "en") == name)
      #expect(text(region) != name)
    }
  }

  @Test(arguments: [
    (Device.Relay.server(code: "tok", name: "Tokyo"), "经中转服务器"), (.device(name: "pi"), "由网络内的 pi "),
    (.device(name: ""), "由网络内的其他设备"), (nil, "经中转"),
  ])
  func relayNotesOfATailnet(_ relay: Device.Relay?, _ way: String) {
    let device = Device(id: "nas", name: "nas", addresses: [], path: .relayed(relay))
    #expect(
      text(device.relayNote(in: .tailscale)) == "无法直连，数据\(way)转发，延迟可能较高。内容全程加密，可直连时将自动切换。")
  }

  /// Nothing is said about encryption there.
  @Test(arguments: [
    (Device.Relay.device(name: "pi"), "由网络内的 pi "), (.device(name: ""), "由网络内的其他设备"), (nil, "经中转"),
    (.server(code: "tok", name: "Tokyo"), "经中转"),
  ])
  func relayNotesOfAnEasyTierNetwork(_ relay: Device.Relay?, _ way: String) {
    let device = Device(id: "nas", name: "nas", addresses: [], path: .relayed(relay))
    #expect(text(device.relayNote(in: .easyTier)) == "无法直连，数据\(way)转发，延迟可能较高。可直连时将自动切换。")
  }

  @Test(arguments: [(0.4, "<1 ms"), (1, "1 ms"), (8.4, "8 ms"), (86.6, "87 ms"), (1200, "1,200 ms")])
  func latencies(_ milliseconds: Double, _ text: String) {
    #expect(Duration.milliseconds(milliseconds).latencyText == text)
  }
}
