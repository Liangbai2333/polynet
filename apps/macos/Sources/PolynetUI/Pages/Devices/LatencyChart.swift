import AppKit
import PolynetModel
import QuartzCore
import SwiftUI

/// The last minute of measurements as a line that ends with the latest one and
/// goes on evenly. There are gaps where the device did not answer. In the
/// beginning the seconds are farther apart, so that there is something to see
/// soon.
struct LatencyChart: View {
  let samples: [LatencyMonitor.Sample]

  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @Environment(\.controlActiveState) private var state

  var body: some View {
    Line(samples: samples, isMoving: !reduceMotion && state != .inactive).accessibilityHidden(true)
  }

  /// Which times and latencies are where.
  ///
  /// The middle one is halfway up, so that the line stays where it is when a
  /// single answer takes long. Small differences are not made to look large.
  struct Scale: Equatable {
    /// How much time there is on the chart at least.
    private static let start = 15.0

    /// The time at the right end, in seconds.
    var latest: Double
    /// From the left edge to there.
    var time: Double
    /// In milliseconds.
    var median: Double
    /// From halfway up to the top.
    var reach: Double

    /// Nil if nothing was answered.
    init?(_ samples: [LatencyMonitor.Sample]) {
      let sorted = samples.compactMap(\.result.milliseconds).sorted()
      guard let first = samples.first?.seconds, let last = samples.last?.seconds, let lowest = sorted.first,
        let highest = sorted.last
      else { return nil }
      latest = last
      time = max(last - first, Self.start)
      median = sorted[sorted.count / 2]
      reach = max(highest - median, median - lowest, median / 2, 1)
    }

    /// x from 0 at the left edge to 1, y from 0 at the top to the height. Nil if
    /// there was no answer.
    func point(_ sample: LatencyMonitor.Sample, in height: CGFloat) -> CGPoint? {
      sample.result.milliseconds.map {
        CGPoint(x: 1 - (latest - sample.seconds) / time, y: (1 - ($0 - median) / reach) / 2 * height)
      }
    }
  }
}

extension LatencyMonitor.Sample {
  fileprivate var seconds: Double { time / .seconds(1) }
}

extension LatencyMonitor.Result {
  fileprivate var milliseconds: Double? { latency.map { $0 / .milliseconds(1) } }
}

/// The line moves all the time, so Core Animation does it: drawn by SwiftUI, it
/// took a third of a processor core.
private struct Line: NSViewRepresentable {
  let samples: [LatencyMonitor.Sample]
  let isMoving: Bool

  func makeNSView(context: Context) -> LineView { LineView() }

  func updateNSView(_ view: LineView, context: Context) { view.show(samples, isMoving: isMoving) }

  func sizeThatFits(_ proposal: ProposedViewSize, nsView: LineView, context: Context) -> CGSize? {
    proposal.replacingUnspecifiedDimensions()
  }
}

private final class LineView: NSView {
  private static let dot: CGFloat = 7
  /// Between the latest sample and the right edge.
  private static let margin: CGFloat = 14
  /// What is left free above and below the line.
  private static let space: CGFloat = 8
  /// It moves slowly, so more pictures than these would look the same.
  private static let frameRate = CAFrameRateRange(minimum: 20, maximum: 40, preferred: 30)

  private var samples: [LatencyMonitor.Sample] = []
  private var scale: LatencyChart.Scale?

  /// Below the line, with the line's area as its mask.
  private let shade = CAGradientLayer()
  private let area = CAShapeLayer()
  /// Ends the line at the latest sample. The next one comes in behind that.
  private let clip = CALayer()
  private let line = CAShapeLayer()
  private let end = CAShapeLayer()

  init() {
    super.init(frame: .zero)
    wantsLayer = true
    shade.mask = area
    clip.masksToBounds = true
    line.fillColor = nil
    line.lineWidth = 2
    line.lineCap = .round
    line.lineJoin = .round
    clip.addSublayer(line)
    end.path = CGPath(ellipseIn: CGRect(x: -Self.dot / 2, y: -Self.dot / 2, width: Self.dot, height: Self.dot), transform: nil)
    for layer in [shade, clip, end] { self.layer?.addSublayer(layer) }
  }

  required init?(coder: NSCoder) { nil }

  override var isFlipped: Bool { true }

  func show(_ samples: [LatencyMonitor.Sample], isMoving: Bool) {
    guard samples != self.samples else { return }
    let before = scale
    (self.samples, scale) = (samples, LatencyChart.Scale(samples))
    // Only if there is one more. After a pause it starts anew.
    draw(from: isMoving && samples.count > 1 ? before : nil)
  }

  override func layout() {
    super.layout()
    draw(from: nil)
  }

  override func viewDidChangeEffectiveAppearance() {
    super.viewDidChangeEffectiveAppearance()
    draw(from: nil)
  }

  override func viewDidChangeBackingProperties() {
    super.viewDidChangeBackingProperties()
    for layer in [shade, area, line, end] { layer.contentsScale = pixels }
  }

  private var pixels: CGFloat { window?.backingScaleFactor ?? 2 }

