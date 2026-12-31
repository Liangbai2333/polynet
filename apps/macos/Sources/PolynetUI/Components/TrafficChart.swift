import PolynetModel
import SwiftUI

/// The traffic of the last hour, as the chart shows it.
struct TrafficHour: Equatable {
  /// 60 of them, the oldest first. The last one is not over yet.
  let minutes: [Bytes]

  /// The sum of several networks. A daemon may know less than an hour, or, in a
  /// later version, more: what it sends always ends now.
  init(_ networks: [Traffic.Network]) {
    var minutes = Array(repeating: Bytes(), count: 60)
    for network in networks {
      for (index, bytes) in zip(minutes.indices.reversed(), network.minutes.reversed()) {
        minutes[index] = minutes[index] + bytes
      }
    }
    self.minutes = minutes
  }

  var total: Bytes { minutes.reduce(Bytes(), +) }

  /// The most in one minute, in both directions together.
  var highest: Double { minutes.map(\.sum).max() ?? 0 }

  /// What the upper line of the chart stands for: a round number, so that it
  /// stays the same until the traffic is clearly different, instead of changing
  /// every second.
  var top: Double {
    // ByteCount shows nothing smaller than 1 KB.
    var unit = 1000.0
    while highest > 10 * unit { unit *= 10 }
    return [1, 2, 3, 4, 5, 6, 8, 10].first { highest <= $0 * unit }! * unit
  }

  /// How high the two parts of a minute's bar are in a chart of this height whose
  /// upper line stands for top.
  func bar(_ minute: Bytes, in height: CGFloat, top: Double) -> (received: CGFloat, sent: CGFloat) {
    guard minute.sum > 0 else { return (0, 0) }
    // Something is not nothing, however little it is.
    let whole = max(minute.sum / top * height, 1.5)
    let received = whole * Double(minute.received) / minute.sum
    return (received, whole - received)
  }
}

extension Bytes {
  fileprivate var sum: Double { Double(sent) + Double(received) }
}

/// The title and the chart for the traffic of some networks.
///
/// Reads the traffic itself, so that the page around it is not computed again
/// every second.
struct TrafficSection: View {
  let networks: [Network.ID]
  /// The height of the chart with its labels.
  let height: CGFloat

  @Environment(AppStore.self) private var store

  var body: some View {
    // Nil as long as nothing is known.
    let hour = store.traffic.latest.map { traffic in TrafficHour(networks.compactMap { traffic.networks[$0] }) }
    VStack(spacing: 0) {
      SectionHeader(L10n.trafficTitle) {
        if let hour {
          HStack(spacing: 14) {
            legend(.primary, L10n.trafficDownload(amount: ByteCount.text(Double(hour.total.received))))
            legend(.trafficSent, L10n.trafficUpload(amount: ByteCount.text(Double(hour.total.sent))))
          }
          // The chart says the same in one sentence.
          .accessibilityHidden(true)
        }
      }
      TrafficChart(hour: hour).frame(height: height)
    }
  }

  private func legend(_ color: Color, _ text: LocalizedStringResource) -> some View {
    HStack(spacing: 5) {
      RoundedRectangle(cornerRadius: 2, style: .continuous).fill(color).frame(width: 8, height: 8)
      Text(text).line(.caption).monospacedDigit().foregroundStyle(.secondary)
    }
  }
}

/// A bar for every minute: what came in, and above it what went out.
struct TrafficChart: View {
  let hour: TrafficHour?

  private var isEmpty: Bool { hour.map { $0.highest == 0 } ?? true }

  var body: some View {
    VStack(spacing: 0) {
      Text(verbatim: hour.map { ByteCount.text($0.top) } ?? "")
        .line(.caption)
        .frame(maxWidth: .infinity, alignment: .trailing)
        .opacity(isEmpty ? 0 : 1)
        .padding(.bottom, 2)
      Bars(hour: isEmpty ? nil : hour)
        .overlay {
          if let hour, hour.highest == 0 { Text(L10n.trafficNone).line(.caption) }
        }
        .padding(.bottom, 5)
      HStack(spacing: 0) {
        Text(L10n.trafficHourAgo).line(.caption)
        Spacer(minLength: 0)
        Text(L10n.trafficNow).line(.caption)
      }
    }
    .foregroundStyle(.secondary)
    .padding(.init(top: 5, leading: 14, bottom: 7, trailing: 14))
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
    .accessibilityElement()
    .accessibilityAddTraits(.isImage)
    .accessibilityLabel(description)
  }

  private var description: Text {
    guard let hour else { return Text(L10n.trafficTitle) }
    guard !isEmpty else { return Text(L10n.trafficNone) }
    return Text(
      L10n.trafficSummary(
        download: ByteCount.text(Double(hour.total.received)), upload: ByteCount.text(Double(hour.total.sent)),
        highest: ByteCount.text(hour.highest)))
  }

}

/// The bars grow when the page opens, and when the upper line gets to stand for
/// more or less.
private struct Bars: View {
  /// Nil if there was no traffic.
  let hour: TrafficHour?

  @State private var isThere = false

  var body: some View {
    let top = hour?.top ?? 0
    Drawing(hour: hour, top: top, height: isThere ? 1 : 0)
      .animated(Motion.long, value: top)
      .animated(.smooth(duration: 0.6), value: isThere)
      .onAppear { isThere = true }
  }
}

private struct Drawing: View, Animatable {
  let hour: TrafficHour?
  /// What the upper line stands for.
  var top: Double
  /// The part of their height that the bars have.
  var height: Double

  nonisolated var animatableData: AnimatablePair<Double, Double> {
    get { .init(top, height) }
    set { (top, height) = (newValue.first, newValue.second) }
  }

  var body: some View { Canvas { context, size in draw(in: context, size) } }

  private func draw(in context: GraphicsContext, _ size: CGSize) {
    // The lower line is below the bars.
    let height = size.height - 1
    let line = GraphicsContext.Shading.color(.primary.opacity(0.1))
    context.fill(Path(CGRect(x: 0, y: height, width: size.width, height: 1)), with: line)
    guard let hour, top > 0 else { return }
    context.fill(Path(CGRect(x: 0, y: 0, width: size.width, height: 1)), with: line)

    let width = size.width * 6 / 544
    let step = (size.width - width) / CGFloat(hour.minutes.count - 1)
    var received = Path()
    var sent = Path()
    for (index, minute) in hour.minutes.enumerated() {
      let bar = hour.bar(minute, in: height * self.height, top: top)
      let x = CGFloat(index) * step
      let middle = height - bar.received
      if bar.sent > 0 {
        sent.addPath(round(CGRect(x: x, y: middle - bar.sent, width: width, height: bar.sent)))
        received.addRect(CGRect(x: x, y: middle, width: width, height: bar.received))
      } else {
        received.addPath(round(CGRect(x: x, y: middle, width: width, height: bar.received)))
      }
    }
    context.fill(received, with: .color(.primary))
    context.fill(sent, with: .color(.trafficSent))
  }

  /// The upper end of a bar is a little round.
  private func round(_ rect: CGRect) -> Path {
    let radius = min(1.5, rect.height)
    return UnevenRoundedRectangle(topLeadingRadius: radius, topTrailingRadius: radius).path(in: rect)
  }
}

extension Color {
  fileprivate static let trafficSent = Color.primary.opacity(1.0 / 3)
}
