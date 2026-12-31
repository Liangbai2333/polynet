import Foundation
import PolynetCommands
import PolynetProcess

extension ServiceCommand {
  /// Why the user is asked for a password, in the first of their languages that
  /// Polynet has.
  public func reason(isAdministrator: Bool, languages: [String]) -> String {
    let texts =
      switch self {
      case .install: isAdministrator ? AskTexts.askInstall : AskTexts.askInstallStandard
      case .update: AskTexts.askUpdate
      case .start: AskTexts.askStart
      case .uninstall(let deletesData): deletesData ? AskTexts.askUninstallData : AskTexts.askUninstall
      }
    let language = Bundle.preferredLocalizations(from: AskTexts.languages, forPreferences: languages).first
    return texts[language ?? ""] ?? texts[AskTexts.languages[0]]!
  }
}

/// The user's languages for an app. They can choose others for it than for the
/// rest of the Mac.
public func languages(of app: URL) -> [String] {
  guard let name = Bundle(url: app)?.bundleIdentifier else { return [] }
  return CFPreferencesCopyAppValue("AppleLanguages" as CFString, name as CFString) as? [String] ?? []
}
