import Foundation
import PolynetModel

/// What the forms are filled in with, and the page to log in on.
extension Fixtures {
  public static let loginPage = URL(string: "https://login.tailscale.com/a/1a2b3c4d")!

  public static let workshopSettings = EasyTierSettings(
    networkName: "my-workshop", nodes: ["tcp://node.example.com:11010"], address: "10.200.0.5/24")

  /// Joins a tailnet that is called like this.
  public static func tailscaleForm(_ name: String) -> NetworkForm {
    var form = NetworkForm(joining: .tailscale)
    form.name = name
    return form
  }

  public static var easyTierForm: NetworkForm {
    var form = NetworkForm(joining: .easyTier)
    form.name = "workshop"
    form.networkName = workshopSettings.networkName
    form.secret = "correct-horse"
    form.nodes[0].text = workshopSettings.nodes[0]
    form.address = workshopSettings.address
    return form
  }
}
