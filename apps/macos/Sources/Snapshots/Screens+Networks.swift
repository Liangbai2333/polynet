import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

extension Screens {
  @MainActor static var networks: [Screen] {
    let all = Fixtures.status()
    /// The networks of the design, with one that is added or takes the place of
    /// the one with its name.
    func status(with network: Network) -> DaemonStatus {
      var status = all
      if let index = status.networks.firstIndex(where: { $0.id == network.id }) {
        status.networks[index] = network
      } else {
        status.networks.append(network)
      }
      return status
    }
    func page(_ name: String, _ network: Network, height: CGFloat = MainWindow.size.height) -> Screen {
      .screen(
        name, size: CGSize(width: MainWindow.size.width, height: height), FakeDaemon(status: status(with: network)),
        page: .network(network.id)
      ) { MainWindow() }
    }
    return [
      page("4.1-home", Fixtures.home),
      page("4.1-home-whole", Fixtures.home, height: 660),
      page("4.2-corp", Fixtures.corp),
      page("4.3-lab", Fixtures.lab),
      page("4.3-lab-whole", Fixtures.lab, height: 620),
      page("4.3-overlaps", Fixtures.Other.overlaps, height: 760),
      page("4.3-long", Fixtures.Other.long, height: 640),
      page("4.3-large", Fixtures.Other.large()),
      .window(
        "4.3-servers", FakeDaemon(status: Fixtures.status([Fixtures.Other.servers])), page: .network("home")),
      page("4.5-paused", Fixtures.Other.labPaused),
      page("4.6-login-expired", Fixtures.Other.corpLoginExpired),
      page("4.6-login-failed", Fixtures.Other.corpLoginFailed),
      page("4.7-cannot-connect", Fixtures.Other.workshopCannotConnect),
      page("4.7-cannot-connect-tailnet", Fixtures.Other.friendsCannotConnect),
      page("4.7-fake-ip", Fixtures.Other.workshopFakeIP),
      page("4.7-servers-lost", Fixtures.Other.corpServersLost),
      page("4.7-servers-fake-ip", Fixtures.Other.corpServersFakeIP),
      page("4.7-start-failed", Fixtures.Other.workshopFailed),
      .window("4.7-offline", FakeDaemon(status: Fixtures.offline), page: .network("workshop")),
      .sheet("4.8-remove", FakeDaemon(), .remove("home")),
      .sheet("4.8-remove-easytier", FakeDaemon(), .remove("lab")),
      .sheet("4.8-remove-long", FakeDaemon(status: status(with: Fixtures.Other.long)), .remove(Fixtures.Other.long.id)),
      .sheet("4.9-log-out", FakeDaemon(), .logOut("home")),
      page("4.10-needs-login", Fixtures.Other.corpLoggedOut),
      page("5.5-needs-approval", Fixtures.Other.friendsNeedsApproval),
      page("5.6-friends", Fixtures.friends),
      page("5.7-workshop", Fixtures.workshop),
      page("5.8-connecting", Fixtures.Other.workshopConnecting),
    ]
  }
}
