import SwiftUI

/// The app icon at the moment when another network has connected: its dot comes
/// on.
struct ConnectedIcon: View {
  /// With the new one.
  let connected: Int
  var size: CGFloat = 52

  @State private var isOn = false

  var body: some View {
    LiveIcon(connected: isOn ? connected : connected - 1, size: size)
      .task {
        // Not before the user can see it.
        try? await Task.sleep(for: .milliseconds(150))
        isOn = true
      }
  }
}
