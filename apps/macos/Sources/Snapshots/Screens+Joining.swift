import Foundation
import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

/// The first network, and the sheets with forms.
extension Screens {
  @MainActor static var joining: [Screen] {
    [
      form("5.1-join-tailscale", Fixtures.tailscaleForm("friends")),
      form("5.2-join-easytier", Fixtures.easyTierForm),
      form("5.3-name-taken", checked(Fixtures.tailscaleForm("corp"))),
      form("5.3a-long-name-taken", checked(Fixtures.tailscaleForm(longName), networks: [longName])),
      form("5.3b-everything-missing", checked(NetworkForm(joining: .easyTier))),
      form("5.3c-several-nodes", severalNodes),
      form("5.3d-refused", refused),
      login("5.4-login", .waiting(Fixtures.loginPage, .opened)),
      .screen("5.4a-login-long-name") {
        LoginView(network: longName, phase: .connecting, connected: 3)
          .background(Color(nsColor: .windowBackgroundColor))
      },
      login("5.4b-preparing", .preparing(.usual)),
      login("5.4c-slow", .preparing(.long)),
      login("5.4d-offline", .preparing(.offline)),
      login("5.4e-replaced", .waiting(Fixtures.loginPage, .replaced)),
      login("5.4f-not-opened", .waiting(Fixtures.loginPage, .notOpened)),
      login("5.4g-interrupted", .interrupted),
      login(
        "5.4h-failed",
        .failed(
          .refused([Problem(code: "login_failed", params: ["network": "friends", "detail": "auth path not found"])]))),
      login("5.4i-unsafe-link", .unsafeLink(URL(string: "http://hs.example.com/register/1a2b3c4d")!)),
      login("5.4j-connecting", .connecting),
      login("5.4k-connected", .connected),
      login("5.4l-connected-first", .connected, connected: 1),
      settings("6.1-settings-tailscale", "home", .tailscale(TailscaleSettings(hostName: "my-mac"))),
      settings("6.1b-long-name", longName, .tailscale(TailscaleSettings(controlURL: "https://hs.example.com"))),
      settings("6.2-settings-easytier", "workshop", .easyTier(Fixtures.workshopSettings)),
      sheet("6.2b-many-nodes") { SettingsSheet(manyNodes) },
      sheet("6.3-node-malformed") { SettingsSheet(malformedNode) },
      .window("7.2-no-networks", FakeDaemon(status: Fixtures.status([]))),
      .screen("7.7-choose-kind", size: MainWindow.size, FakeDaemon(status: Fixtures.status([]))) {
        WelcomePage(installsService: true, isChoosing: true).background(Color(nsColor: .textBackgroundColor))
      },
    ]
  }

  @MainActor private static func sheet(_ name: String, @ViewBuilder _ view: @escaping () -> some View) -> Screen {
    .screen(name) {
      Fresh(content: view).background(Color(nsColor: .windowBackgroundColor))
        // Otherwise, drawing the pictures would open pages in the browser.
        .environment(\.openPage, { _ in true })
    }
  }

  @MainActor private static func form(_ name: String, _ form: NetworkForm) -> Screen {
    sheet(name) { JoinSheet(form) }
  }

  @MainActor private static func login(_ name: String, _ phase: Login.Phase, connected: Int = 3) -> Screen {
    sheet(name) { LoginView(network: "friends", phase: phase, connected: connected) }
  }

  @MainActor private static func settings(_ name: String, _ network: String, _ settings: NetworkSettings) -> Screen {
    var daemon = FakeDaemon(status: Fixtures.status([Fixtures.home, Fixtures.workshop]))
    daemon.settings = settings
    return .sheet(name, daemon, .settings(network))
  }

  @MainActor private static func editor(_ settings: EasyTierSettings) -> SettingsEditor {
    let editor = SettingsEditor(network: "workshop")
    editor.show(.easyTier(settings), defaultHostName: "my-mac")
    return editor
  }

  @MainActor private static var malformedNode: SettingsEditor {
    let editor = editor(Fixtures.workshopSettings)
    editor.form?.nodes[0].text = "node.example.com"
    editor.form?.check(networks: [])
    return editor
  }

  @MainActor private static var manyNodes: SettingsEditor {
    var settings = Fixtures.workshopSettings
    settings.nodes = (1...12).map { "tcp://node-\($0).example.com:11010" }
    return editor(settings)
  }

  /// As long as a name can be.
  private static let longName = "the-computers-of-everybody-in-the-workshop-on-the-third-floor-a"

  private static func checked(
    _ form: NetworkForm, networks: [Network.ID] = ["home", "corp", "lab"]
  ) -> NetworkForm {
    var form = form
    form.check(networks: networks)
    return form
  }

  private static var severalNodes: NetworkForm {
    var form = Fixtures.easyTierForm
    for node in ["udp://203.0.113.9:11010", "node.example.com"] {
      _ = form.addNode()
      form.nodes[form.nodes.count - 1].text = node
    }
    form.address = "10.200.0.5"
    return checked(form)
  }

  private static var refused: NetworkForm {
    var form = Fixtures.tailscaleForm("friends")
    form.refuse(.unreachable, networks: [])
    return form
  }
}
