/// Texts for zsh, bash and sh.
public enum Shell {
  /// A word that the shell takes as it is, whatever is in it.
  public static func quote(_ word: String) -> String { "'" + word.replacing("'", with: #"'\''"#) + "'" }

  /// What an administrator pastes into Terminal to let an account use Polynet. The
  /// service that is installed only gets to know the account, and the networks stay
  /// connected. Nil if the name has something that nobody could see in the command,
  /// or that a terminal takes for a key.
  public static func commandToAllow(user: String) -> String? {
    let isVisible = user.unicodeScalars.allSatisfy {
      switch $0.properties.generalCategory {
      case .control, .format, .lineSeparator, .paragraphSeparator, .surrogate, .unassigned: false
      default: true
      }
    }
    guard !user.isEmpty, isVisible else { return nil }
    let isPlain = !user.hasPrefix("-") && user.wholeMatch(of: /[A-Za-z0-9._-]+/) != nil
    return "sudo polynet install --operator " + (isPlain ? user : quote(user))
  }
}
