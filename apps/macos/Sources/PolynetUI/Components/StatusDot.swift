import PolynetModel
import SwiftUI

/// How a network is doing, as a small sign before its name.
struct StatusDot: View {
  let network: Network

  var body: some View {
    Group {
      switch network.condition {
      case .connected: Circle().fill(Color.connected).frame(width: 8, height: 8).transition(change)
      case .connecting: Connecting().transition(change)
      case .paused: Circle().strokeBorder(.tertiary, lineWidth: 1.5).frame(width: 8, height: 8).transition(change)
      case .needsLogin, .needsApproval: mark(.orange).transition(change)
      case .cannotConnect, .failed: mark(.red).transition(change)
      }
    }
    .frame(width: 16, height: 16)
    .animated(Motion.pop, value: network.condition)
    .accessibilityHidden(true)
  }

  private var change: AnyTransition { .scale(scale: 0.3).combined(with: .opacity) }

  private func mark(_ color: Color) -> some View {
    Image(systemName: "exclamationmark.circle.fill")
      .font(.system(size: 13))
      .foregroundStyle(.white, color)
  }
}

/// Comes and goes slowly, as long as nobody knows how it ends.
private struct Connecting: View {
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @State private var isFaint = false

  var body: some View {
    Circle().fill(.tertiary).frame(width: 8, height: 8)
      .opacity(isFaint ? 0.35 : 1)
      .animation(reduceMotion ? nil : .easeInOut(duration: 0.8).repeatForever(), value: isFaint)
      .onAppear { isFaint = !reduceMotion }
  }
}