  /// Everything has its place at once. If there was another scale, it gets there
  /// from where it was with that one, in the second until the next sample.
  private func draw(from before: LatencyChart.Scale?) {
    CATransaction.begin()
    CATransaction.setDisableActions(true)
    defer { CATransaction.commit() }
    let size = bounds.size
    shade.frame = bounds
    area.frame = bounds
    clip.frame = CGRect(x: 0, y: 0, width: max(size.width - Self.margin, 0), height: size.height)
    line.frame = clip.bounds
    effectiveAppearance.performAsCurrentDrawingAppearance {
      let color = NSColor.labelColor.cgColor
      line.strokeColor = color
      end.fillColor = color
      shade.colors = [0.55, 0.04].map { NSColor(Color.honey).withAlphaComponent($0).cgColor }
    }
    guard let scale, size.width > Self.margin else {
      for layer in [shade, clip, end] { layer.isHidden = true }
      return
    }
    shade.isHidden = false
    clip.isHidden = false

    let runs = curves(scale)
    line.path = Self.path(runs)
    area.path = path(below: runs, scale)
    let last = samples.last.flatMap { point($0, scale) }
    end.isHidden = last == nil
    if let last { end.position = CGPoint(x: size.width - Self.margin, y: last.y) }
    for layer in [line, area, end] { layer.removeAllAnimations() }

    guard let before else { return }
    let old = curves(before)
    animate(line, "path", [Self.path(old), line.path!])
    animate(area, "path", [path(below: old, before), area.path!])
    // The dot stays on the line, which goes through its place.
    if last != nil, let piece = old.last?.pieces.last { animate(end, "position.y", (0...10).map { piece.y(at: Double($0) / 10) }) }
  }

  private func animate(_ layer: CALayer, _ key: String, _ values: [Any]) {
    let animation = CAKeyframeAnimation(keyPath: key)
    animation.values = values
    animation.duration = LatencyMonitor.interval / .seconds(1)
    animation.preferredFrameRateRange = Self.frameRate
    layer.add(animation, forKey: key)
  }

  // MARK: Where the line goes

  /// A part of the line without gaps.
  private struct Curve {
    /// From one sample to the next. The points between the ends are at a third and
    /// at two thirds of the way.
    struct Piece {
      let from, first, second, to: CGPoint

      func y(at part: Double) -> CGFloat {
        let rest = 1 - part
        return rest * rest * rest * from.y + 3 * rest * rest * part * first.y + 3 * rest * part * part * second.y
          + part * part * part * to.y
      }
    }

    let start: CGPoint
    let pieces: [Piece]

    /// Smooth, and never beyond the points in between: monotone cubic
    /// interpolation.
    init(_ points: [CGPoint]) {
      let slopes = zip(points, points.dropFirst()).map { ($1.y - $0.y) / max($1.x - $0.x, 0.01) }
      /// How steep the line is at a point: level at the ends, and at the top of a
      /// hill.
      func slope(_ index: Int) -> CGFloat {
        guard index > 0, index < slopes.count, slopes[index - 1] * slopes[index] > 0 else { return 0 }
        return 2 * slopes[index - 1] * slopes[index] / (slopes[index - 1] + slopes[index])
      }
      start = points[0]
      pieces = slopes.indices.map { index in
        let (from, to) = (points[index], points[index + 1])
        let third = (to.x - from.x) / 3
        return Piece(
          from: from, first: CGPoint(x: from.x + third, y: from.y + third * slope(index)),
          second: CGPoint(x: to.x - third, y: to.y - third * slope(index + 1)), to: to)
      }
    }

    var end: CGPoint { pieces.last?.to ?? start }

    func add(to path: CGMutablePath) {
      for piece in pieces { path.addCurve(to: piece.to, control1: piece.first, control2: piece.second) }
    }
  }

  private func point(_ sample: LatencyMonitor.Sample, _ scale: LatencyChart.Scale) -> CGPoint? {
    scale.point(sample, in: bounds.height - 2 * Self.space).map {
      CGPoint(x: $0.x * (bounds.width - Self.margin), y: $0.y + Self.space)
    }
  }

  private func curves(_ scale: LatencyChart.Scale) -> [Curve] {
    samples.map { point($0, scale) }.split(separator: nil).map { Curve($0.compactMap(\.self)) }
  }

  private static func path(_ curves: [Curve]) -> CGPath {
    let path = CGMutablePath()
    for curve in curves {
      path.move(to: curve.start)
      curve.add(to: path)
    }
    return path
  }

  private func path(below curves: [Curve], _ scale: LatencyChart.Scale) -> CGPath {
    let path = CGMutablePath()
    let last = samples.last.flatMap { point($0, scale) }
    for curve in curves {
      path.move(to: CGPoint(x: curve.start.x, y: bounds.height))
      path.addLine(to: curve.start)
      curve.add(to: path)
      // What is below the latest one goes on to the edge.
      let end = curve.end == last ? max(bounds.width, curve.end.x) : curve.end.x
      path.addLine(to: CGPoint(x: end, y: curve.end.y))
      path.addLine(to: CGPoint(x: end, y: bounds.height))
      path.closeSubpath()
    }
    return path
  }
}
