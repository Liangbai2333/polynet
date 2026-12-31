import PolynetModel
import SwiftUI

/// What every sheet with something to fill in or to wait for looks like: a
/// title, what it is about, and buttons at the bottom right.
struct SheetLayout<Content: View, Buttons: View>: View {
  @ViewBuilder var content: Content
  @ViewBuilder var buttons: Buttons

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      content
      HStack(spacing: 8) {
        Spacer(minLength: 0)
        buttons
      }
    }
    .padding(.init(top: 24, leading: 24, bottom: 20, trailing: 24))
    .frame(width: 440)
  }
}

/// Rows with a label on the left and a field on the right. The labels are all as
/// wide as the longest.
///
/// A Grid does not make room for a second line under a field.
struct FormRows: Layout {
  private static let labelWidth: CGFloat = 76
  private static let columnSpacing: CGFloat = 12
  private static let rowSpacing: CGFloat = 10

  func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
    let width = proposal.width ?? 392
    let heights = rows(subviews, width: width).map(\.height)
    return CGSize(width: width, height: heights.reduce(0, +) + Self.rowSpacing * CGFloat(max(heights.count - 1, 0)))
  }

  func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
    var y = bounds.minY
    for row in rows(subviews, width: bounds.width) {
      let labelEnd = bounds.maxX - row.width - Self.columnSpacing
      row.label.place(at: CGPoint(x: labelEnd, y: y), anchor: .topTrailing, proposal: .unspecified)
      let fieldSize = ProposedViewSize(width: row.width, height: nil)
      row.field.place(at: CGPoint(x: bounds.maxX, y: y), anchor: .topTrailing, proposal: fieldSize)
      y += row.height + Self.rowSpacing
    }
  }

  private struct Row {
    let label, field: LayoutSubview
    /// Of the field, which is the higher of the two.
    let width, height: CGFloat
  }

  /// Every FormRow is two views.
  private func rows(_ subviews: Subviews, width: CGFloat) -> [Row] {
    let labels = stride(from: 0, to: subviews.count - 1, by: 2)
    let labelWidth = labels.map { subviews[$0].sizeThatFits(.unspecified).width }.reduce(Self.labelWidth, max)
    let width = width - labelWidth - Self.columnSpacing
    return labels.map { index in
      let field = subviews[index + 1]
      let height = field.sizeThatFits(ProposedViewSize(width: width, height: nil)).height
      return Row(label: subviews[index], field: field, width: width, height: height)
    }
  }
}

/// A field in FormRows, and under it what is wrong with it or, if nothing is,
/// what it is for.
struct FormRow<Field: View, Note: View>: View {
  let title: LocalizedStringResource?
  let mistake: LocalizedStringResource?
  let height: CGFloat
  @ViewBuilder var field: Field
  @ViewBuilder var note: Note

  /// Without a title, the field belongs to the row above.
  init(
    _ title: LocalizedStringResource?, mistake: LocalizedStringResource? = nil, height: CGFloat = 24,
    @ViewBuilder field: () -> Field, @ViewBuilder note: () -> Note = { EmptyView() }
  ) {
    self.title = title
    self.mistake = mistake
    self.height = height
    self.field = field()
    self.note = note()
  }

  var body: some View {
    Group {
      if let title { Text(title).line(.body) } else { Color.clear.frame(width: 0) }
    }
    .frame(height: height)
    .accessibilityHidden(true)
    VStack(alignment: .leading, spacing: 4) {
      field.frame(height: height)
      if let mistake {
        Text(plain: mistake).paragraph(.caption).foregroundStyle(Color.mistake).frame(minHeight: TextRole.caption.lineHeight)
          .transition(.swap)
      } else {
        note.transition(.swap)
      }
    }
    .frame(maxWidth: .infinity, alignment: .leading)
  }
}

/// A line under a field that says what it is for.
struct FormNote: View {
  let text: LocalizedStringResource

  init(_ text: LocalizedStringResource) { self.text = text }

  var body: some View { Text(text).line(.caption).foregroundStyle(.secondary) }
}

/// Why a form could not be sent, if that is about none of its fields. It also
/// makes the room between the fields and the buttons.
struct FormFailure: View {
  let error: DaemonError?
  var room: CGFloat = 28

  var body: some View {
    if let error {
      Text(plain: error.text).paragraph(.caption).foregroundStyle(Color.mistake).padding(.top, 14).padding(.bottom, 18)
        .transition(.swap)
    } else {
      Color.clear.frame(height: room)
    }
  }
}

extension AnyTransition {
  /// For what takes the place of something else: it comes from where offset
  /// says, and goes back there. What goes is gone before the rest can be read,
  /// so that there are never two texts on top of each other.
  static func step(x: CGFloat = 0, y: CGFloat = 0, isReduced: Bool) -> AnyTransition {
    let move = isReduced ? .opacity : AnyTransition.opacity.combined(with: .offset(x: x, y: y))
    return .asymmetric(
      insertion: move.animation(.smooth(duration: 0.35).delay(0.1)), removal: move.animation(.easeOut(duration: 0.12)))
  }
}
