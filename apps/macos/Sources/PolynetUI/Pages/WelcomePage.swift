import PolynetModel
import SwiftUI

/// Fills the window as long as there is no network: first only a button, then
/// the kinds of networks to choose from.
public struct WelcomePage: View {
  private let installsService: Bool
  private let isAdministrator: Bool

  @Environment(Navigator.self) private var navigator
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @State private var isChoosing: Bool

  /// InstallsService says whether joining a network installs the background
  /// service first, which takes the password of an administrator. For a user
  /// who is none, it also allows them to use Polynet.
  public init(installsService: Bool = false, isAdministrator: Bool = true, isChoosing: Bool = false) {
    self.installsService = installsService
    self.isAdministrator = isAdministrator
    _isChoosing = State(initialValue: isChoosing)
  }

  public var body: some View {
    ZStack {
      if isChoosing {
        KindChoice(note: note) { isChoosing = false } join: { navigator.sheet = .join($0) }
          .transition(.step(y: 16, isReduced: reduceMotion))
      } else {
        FullPage(L10n.welcomeTitle, message: Text(L10n.welcomeMessage)) {
          Button(L10n.joinNetwork) { isChoosing = true }.buttonStyle(.borderedProminent)
            .keyboardShortcut(.defaultAction)
        }
        .transition(.step(y: -16, isReduced: reduceMotion))
      }
    }
    .animation(.smooth(duration: 0.35), value: isChoosing)
  }

  private var note: LocalizedStringResource? {
    if !installsService { nil } else if isAdministrator { L10n.choiceInstall } else { L10n.choiceInstallStandard }
  }
}
