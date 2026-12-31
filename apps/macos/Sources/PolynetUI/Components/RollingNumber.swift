import AppKit
import QuartzCore
import SwiftUI

/// A large number that changes all the time. The digits that change roll to the
/// new ones, up if it is larger than before.
///
/// Core Animation moves them: a Text that does it draws the window again for
/// every picture in between, which takes a fifth of a processor core.
struct RollingNumber: View {
  /// Digits, or something else that is as high.
  let text: String
  let value: Double
  let size: CGFloat

  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @Environment(\.controlActiveState) private var state

  var body: some View {
    let font = DigitsView.font(size)
    Digits(text: text, value: value, font: font, isMoving: !reduceMotion && state != .inactive)
      .fixedSize()
      .alignmentGuide(.firstTextBaseline) { _ in font.ascender }
      .accessibilityElement()
      .accessibilityLabel(Text(verbatim: text))
  }
}

private struct Digits: NSViewRepresentable {
  let text: String
  let value: Double
  let font: NSFont
  let isMoving: Bool

  func makeNSView(context: Context) -> DigitsView { DigitsView() }

  func updateNSView(_ view: DigitsView, context: Context) {
    view.show(text, value: value, font: font, isMoving: isMoving)
  }

  func sizeThatFits(_ proposal: ProposedViewSize, nsView: DigitsView, context: Context) -> CGSize? {
    DigitsView.size(of: text, font)
  }
}

private final class DigitsView: NSView {
  private var text = ""
  private var value = 0.0
  private var font = NSFont.systemFont(ofSize: 0)
  /// One for each character, the last one first: the ones stay the ones when
  /// there is another digit in front. Each is in a layer that shows nothing of
  /// what rolls out of its place.
  private var characters: [CATextLayer] = []

  static func font(_ size: CGFloat) -> NSFont {
    let system = NSFont.monospacedDigitSystemFont(ofSize: size, weight: .semibold)
    return system.fontDescriptor.withDesign(.rounded).flatMap { NSFont(descriptor: $0, size: size) } ?? system
  }

  static func size(of text: some StringProtocol, _ font: NSFont) -> CGSize {
    CGSize(
      width: text.reduce(0) { $0 + width(of: $1, font) }, height: ceil(font.ascender - font.descender + font.leading))
  }

  private static func width(of character: Character, _ font: NSFont) -> CGFloat {
    (String(character) as NSString).size(withAttributes: [.font: font]).width
  }

  init() {
    super.init(frame: .zero)
    wantsLayer = true
  }

  required init?(coder: NSCoder) { nil }

  override var isFlipped: Bool { true }

  func show(_ text: String, value: Double, font: NSFont, isMoving: Bool) {
    guard text != self.text || font != self.font else { return }
    let isMoving = isMoving && !self.text.isEmpty
    let isMore = value > self.value
    (self.text, self.value, self.font) = (text, value, font)

    CATransaction.begin()
    CATransaction.setDisableActions(true)
    defer { CATransaction.commit() }
    while characters.count > text.count { characters.removeLast().superlayer?.removeFromSuperlayer() }
    while characters.count < text.count {
      let (place, layer) = (CALayer(), CATextLayer())
      place.masksToBounds = true
      place.addSublayer(layer)
      characters.append(layer)
      self.layer?.addSublayer(place)
    }
    var x = Self.size(of: text, font).width
    let height = Self.size(of: text, font).height
    for (layer, character) in zip(characters, text.reversed()) {
      let width = Self.width(of: character, font)
      x -= width
      layer.superlayer?.frame = CGRect(x: x, y: 0, width: width, height: height)
      layer.frame = CGRect(x: 0, y: 0, width: width, height: height)
      let new = String(character)
      guard (layer.string as? NSAttributedString)?.string != new else { continue }
      if isMoving, layer.string != nil {
        let roll = CATransition()
        roll.type = .push
        roll.subtype = isMore ? .fromTop : .fromBottom
        roll.duration = 0.35
        roll.timingFunction = CAMediaTimingFunction(name: .easeOut)
        layer.add(roll, forKey: "roll")
      }
      layer.string = NSAttributedString(string: new)
    }
    look()
  }

  override func viewDidChangeEffectiveAppearance() {
    super.viewDidChangeEffectiveAppearance()
    look()
  }

  override func viewDidChangeBackingProperties() {
    super.viewDidChangeBackingProperties()
    look()
  }

  /// The color is not the same in another appearance.
  private func look() {
    CATransaction.begin()
    CATransaction.setDisableActions(true)
    effectiveAppearance.performAsCurrentDrawingAppearance {
      let color = NSColor(cgColor: NSColor.labelColor.cgColor) ?? .labelColor
      for layer in characters {
        layer.contentsScale = window?.backingScaleFactor ?? 2
        guard let string = (layer.string as? NSAttributedString)?.string else { continue }
        layer.string = NSAttributedString(string: string, attributes: [.font: font, .foregroundColor: color])
      }
    }
    CATransaction.commit()
  }
}
