import SwiftUI

/// Black in light mode and white in dark mode, both mostly transparent.
struct Shade: ShapeStyle {
  let light: Double
  let dark: Double

  static let notice = Shade(light: 0.07, dark: 0.08)
  static let panelBorder = Shade(light: 0.12, dark: 0.14)

  func resolve(in environment: EnvironmentValues) -> Color {
    environment.colorScheme == .dark ? .white.opacity(dark) : .black.opacity(light)
  }
}
