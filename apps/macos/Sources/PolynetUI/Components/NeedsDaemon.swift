import PolynetModel
import SwiftUI

extension View {
  /// For whatever changes something in the daemon. It cannot be used while the
  /// daemon is being updated, because it would only say that nothing answers.
  func needsDaemon() -> some View { modifier(NeedsDaemon()) }
}

private struct NeedsDaemon: ViewModifier {
  @Environment(Service.self) private var service

  func body(content: Content) -> some View { content.disabled(service.isUpdating) }
}
