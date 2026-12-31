import Foundation
import PolynetFixtures
import PolynetModel
import Testing

@testable import PolynetUI

private typealias Other = Fixtures.Other

@Suite struct MenuBarIconTests {
  private func icon(_ networks: [Network], isOffline: Bool = false, isUpdating: Bool = false) -> MenuBarIcon {
    var status = Fixtures.status(networks)
    status.isOffline = isOffline
    return MenuBarIcon(.networks(status, isUpdating: isUpdating))
  }

  @Test func aDotForEachConnectedNetwork() {
    let networks = Fixtures.manyNetworks.filter { $0.condition == .connected }
    #expect((1...7).map { icon(Array(networks.prefix($0))).file } == ["1", "2", "3", "4", "5", "5", "5"])
    #expect(icon(Array(networks.prefix(7))).text == L10n.menuBarConnected(count: 7))
    #expect(icon([Fixtures.home, Other.workshopConnecting, Other.labPaused]).file == "1")
  }

  @Test(arguments: [
    Other.corpLoggedOut, Other.corpLoginExpired, Other.friendsNeedsApproval, Other.workshopCannotConnect, Other.workshopFailed,
    // The daemon still says that it is connected.
    Other.corpServersLost,
  ])
  func aBadgeIfANetworkNeedsTheUser(_ network: Network) {
    let alone = icon([network])
    #expect(alone.file == "0-error")
    #expect(alone.text == L10n.menuBarConnectedAttention(count: 0, attention: 1))
    let all = icon([network, Fixtures.home, network])
    #expect(all.file == "1-error")
    #expect(all.text == L10n.menuBarConnectedAttention(count: 1, attention: 2))
  }

  @Test(arguments: [
    (Other.workshopConnecting, L10n.overviewConnecting), (Other.labPaused, L10n.overviewAllPaused),
  ])
  func grayWithoutABadge(_ network: Network, _ text: LocalizedStringResource) {
    #expect(icon([network]).file == "0")
    #expect(icon([network]).text == text)
  }

  @Test func grayWhileOfflineOrUpdating() {
    let networks = [Fixtures.home, Other.corpLoggedOut, Other.workshopCannotConnect]
    #expect(icon(networks).file == "1-error")
    let offline = icon(networks, isOffline: true)
    #expect(offline.file == "0")
    #expect(offline.text == L10n.offlineTitle)
    let updating = icon(networks, isUpdating: true)
    #expect(updating.file == "0")
    #expect(updating.text == L10n.overviewUpdating)
  }

  @Test(arguments: [
    (Shown.nothing, L10n.appName), (.welcome, L10n.welcomeTitle), (.service(.stopped), L10n.serviceStoppedTitle),
    (.service(.notAllowed), L10n.serviceNotAllowedTitle),
    (.service(.misconfigured(Fixtures.mistakes)), L10n.serviceMisconfiguredTitle),
  ])
  func grayWithoutNetworks(_ shown: Shown, _ text: LocalizedStringResource) {
    #expect(MenuBarIcon(shown).file == "0")
    #expect(MenuBarIcon(shown).text == text)
  }
}

/// The small icon in the panel also shows the networks that are not connected.
@Test(arguments: [
  ([], []), ([true, false, true], [true, false, true]),
  // The menu bar shows five dots too.
  ([false, true, true, false, true, true, true], [true, true, true, true, true]),
  ([false, false, true, false, false, false, true], [false, false, true, false, true]),
  ([false, false, false, false, false, false], [false, false, false, false, false]),
])
@MainActor func atMostFiveDots(_ networks: [Bool], _ dots: [Bool]) {
  #expect(LiveIcon.dots(for: networks) == dots)
}

