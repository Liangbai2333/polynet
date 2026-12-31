import SwiftUI

/// A row or a card that goes somewhere when it is clicked. The pointer makes
/// it stand out, because nothing else shows that it can be.
struct RowButtonStyle: ButtonStyle {
  /// How far the highlight is from the edges of a row in a card.
  var inset = EdgeInsets(top: 2, leading: 4, bottom: 2, trailing: 4)
  var cornerRadius: CGFloat = 7
  /// Whether it gives way when it is pressed.
  var isSoft = false

  /// For a card: the highlight covers all of it.
  static let card = RowButtonStyle(inset: EdgeInsets(), cornerRadius: 10, isSoft: true)

  func makeBody(configuration: Configuration) -> some View { Highlighted(configuration: configuration, style: self) }

  private struct Highlighted: View {
    let configuration: Configuration
    let style: RowButtonStyle
    @State private var isHovered = false

    private var shape: some Shape { .rect(cornerRadius: style.cornerRadius, style: .continuous) }

    var body: some View {
      configuration.label
        .contentShape(.rect)
        .background {
          shape
            .fill(configuration.isPressed ? Color.primary.opacity(0.1) : isHovered ? Color.selection : .clear)
            .padding(style.inset)
        }
        .contentShape(.focusEffect, shape)
        .scaleEffect(style.isSoft && configuration.isPressed ? 0.97 : 1)
        .animated(configuration.isPressed ? .easeOut(duration: 0.1) : Motion.pop, value: configuration.isPressed)
        .onHover { isHovered = $0 }
    }
  }
}
