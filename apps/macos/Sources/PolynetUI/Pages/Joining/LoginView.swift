import PolynetModel
import SwiftUI

/// What the user sees while they log in in the browser.
public struct LoginView: View {
  private let network: Network.ID
  private let phase: Login.Phase
  private let connected: Int
  private let isCancelling: Bool
  private let reopen: () -> Void
  private let retry: () -> Void
  private let cancel: () -> Void

  /// Connected is how many networks are, for the icon at the end.
  public init(
    network: Network.ID, phase: Login.Phase, connected: Int, isCancelling: Bool = false,
    reopen: @escaping () -> Void = {}, retry: @escaping () -> Void = {}, cancel: @escaping () -> Void = {}
  ) {
    self.network = network
    self.phase = phase
    self.connected = connected
    self.isCancelling = isCancelling
    self.reopen = reopen
    self.retry = retry
    self.cancel = cancel
  }

  public var body: some View {
    ZStack {
      if phase == .connected {
        LoginDone(network: network, connected: connected).transition(.swap)
      } else {
        page.transition(.swap)
      }
    }
  }

  private var page: some View {
    SheetLayout {
      Text(title).line(.sheetTitle).accessibilityAddTraits(.isHeader).swaps(title)
      Text(plain: message).paragraph(.body).foregroundStyle(.secondary).frame(minHeight: TextRole.body.lineHeight)
        .swaps(message)
        .padding(.bottom, 16)
      if hasCard { card.padding(.bottom, 18) }
    } buttons: {
      Button(L10n.cancel, action: cancel).keyboardShortcut(.cancelAction).disabled(isCancelling)
      switch phase {
      case .failed, .unsafeLink, .preparing(.long):
        Button(L10n.retry, action: retry).keyboardShortcut(.defaultAction).disabled(isCancelling)
      case .preparing, .waiting, .interrupted:
        Button(L10n.loginReopen, action: reopen).disabled(isCancelling || !hasPage)
      case .connecting, .connected:
        EmptyView()
      }
    }
  }

  private var hasPage: Bool {
    if case .waiting = phase { true } else { false }
  }

  private var title: LocalizedStringResource {
    switch phase {
    case .failed, .unsafeLink: L10n.networkLoginFailedTitle
    case .connecting, .connected: L10n.networkConnectingTitle(network: network)
    case .preparing, .waiting, .interrupted: L10n.loginTitle
    }
  }

  private var message: LocalizedStringResource {
    switch phase {
    case .preparing(.usual): L10n.loginPreparing
    case .preparing(.long): L10n.loginSlow
    case .preparing(.offline): L10n.loginOffline
    case .waiting(_, .opened): L10n.loginOpened
    case .waiting(_, .replaced): L10n.loginReplaced
    case .waiting(_, .notOpened): L10n.loginNotOpened
    case .connecting, .connected: L10n.loginConnecting
    case .unsafeLink: L10n.loginUnsafeLink
    case .failed(let error): error.text
    case .interrupted: L10n.loginInterrupted
    }
  }

  private var hasCard: Bool {
    if case .failed(let error) = phase { error.detail != nil } else { true }
  }

  private var card: some View {
    HStack(spacing: 12) {
      switch phase {
      case .waiting(let url, _):
        // Everyone knows that it is https, but not that it is not.
        Text(verbatim: url.absoluteString.replacing(/^https:\/\//, with: ""))
          .line(.body).truncationMode(.middle).foregroundStyle(.secondary).textSelection(.enabled)
        Spacer(minLength: 0)
        CopyButton(text: url.absoluteString, title: L10n.loginCopyLink, hasTitle: true)
      case .failed(let error):
        Text(verbatim: error.detail ?? "")
          .paragraph(.body).lineLimit(6).foregroundStyle(.secondary).textSelection(.enabled).padding(.vertical, 11)
        Spacer(minLength: 0)
      case .unsafeLink(let url):
        Text(verbatim: url.absoluteString)
          .line(.body).truncationMode(.middle).foregroundStyle(.secondary).textSelection(.enabled)
        Spacer(minLength: 0)
      case .preparing, .connecting, .connected, .interrupted:
        ProgressView().controlSize(.small).accessibilityLabel(Text(title))
        Spacer(minLength: 0)
      }
    }
    .transition(.swap)
    .padding(.leading, 14)
    .padding(.trailing, 8)
    .frame(maxWidth: .infinity, minHeight: 40)
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
  }
}

/// Shows for a moment that the network has connected, before its page does.
private struct LoginDone: View {
  let network: Network.ID
  let connected: Int

  var body: some View {
    VStack(spacing: 14) {
      ConnectedIcon(connected: connected)
      Text(L10n.loginConnectedTitle(network: network)).line(.sheetTitle).truncationMode(.middle)
    }
    .padding(.horizontal, 24)
    // As large as before, so that the sheet does not jump.
    .frame(width: 440, height: 184)
    .accessibilityElement(children: .combine)
  }
}

extension EnvironmentValues {
  /// Opens a page in the browser and says whether that worked. Pictures of the
  /// screens replace it.
  public var openPage: @MainActor @Sendable (URL) -> Bool {
    get { self[OpenPageKey.self] }
    set { self[OpenPageKey.self] = newValue }
  }
}

private struct OpenPageKey: EnvironmentKey {
  static let defaultValue: @MainActor @Sendable (URL) -> Bool = { NSWorkspace.shared.open($0) }
}
