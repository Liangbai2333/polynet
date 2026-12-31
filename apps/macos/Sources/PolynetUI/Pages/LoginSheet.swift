import PolynetModel
import SwiftUI

/// Logs in to a tailnet in the browser and waits until that is done.
struct LoginSheet: View {
  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @Environment(\.openPage) private var openPage
  @State private var login: Login

  init(network: Network.ID) { _login = State(initialValue: Login(network: network)) }

  var body: some View {
    LoginView(
      network: login.network, phase: login.phase, connected: store.connectedCount,
      reopen: { login.reopen(with: openPage) }, retry: login.retry, cancel: { navigator.sheet = nil }
    )
    .task {
      guard await login.run(store.daemon, open: openPage) else { return }
      navigator.page = .network(login.network)
      navigator.sheet = nil
    }
    .onDisappear { login.cancel() }
  }
}

extension AppStore {
  var connectedCount: Int { status?.networks.count { $0.condition == .connected } ?? 0 }
}
