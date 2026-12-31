import Foundation
import PolynetModel

extension Joining {
  /// Joins the network in the form and shows it, or what is in the way. That can
  /// take longer than the sheet is open: while the service is installed, the
  /// window shows that instead. If the form comes back, it stays as long as its
  /// sheet is the one to show, also without a window.
  @discardableResult
  func run(
    in store: AppStore, _ service: Service, _ navigator: Navigator, open: @escaping @MainActor (URL) -> Bool
  ) async -> Outcome {
    let outcome = await submit(to: store, with: service, open: open)
    if isEditing {
      Task {
        await leave(service) { if case .join = navigator.sheet { false } else { true } }
      }
    }
    // Something else may have taken the place of the sheet.
    guard case .join = navigator.sheet else { return outcome }
    switch outcome {
    case .refused, .notInstalled:
      break
    case .joined(let network):
      navigator.page = .network(network)
      navigator.sheet = nil
    case .cancelled(let error):
      navigator.sheet = nil
      navigator.failure = error.map { Failure($0) }
    }
    return outcome
  }
}
