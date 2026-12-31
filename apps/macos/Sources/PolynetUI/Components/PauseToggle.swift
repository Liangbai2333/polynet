import PolynetModel
import SwiftUI

/// Turns a network off and on. Shows what the user chose at once, and what the
/// daemon says as soon as it answered.
struct PauseToggle: View {
  let network: Network

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @State private var wanted: Bool?

  var body: some View {
    Toggle(
      isOn: Binding(
        get: { wanted ?? !network.isPaused },
        set: { on in
          wanted = on
          let (daemon, name) = (store.daemon, network.name)
          Task {
            await navigator.perform { try await daemon.setPaused(!on, network: name) }
            wanted = nil
          }
        })
    ) {
      Text(L10n.networkEnabled(network: network.name))
    }
    .labelsHidden()
    .toggleStyle(.switch)
    .disabled(wanted != nil)
    .needsDaemon()
  }
}
