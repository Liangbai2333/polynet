import AppKit
import SwiftUI

/// The colors that the system does not have. Texts use .primary, .secondary
/// and .tertiary; actions use the accent color.
extension Color {
  static let honey = Color(red: 0.949, green: 0.773, blue: 0.361)
  static let cream = Color(red: 1, green: 0.973, blue: 0.910)
  static let ink = Color(red: 0.118, green: 0.110, blue: 0.106)

  static let card = Color(light: .black.withAlphaComponent(0.02), dark: .white.withAlphaComponent(0.05))
  static let sidebar = Color(light: .black.withAlphaComponent(0.02), dark: .white.withAlphaComponent(0.03))
  static let selection = Color(light: .black.withAlphaComponent(0.05), dark: .white.withAlphaComponent(0.08))
  static let divider = Color(light: .black.withAlphaComponent(0.05), dark: .white.withAlphaComponent(0.08))

  /// Only for the dot of a connected network.
  static let connected = Color(nsColor: .systemGreen)

  /// Only for texts about a mistake in a form.
  static let mistake = Color(
    light: NSColor(red: 0.82, green: 0.129, blue: 0.102, alpha: 1), dark: NSColor(red: 1, green: 0.412, blue: 0.38, alpha: 1))

  private init(light: NSColor, dark: NSColor) {
    self.init(
      nsColor: NSColor(name: nil) { appearance in
        appearance.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? dark : light
      })
  }
}

/// The sizes of text in the app. There are no others.
enum TextRole {
  case pageTitle, sheetTitle, panelTitle, headline, emphasized, body, caption

  var font: Font {
    switch self {
    case .pageTitle: .system(size: 22, weight: .bold)
    case .sheetTitle: .system(size: 17, weight: .semibold)
    case .panelTitle: .system(size: 14, weight: .semibold)
    case .headline: .system(size: 13, weight: .semibold)
    case .emphasized: .system(size: 13, weight: .medium)
    case .body: .system(size: 13)
    case .caption: .system(size: 11)
    }
  }

  /// Fixed, so that a line does not grow when it has Chinese characters.
  var lineHeight: CGFloat {
    switch self {
    case .pageTitle: 31
    case .sheetTitle: 24
    case .panelTitle: 20
    case .headline, .emphasized, .body: 18
    case .caption: 15
    }
  }
}

extension View {
  /// For text that stays on one line and is cut off if it is too long.
  func line(_ role: TextRole) -> some View {
    font(role.font).lineLimit(1).frame(height: role.lineHeight)
  }

  /// For text that may take several lines.
  func paragraph(_ role: TextRole) -> some View {
    font(role.font).lineSpacing(2).fixedSize(horizontal: false, vertical: true)
  }
}
