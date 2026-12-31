import Foundation
import PolynetFixtures
import PolynetModel
import Testing

@testable import PolynetUI

@Suite struct TrafficMeterTests {
  private func traffic(_ seconds: Double, _ received: UInt64) -> Traffic {
    Traffic(elapsed: .seconds(seconds), networks: ["home": .init(total: Bytes(received: received))])
  }

  @Test func speedIsTheDifference() {
    var meter = TrafficMeter()
    meter.add(traffic(10, 1000))
    #expect(meter.speed(network: "home") == Speed())
    meter.add(traffic(12, 5000))
    #expect(meter.speed(network: "home").received == 2000)
    #expect(meter.totalSpeed.received == 2000)
  }

  @Test func noSpeedAfterALogout() {
    var meter = TrafficMeter()
    meter.add(traffic(10, 1000))
    meter.add(traffic(11, 0))
    #expect(meter.speed(network: "home") == Speed())
  }

  /// The new daemon has already moved more than the old one had.
  @Test func noSpeedAcrossARestartOfTheDaemon() {
    var meter = TrafficMeter()
    meter.add(traffic(10, 1000))
    meter.add(traffic(1, 9000))
    #expect(meter.speed(network: "home") == Speed())
  }

  /// An EasyTier device has another ID after it restarted, which comes with all
  /// that the device has moved before.
  @Test func noSpeedWhenADeviceIsNew() {
    func traffic(_ seconds: Double, _ devices: [Device.ID: Bytes]) -> Traffic {
      Traffic(elapsed: .seconds(seconds), networks: ["lab": .init(total: Bytes(received: 9000), devices: devices)])
    }
    var meter = TrafficMeter()
    meter.add(traffic(1, ["1": Bytes(received: 8000)]))
    meter.add(traffic(2, ["2": Bytes(received: 9000)]))
    #expect(meter.speed(network: "lab", device: "2") == Speed())
    #expect(meter.speed(network: "lab", device: "1") == Speed())
    meter.add(traffic(3, ["2": Bytes(received: 9500)]))
    #expect(meter.speed(network: "lab", device: "2").received == 500)
  }

  /// Adds the bytes that the devices a and b have received at some second.
  private func add(_ seconds: Double, _ a: UInt64, _ b: UInt64, to meter: inout TrafficMeter) -> [Device.ID] {
    let devices = ["a": a, "b": b].filter { $0.value > 0 }.mapValues { Bytes(received: $0) }
    meter.add(Traffic(elapsed: .seconds(seconds), networks: ["lab": .init(total: Bytes(received: a + b), devices: devices)]))
    return meter.inUse.map(\.device)
  }

  @Test func devicesAreInUseForAWhile() {
    var meter = TrafficMeter()
    // They may have moved that long ago.
    #expect(add(1, 100, 100, to: &meter) == [])
    #expect(add(2, 100, 200, to: &meter) == ["b"])
    // Who was first stays first.
    #expect(add(3, 101, 200, to: &meter) == ["b", "a"])
    #expect(add(61, 101, 200, to: &meter) == ["b", "a"])
    #expect(add(62, 101, 200, to: &meter) == ["a"])
    #expect(add(63, 101, 200, to: &meter) == [])
    #expect(add(64, 101, 201, to: &meter) == ["b"])
  }

  @Test func aDeviceIsInUseFromItsFirstByte() {
    var meter = TrafficMeter()
    #expect(add(1, 0, 0, to: &meter) == [])
    #expect(add(2, 5, 0, to: &meter) == ["a"])
  }

  /// The window was closed, or the daemon was started again.
  @Test func nobodyKnowsWhatIsInUseAfterAPause() {
    var meter = TrafficMeter()
    _ = add(1, 0, 0, to: &meter)
    #expect(add(2, 5, 0, to: &meter) == ["a"])
    #expect(add(62, 9, 9, to: &meter) == [])
    #expect(add(63, 9, 10, to: &meter) == ["b"])
    #expect(add(1, 20, 20, to: &meter) == [])
  }
}

@Test func attentionOfTheDesign() {
  #expect(
    Fixtures.status().attention == [
      .relayed(device: "phone.home"),
      .sameName(name: "nas", first: "home", second: "lab"),
      .duplicateRange(range: "10.0.5.0/24", first: "home", second: "lab", local: "198.19.63.0/24"),
    ])
}

@Test(arguments: [
  (Network.State.connected, [], Network.Condition.connected), (.connected, [Problem.cannotConnect], .cannotConnect),
  (.connecting, [], .connecting),
  (.connecting, [Problem.cannotConnect], .cannotConnect), (.connecting, [Problem.fakeIP], .cannotConnect),
  (.connecting, [Problem.needsApproval], .needsApproval), (.needsLogin, [], .needsLogin), (.failed, [], .failed),
])
func conditions(_ state: Network.State, _ codes: [String], _ condition: Network.Condition) {
  var network = Network(name: "home", kind: .tailscale, state: state, problems: codes.map { Problem(code: $0) })
  #expect(network.condition == condition)
  network.isPaused = true
  #expect(network.condition == .paused)
}

@Test func offlineDevicesComeLast() {
  #expect(Fixtures.home.orderedDevices.map(\.name) == ["mac-mini", "nas", "phone", "old-laptop"])
}

@Test(arguments: [
  (0, "0 KB"), (12, "1 KB"), (48_000, "48 KB"), (999_400, "999 KB"), (999_600, "1 MB"), (300_000, "300 KB"),
  (1_250_000, "1.2 MB"), (9_960_000, "10 MB"), (378_400_000, "378 MB"), (1_500_000_000, "1.5 GB"),
])
func byteCounts(_ bytes: Double, _ text: String) {
  #expect(ByteCount.text(bytes) == text)
}

/// Every key of the table reaches the app in both languages.
@Test(arguments: ["en", "zh-Hans"])
func everyMessageIsThere(_ language: String) throws {
  let path = try #require(L10n.resources.path(forResource: language, ofType: "lproj"))
  let bundle = try #require(Bundle(path: path))
  for key in L10n.keys {
    #expect(bundle.localizedString(forKey: key, value: "missing", table: nil) != "missing", "\(key)")
  }
}
