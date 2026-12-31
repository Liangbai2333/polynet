import Observation
import PolynetModel
import SwiftUI

/// Asks before a network is removed.
struct RemoveSheet: View {
  let network: Network.ID

  @Environment(Navigator.self) private var navigator

  var body: some View {
    ConfirmSheet(
      network: network, title: L10n.removeTitle(network: network), message: message, button: L10n.remove,
      isDestructive: true
    ) { daemon in
      try await daemon.remove(network: network)
    } done: {
      navigator.page = .overview
    }
  }

  private func message(_ network: Network?) -> LocalizedStringResource {
    if network?.kind == .easyTier { return L10n.removeEasyTierMessage }
    // The daemon cannot log out of a network that does not run.
    return network?.condition == .paused ? L10n.removePausedMessage : L10n.removeTailscaleMessage
  }
}

/// Asks before the user is logged out of a tailnet.
struct LogOutSheet: View {
  let network: Network.ID

  var body: some View {
    ConfirmSheet(
      network: network, title: L10n.logOutTitle(network: network),
      message: { _ in L10n.logOutMessage(network: network) }, button: L10n.logOut
    ) { daemon in
      try await daemon.logout(network: network)
    }
  }
}

/// A question about a network. The sheet stays until the daemon has done it,
/// and says why if it did not.
private struct ConfirmSheet: View {
  let network: Network.ID
  let title: LocalizedStringResource
  let message: (Network?) -> LocalizedStringResource
  let button: LocalizedStringResource
  var isDestructive = false
  let action: @Sendable (any Daemon) async throws -> Void
  var done: () -> Void = {}

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @State private var request = ConfirmedRequest()
  /// The network when the sheet opened. The daemon does not have it any more
  /// just before the sheet closes, and the text should not change then.
  @State private var opened: Network?

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      Text(title).paragraph(.sheetTitle).frame(minHeight: TextRole.sheetTitle.lineHeight).padding(.bottom, 2)
        .accessibilityAddTraits(.isHeader)
      Text(message(opened ?? current)).paragraph(.body).foregroundStyle(.secondary)
        .frame(minHeight: TextRole.body.lineHeight)
      if let error = request.error {
        // Verbatim, or an address in the daemon's words would become a link.
        Text(plain: error.text).paragraph(.body).foregroundStyle(Color.mistake)
          .textSelection(.enabled).padding(.top, 10)
      }
      HStack(spacing: 8) {
        if request.isRunning { ProgressView().controlSize(.small) }
        Spacer(minLength: 0)
        Button(L10n.cancel, role: .cancel) { navigator.sheet = nil }.keyboardShortcut(.cancelAction)
        confirmButton
      }
      // The daemon goes on even if nobody waits for its answer, which takes a
      // few seconds at most.
      .disabled(request.isRunning)
      .padding(.top, 18)
    }
    .padding(.init(top: 22, leading: 24, bottom: 20, trailing: 24))
    .frame(width: 440)
    .interactiveDismissDisabled(request.isRunning)
    .onAppear { opened = current }
  }

  private var current: Network? { store.status?.networks.first { $0.id == network } }

  @ViewBuilder private var confirmButton: some View {
    if isDestructive {
      // Return does not do what cannot be undone.
      Button(role: .destructive, action: confirm) {
        // Before macOS 26 the tint does not make the text red.
        if request.isRunning { Text(button) } else { Text(button).foregroundStyle(.red) }
      }
      .buttonStyle(.bordered)
      .tint(.red)
    } else {
      Button(button, action: confirm).buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction)
    }
  }

  private func confirm() {
    let daemon = store.daemon
    Task {
      if await request.run({ try await action(daemon) }) {
        done()
        navigator.sheet = nil
      } else if let error = request.error {
        AccessibilityNotification.Announcement(String(localized: error.text)).post()
      }
    }
  }
}

/// A request to the daemon that the user confirmed.
@MainActor
@Observable
final class ConfirmedRequest {
  private(set) var isRunning = false
  /// Why the last attempt failed.
  private(set) var error: DaemonError?

  /// Returns whether it worked.
  func run(_ action: () async throws -> Void) async -> Bool {
    guard !isRunning else { return false }
    isRunning = true
    defer { isRunning = false }
    error = nil
    do {
      try await action()
      return true
    } catch {
      self.error = Failure(error).error
      return false
    }
  }
}
