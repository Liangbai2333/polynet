import SwiftUI

/// A button that is only a text in the accent color, for the edges of the
/// window and the panel.
struct TextLinkStyle: ButtonStyle {
  var role = TextRole.body

  @Environment(\.isEnabled) private var isEnabled

  func makeBody(configuration: Configuration) -> some View {
    configuration.label
      .line(role)
      .foregroundStyle(isEnabled ? AnyShapeStyle(.tint) : AnyShapeStyle(.tertiary))
      .opacity(configuration.isPressed ? 0.6 : 1)
      .contentShape(.rect)
  }
}

extension ButtonStyle where Self == TextLinkStyle {
  static var textLink: TextLinkStyle { TextLinkStyle() }
  static func textLink(_ role: TextRole) -> TextLinkStyle { TextLinkStyle(role: role) }
}
