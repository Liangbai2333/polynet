import Foundation
import PolynetModel

/// Which icon is in the menu bar.
public struct MenuBarIcon: Equatable {
  /// A dot for each connected network, up to five. Without any the icon is gray.
  let dots: Int
  /// Whether a network needs the user.
  let hasBadge: Bool
  /// For VoiceOver.
  public let text: LocalizedStringResource

  @MainActor
  public init(_ store: AppStore, _ service: Service) { self.init(Shown(store, service)) }

  init(_ shown: Shown) {
    guard case .networks(let status, let isUpdating) = shown else {
      dots = 0
      hasBadge = false
      text =
        switch shown {
        case .nothing, .networks: L10n.appName
        case .welcome: L10n.welcomeTitle
        case .service(let state): state.title
        }
      return
    }
    let headline = Headline(status, isUpdating: isUpdating)
    dots = min(headline.connected, 5)
    hasBadge = headline.troubles > 0
    text =
      if headline.troubles > 0 {
        L10n.menuBarConnectedAttention(count: headline.connected, attention: headline.troubles)
      } else if headline.connected > 0 {
        L10n.menuBarConnected(count: headline.connected)
      } else {
        headline.title.text
      }
  }

  /// The name of its file in assets/icon/menubar.
  public var file: String { hasBadge ? "\(dots)-error" : "\(dots)" }
}
