import SwiftUI

/// The app icon with dots for networks, up to five. A new one comes on, and the
/// others move over for it.
struct LiveIcon: View {
  /// Whether each dot is filled.
  private let dots: [Bool]
  private let size: CGFloat
  private let isWhole: Bool

  /// A dot for each connected network. isWhole shows the whole letter, as the
  /// icon in the Finder does, instead of a larger one that goes to the edge.
  init(connected: Int, size: CGFloat = 52, isWhole: Bool = false) {
    dots = Self.dots(for: Array(repeating: true, count: max(connected, 0)))
    self.size = size
    self.isWhole = isWhole
  }

  /// A dot for each network, which says whether it is connected. The dots of the
  /// others are circles.
  init(networks: [Bool], size: CGFloat = 52) {
    dots = Self.dots(for: networks)
    self.size = size
    isWhole = false
  }

  /// The networks that get a dot. The connected ones come first, so that there
  /// are always as many filled dots as in the menu bar.
  static func dots(for networks: [Bool]) -> [Bool] {
    var circles = max(positions.count - 1 - networks.count(where: \.self), 0)
    let dots = networks.filter { isConnected in
      if !isConnected { circles -= 1 }
      return isConnected || circles >= 0
    }
    return Array(dots.prefix(positions.count - 1))
  }

  var body: some View {
    // All lengths are parts of the ring's radius, as in assets/icon/generate.py.
    let radius = size * (isWhole ? 232 / 824 : 0.4)
    let center = isWhole ? CGPoint(x: size * 418 / 824, y: size * 334 / 824) : CGPoint(x: size / 2, y: size / 2)
    let bottom = isWhole ? size * 722 / 824 : size
    ZStack(alignment: .topLeading) {
      Color.honey
      circle(center, radius * 0.87).fill(Color.cream)
      Letter.app.path(center: center, radius: radius, bottom: bottom).fill(Color.ink, style: FillStyle(eoFill: true))
      ForEach(0..<Self.positions.count - 1, id: \.self) { index in
        let isThere = index < dots.count
        // One that is not there waits where it would be the last one.
        let (offsets, dot) = Self.positions[isThere ? dots.count : index + 1]
        let dotRadius = dot / 6.5 * radius * 0.9
        // A dot is a circle with a line that goes to its middle.
        Circle().strokeBorder(Color.ink, lineWidth: isThere && !dots[index] ? dotRadius * 0.35 : dotRadius)
          .frame(width: 2 * dotRadius, height: 2 * dotRadius)
          .scaleEffect(isThere ? 1 : 0.1)
          .opacity(isThere ? 1 : 0)
          .position(x: center.x + offsets[index].x / 6.5 * radius, y: center.y + offsets[index].y / 6.5 * radius)
      }
    }
    .animated(Motion.pop, value: dots)
    .frame(width: size, height: size)
    .clipShape(.rect(cornerRadius: size / 4, style: .continuous))
    .accessibilityHidden(true)
  }

  /// The menu bar icon has the same dots: offsets from the center and radius,
  /// for a ring with a radius of 6.5. Three go around clockwise.
  private static let positions: [([CGPoint], CGFloat)] = [
    ([], 0),
    ([.zero], 2),
    ([CGPoint(x: -1.75, y: 1.75), CGPoint(x: 1.75, y: -1.75)], 1.55),
    ([CGPoint(x: 0, y: -2.1), CGPoint(x: 2, y: 1.4), CGPoint(x: -2, y: 1.4)], 1.45),
    (
      [
        CGPoint(x: -1.75, y: -1.75), CGPoint(x: 1.75, y: -1.75), CGPoint(x: -1.75, y: 1.75), CGPoint(x: 1.75, y: 1.75),
      ], 1.25
    ),
    (
      [
        CGPoint(x: -2.15, y: -2.15), CGPoint(x: 2.15, y: -2.15), .zero, CGPoint(x: -2.15, y: 2.15),
        CGPoint(x: 2.15, y: 2.15),
      ], 1.1
    ),
  ]
}

/// The P of the menu bar icon without any dots. Fill it with FillStyle(eoFill:
/// true).
struct LetterIcon: Shape {
  func path(in rect: CGRect) -> Path {
    // As high as the frame. In the menu bar the letter is 16 high.
    let unit = rect.height / 16
    return Letter.menuBar.path(
      center: CGPoint(x: rect.midX, y: rect.minY + 6.5 * unit), radius: 6.5 * unit, bottom: rect.maxY)
  }
}

/// The P: a ring and a stem that an arc joins. All lengths are parts of the
/// ring's radius, as in assets/icon/generate.py.
private struct Letter {
  let ring: CGFloat
  let stem: CGFloat
  let fillet: CGFloat

  static let app = Letter(ring: 70 / 232, stem: 92 / 232, fillet: 90 / 232)
  static let menuBar = Letter(ring: 1.4 / 6.5, stem: 2 / 6.5, fillet: 2.2 / 6.5)

  func path(center: CGPoint, radius: CGFloat, bottom: CGFloat) -> Path {
    let left = center.x - radius
    let right = left + radius * stem
    let fillet = radius * fillet
    let dx = right + fillet - center.x
    let reach = radius + fillet
    let filletCenter = CGPoint(x: right + fillet, y: center.y + (reach * reach - dx * dx).squareRoot())
    let angle = Angle(radians: atan2(filletCenter.y - center.y, dx))
    var path = Path()
    path.addArc(center: center, radius: radius, startAngle: .degrees(180), endAngle: angle, clockwise: false)
    path.addArc(
      center: filletCenter, radius: fillet, startAngle: angle + .degrees(180), endAngle: .degrees(180), clockwise: true)
    path.addLine(to: CGPoint(x: right, y: bottom))
    path.addLine(to: CGPoint(x: left, y: bottom))
    path.closeSubpath()
    path.addPath(circle(center, radius * (1 - ring)))
    return path
  }
}

private func circle(_ center: CGPoint, _ radius: CGFloat) -> Path {
  Path(ellipseIn: CGRect(x: center.x - radius, y: center.y - radius, width: 2 * radius, height: 2 * radius))
}
