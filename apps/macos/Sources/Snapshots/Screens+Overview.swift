import PolynetFixtures
import PolynetModel
import SwiftUI

@testable import PolynetUI

extension Screens {
  @MainActor static var overview: [Screen] {
    let (home, corp, lab) = (Fixtures.home, Fixtures.corp, Fixtures.lab)
    let (friends, workshop) = (Fixtures.friends, Fixtures.workshop)
    func overview(_ name: String, _ networks: [Network]) -> Screen {
      .window("2.1-overview-\(name)", FakeDaemon(status: Fixtures.status(networks)))
    }
    return [
      .window("2.1-overview"),
      overview("one", [home]),
      overview("servers", [Fixtures.Other.servers]),
      overview("two", [home, corp]),
      overview("four", [home, corp, lab, friends]),
      overview("five", [home, corp, lab, friends, workshop]),
      overview("one-paused", [home, corp, Fixtures.Other.labPaused]),
      overview("all-paused", [Fixtures.Other.labPaused]),
      overview("trouble", [home, Fixtures.Other.corpLoginExpired, lab]),
      overview(
        "troubles",
        [
          home, Fixtures.Other.corpLoggedOut, Fixtures.Other.friendsNeedsApproval, Fixtures.Other.workshopCannotConnect,
        ]),
      overview("servers-lost", [home, Fixtures.Other.corpServersLost, lab]),
      overview("connecting", [Fixtures.Other.workshopConnecting]),
      overview("none", [Fixtures.Other.workshopFailed]),
      overview("overlaps", [home, lab, Fixtures.Other.overlaps]),
      overview("large", [home, lab, Fixtures.Other.large()]),
      overview("long", [home, lab, Fixtures.Other.long]),
      .window("2.1-overview-offline", FakeDaemon(status: Fixtures.offline)),
    ]
  }
}