@Test(arguments: [
  ([Fixtures.home, Fixtures.lab], L10n.overviewDevices(online: 6)),
  ([Fixtures.home, Other.labPaused], L10n.overviewDevicesPaused(online: 3, network: "lab")),
  ([Fixtures.home, Other.corpLoginExpired], L10n.overviewLoginExpired(network: "corp")),
  ([Other.workshopConnecting], nil),
])
func detailInThePanel(_ networks: [Network], _ detail: LocalizedStringResource?) {
  #expect(Headline(Fixtures.status(networks), isUpdating: false).panelDetail == detail)
}

@Test(arguments: [
  (Fixtures.home, L10n.panelNetworkConnected(kind: "Tailscale", online: 3)), (Other.labPaused, L10n.panelNetworkPaused),
  (Other.corpLoggedOut, L10n.conditionNeedsLogin), (Other.corpLoginExpired, L10n.loginExpired),
  (Other.corpServersLost, L10n.conditionCannotConnect),
])
func rowOfANetworkInThePanel(_ network: Network, _ detail: LocalizedStringResource) {
  #expect(network.panelDetail == detail)
}

@Suite struct PanelSearchTests {
  private func find(_ text: String, in networks: [Network] = [Fixtures.home, Fixtures.corp, Fixtures.lab]) -> [String] {
    PanelSearch.matches(for: text, in: networks).map { "\($0.device.name).\($0.network) \($0.address)" }
  }

  private func network(_ name: String, _ devices: Device...) -> Network {
    Network(name: name, kind: .easyTier, state: .connected, devices: devices)
  }

  @Test func nothingToSearchFor() {
    #expect(find("") == [])
    #expect(find("  ") == [])
    #expect(find("missing") == [])
  }

  @Test func namesInTheOrderOfTheNetworks() {
    #expect(find("nas") == ["nas.home 100.64.0.2", "nas.lab 10.144.144.2"])
    #expect(find(" NAS ") == find("nas"))
    #expect(find("nas.lab") == ["nas.lab 10.144.144.2"])
    #expect(find(".lab") == ["nas.lab 10.144.144.2", "pi.lab 10.144.144.3", "router.lab 10.144.144.1"])
  }

  @Test func theBestMatchFirst() {
    let networks = [
      network(
        "net", Device(id: "1", name: "old-pi", addresses: ["10.200.0.1"]),
        Device(id: "2", name: "pi-off", addresses: ["10.200.0.2"], isOnline: false),
        Device(id: "4", name: "pi-one", addresses: ["10.200.0.4"]),
        Device(id: "3", name: "pi-two", addresses: ["10.200.0.3"]),
        Device(id: "5", name: "pi", addresses: ["10.200.0.5"], isOnline: false))
    ]
    #expect(
      PanelSearch.matches(for: "pi", in: networks).map(\.device.name)
        == ["pi", "pi-one", "pi-two", "pi-off", "old-pi"])
  }

  @Test func addresses() {
    // The others only start like it.
    #expect(
      find("100.64.0.2", in: [Fixtures.corp, Fixtures.home]) == [
        "nas.home 100.64.0.2", "build.corp 100.64.0.21", "ci.corp 100.64.0.22", "db.corp 100.64.0.23",
        "gitlab.corp 100.64.0.24", "wiki.corp 100.64.0.25",
      ])
    #expect(find("10.144.144.3") == ["pi.lab 10.144.144.3"])
  }

  /// What such a network lists is from before.
  @Test func onlyInNetworksThatAreConnected() {
    var home = Fixtures.home
    home.state = .connecting
    #expect(find("nas", in: [home, Fixtures.lab]) == ["nas.lab 10.144.144.2"])
  }

  /// A device whose own address another network has too.
  @Test func bothAddressesOfADevice() {
    let device = Device(id: "nas", name: "nas", addresses: ["10.200.0.2"], localAddresses: ["198.19.63.2"])
    let networks = [network("workshop", device)]
    #expect(find("nas", in: networks) == ["nas.workshop 198.19.63.2"])
    #expect(find("10.200.0.2", in: networks) == ["nas.workshop 10.200.0.2"])
    #expect(find("198.19.63", in: networks) == ["nas.workshop 198.19.63.2"])
  }
}
