import SwiftUI

/// The way from this Mac through a device to an address, as dots on a line.
struct PathDiagram: View {
  let device: Text
  let end: Text
  /// Whether packets can go this way now.
  var isOpen = true
  /// The picture in one sentence.
  let description: LocalizedStringResource

  var body: some View {
    VStack(spacing: 6) {
      HStack(spacing: 0) {
        dot
        line
        dot
        line
        dot.opacity(isOpen ? 1 : 0.3)
      }
      .frame(height: 20)
      Labels {
        Text(L10n.thisMac).line(.caption).foregroundStyle(.secondary)
        device.line(.caption).truncationMode(.middle)
        end.line(.caption).truncationMode(.middle).foregroundStyle(.secondary)
      }
      .monospacedDigit()
    }
    // Like the rows of a card.
    .padding(.horizontal, 14)
    .padding(.top, 14)
    .frame(height: 68, alignment: .top)
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
    .accessibilityElement(children: .ignore)
    .accessibilityLabel(Text(description))
  }

  private var dot: some View { Circle().frame(width: 10, height: 10) }

  private var line: some View {
    HorizontalLine().stroke(style: StrokeStyle(lineWidth: 2, dash: isOpen ? [] : [4, 4])).frame(height: 2)
      .opacity(isOpen ? 1 : 0.3)
  }
}

/// Three texts: at the left, in the middle and at the right. The one in the
/// middle is cut off first, but keeps at least a third of the width.
private struct Labels: Layout {
  private static let space: CGFloat = 8

  func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
    let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
    let ideal = sizes.reduce(2 * Self.space) { $0 + $1.width }
    return CGSize(width: proposal.replacingUnspecifiedDimensions(by: CGSize(width: ideal, height: 0)).width,
      height: sizes.map(\.height).max() ?? 0)
  }

  func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
    let widths = subviews.map { $0.sizeThatFits(.unspecified).width }
    let middle = min(widths[1], max(bounds.width / 3, bounds.width - 2 * (max(widths[0], widths[2]) + Self.space)))
    let side = (bounds.width - middle) / 2 - Self.space
    for (index, (x, anchor, width)) in [
      (bounds.minX, UnitPoint.topLeading, side), (bounds.midX, .top, middle), (bounds.maxX, .topTrailing, side),
    ].enumerated() {
      subviews[index].place(
        at: CGPoint(x: x, y: bounds.minY), anchor: anchor, proposal: ProposedViewSize(width: width, height: nil))
    }
  }
}

private struct HorizontalLine: Shape {
  func path(in rect: CGRect) -> Path {
    Path { path in
      path.move(to: CGPoint(x: rect.minX, y: rect.midY))
      path.addLine(to: CGPoint(x: rect.maxX, y: rect.midY))
    }
  }
}
