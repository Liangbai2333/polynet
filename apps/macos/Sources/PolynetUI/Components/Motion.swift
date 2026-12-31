import SwiftUI

/// How long things take to move. The user has to see where something went, but
/// never waits for it: everything can be clicked at once.
enum Motion {
  /// For what is small or happens often: a selection, a part that opens.
  static let short = Animation.smooth(duration: 0.28)
  /// For what goes across the page, or becomes something else.
  static let long = Animation.smooth(duration: 0.4)
  /// For what changes often. Only for those who look at it, because it takes a
  /// tenth of a processor core.
  static let steady = Animation.smooth(duration: 0.3)
  /// For what comes on, like the dot of a network.
  static let pop = Animation.spring(duration: 0.45, bounce: 0.35)
}

extension View {
  /// Like animation(_:value:), but not for those who want less motion.
  func animated(_ animation: Animation, value: some Equatable) -> some View {
    modifier(Animated(animation: animation, value: value))
  }

  /// The same for what changes every second: it only moves in the window that the
  /// user works in.
  func animatedSteadily(value: some Equatable) -> some View { modifier(AnimatedSteadily(value: value)) }
}

/// A text with a number: the digits that change roll to the new ones, up if it is
/// larger than before.
struct RollingText: View {
  let text: String
  let value: Double

  init(_ text: String, value: Double) {
    self.text = text
    self.value = value
  }

  var body: some View {
    // A change that nobody can see is none.
    Text(verbatim: text).contentTransition(.numericText(value: value)).animatedSteadily(value: text)
  }
}

private struct AnimatedSteadily<Value: Equatable>: ViewModifier {
  let value: Value

  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @Environment(\.controlActiveState) private var state

  func body(content: Content) -> some View {
    content.animation(reduceMotion || state == .inactive ? nil : Motion.steady, value: value)
  }
}

private struct Animated<Value: Equatable>: ViewModifier {
  let animation: Animation
  let value: Value

  @Environment(\.accessibilityReduceMotion) private var reduceMotion

  func body(content: Content) -> some View { content.animation(reduceMotion ? nil : animation, value: value) }
}

extension AnyTransition {
  /// For a page that takes the place of another. What goes is gone at once, so
  /// that there are never two on top of each other.
  static func page(y: CGFloat = 8, isReduced: Bool) -> AnyTransition {
    let move = isReduced ? .opacity : AnyTransition.opacity.combined(with: .offset(y: y))
    return .asymmetric(
      insertion: move.animation(.smooth(duration: 0.28).delay(0.08)), removal: .opacity.animation(.easeOut(duration: 0.08)))
  }
}

extension AnyTransition {
  /// For what takes the place of something else where it is. Again what goes is
  /// gone first.
  static var swap: AnyTransition {
    .asymmetric(
      insertion: .opacity.animation(.easeOut(duration: 0.2).delay(0.08)),
      removal: .opacity.animation(.easeOut(duration: 0.08)))
  }
}

extension View {
  /// For what is another one when the id is: one fades out, and then the next one
  /// in. Nothing moves. Where the system's buttons are, nothing may, because they
  /// do not move together with the rest.
  func swaps(_ id: some Hashable) -> some View { self.id(id).transition(.swap) }

  func swaps(_ text: LocalizedStringResource) -> some View { swaps(String(localized: text)) }
}

// MARK: From a tile to a page

/// Something that is on the page with all devices and on the page of one, and
/// goes from the one place to the other.
struct Shared: Hashable {
  enum Part { case symbol, name, card }

  let item: DeviceItem
  /// A device can be there twice: in its network, and among those in use.
  var isInUse = false

  fileprivate struct ID: Hashable {
    let shared: Shared
    let part: Part
  }
}

extension EnvironmentValues {
  /// Where the places are known. Nil if nothing goes from one to another.
  @Entry var places: Namespace.ID?
}

extension View {
  /// Says that this is the part of what is shared, in the place where it is now.
  /// Symbols and names keep their size on the way; a card takes the size of the
  /// other.
  func place(of part: Shared.Part, _ shared: Shared?) -> some View { modifier(Place(shared: shared, part: part)) }

  /// For everything else on the page: it comes once what is shared is almost in
  /// its place.
  func follows(_ isThere: Bool) -> some View {
    opacity(isThere ? 1 : 0).animated(.smooth(duration: 0.25).delay(0.2), value: isThere)
  }
}

private struct Place: ViewModifier {
  let shared: Shared?
  let part: Shared.Part

  @Environment(\.places) private var places
  @Environment(\.accessibilityReduceMotion) private var reduceMotion

  func body(content: Content) -> some View {
    if let places, let shared, !reduceMotion {
      content.matchedGeometryEffect(
        id: Shared.ID(shared: shared, part: part), in: places, properties: part == .card ? .frame : .position,
        anchor: part == .name ? .leading : .center)
    } else {
      content
    }
  }
}
