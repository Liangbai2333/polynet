import AppKit
import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

/// The devices page.
extension Screens {
  @MainActor static var devices: [Screen] {
    let nas = DeviceKey(network: "home", device: "nas")
    let phone = DeviceKey(network: "home", device: "phone")
    var resolving = FakeDaemon()
    resolving.destinations = Fixtures.sharedAddress
    var naming = FakeDaemon()
    naming.destinations = [Fixtures.sharedAddress[1]]
    var outside = FakeDaemon()
    outside.destinations = [
      Destination(network: "corp", device: "", address: "203.0.113.80", localAddress: "203.0.113.80")
    ]
    var disconnected = FakeDaemon()
    disconnected.error = .refused([Problem(code: "network_paused", params: ["network": "lab"])])
    let troubled = FakeDaemon(status: Fixtures.troubledDevices)
    let paused = FakeDaemon(status: Fixtures.status([Fixtures.home, Fixtures.lab].map(paused)))
    let servers = FakeDaemon(status: Fixtures.status([Fixtures.Other.servers]))
    let large = FakeDaemon(status: Fixtures.status([Fixtures.Other.large()]))
    let camera = DeviceItem.address(network: "home", "10.0.5.20")
    return [
      page("3.1-all", latencies: Fixtures.latencies(around: 8)),
      page("3.1-all-quiet", isQuiet: true),
      page("3.1-servers", servers, latencies: [.microseconds(700)]),
      page("3.1-large", large),
      page("3.1-long-names", troubled, isQuiet: true),
      page("3.1-paused", paused),
      page("3.2-search", typing: "NA"),
      page("3.2-search-servers", servers, typing: "us"),
      page("3.2-search-address", resolving, typing: "10.0.5.20"),
      page("3.2-search-nothing", typing: "printer"),
      page("3.2-search-paused", disconnected, typing: "camera.lab"),
      page("3.3-direct", item: .device(nas), latencies: Fixtures.latencies(around: 8)),
      page("3.3-relayed", item: .device(phone), latencies: Fixtures.latencies(around: 86)),
      page("3.3-offline", item: .device(DeviceKey(network: "home", device: "old-laptop"))),
      page("3.3-connecting", item: .device(DeviceKey(network: "corp", device: "wiki"))),
      page(
        "3.3-first-second", servers, item: .device(DeviceKey(network: "home", device: "macbook-pro-studio")),
        latencies: [.microseconds(700), .microseconds(800)]),
      page(
        "3.3-mapped", troubled, item: .device(DeviceKey(network: "lab", device: "nas")),
        latencies: Fixtures.latencies(around: 0.4)),
      page(
        "3.3-relayed-by-device", troubled, item: .device(DeviceKey(network: "lab", device: "pi")),
        latencies: Fixtures.latencies(around: 23).enumerated().map { 40...46 ~= $0.offset ? nil : $0.element }),
      page(
        "3.3-relayed-by-unknown", troubled, item: .device(DeviceKey(network: "lab", device: "router")),
        latencies: Fixtures.latencies(around: 23).dropLast(3) + [nil]),
      page("3.3-long-names", troubled, item: .device(DeviceKey(network: Fixtures.longName, device: "long"))),
      page("3.4-address", resolving, item: camera, typing: "10.0.5.20"),
      page("3.4-domain", naming, item: .address(network: "lab", "10.0.5.20"), typing: "camera.lab.example.com"),
      page("3.4-domain-outside", outside, item: .address(network: "corp", "203.0.113.80"), typing: "www.example.com"),
    ]
  }

  private static func paused(_ network: Network) -> Network {
    Network(name: network.name, kind: network.kind, state: .stopped, isPaused: true)
  }

  /// After some time with a device, or with a search. If it is quiet, no device
  /// is in use.
  @MainActor private static func page(
    _ name: String, _ daemon: FakeDaemon = FakeDaemon(), item: DeviceItem? = nil, latencies: [Duration?] = [],
    typing text: String = "", isQuiet: Bool = false
  ) -> Screen {
    let view = Fresh { DevicesWindow(daemon: daemon, item: item, latencies: latencies, typed: text, isQuiet: isQuiet) }
    return Screen(name: name, size: MainWindow.size, view: AnyView(view))
  }
}

private struct DevicesWindow: View {
  @State private var store: AppStore
  @State private var service: Service
  @State private var navigator: Navigator
  @State private var clock = InstantClock()
  private let item: DeviceItem?
  private let typed: String

  init(daemon: FakeDaemon, item: DeviceItem?, latencies: [Duration?], typed: String, isQuiet: Bool) {
    let store = AppStore(
      daemon: ScriptedDaemon(daemon, latencies: latencies), connection: .connected(daemon.status),
      traffic: isQuiet ? TrafficMeter() : Fixtures.traffic(of: daemon.status))
    self.store = store
    self.item = item
    self.typed = typed
    service = Service(store: store, manager: FakeServiceManager(), bundledVersion: "v0.2.0")
    // An address can only be shown after it was searched for.
    navigator = Navigator(page: .devices(typed.isEmpty ? item : nil))
  }

  var body: some View {
    MainWindow().environment(store).environment(service).environment(navigator).environment(\.clock, clock)
      .background(Typing(text: typed))
      .task {
        guard !typed.isEmpty, let item else { return }
        try? await Task.sleep(for: .milliseconds(25))
        navigator.page = .devices(item)
      }
  }
}

/// Types into the search field of the window, as the user would.
private struct Typing: NSViewRepresentable {
  let text: String

  func makeNSView(context: Context) -> NSView { NSView() }

  func updateNSView(_ view: NSView, context: Context) {
    guard !text.isEmpty else { return }
    Task {
      guard let field = view.window?.contentView.flatMap(Self.searchField) else { return }
      field.stringValue = text
      field.sendAction(field.action, to: field.target)
    }
  }

  private static func searchField(in view: NSView) -> NSSearchField? {
    view as? NSSearchField ?? view.subviews.lazy.compactMap(searchField).first
  }
}
