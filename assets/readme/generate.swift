// Makes the pictures of the READMEs from the screens that Snapshots draws, which
// show made-up networks. In apps/macos, once for each language:
//
//   swift build --product Snapshots
//   "$(swift build --show-bin-path)/Snapshots" -AppleLanguages "(en)" snapshots/en
//   swift ../../assets/readme/generate.swift snapshots/en ../../assets
//   "$(swift build --show-bin-path)/Snapshots" -AppleLanguages "(zh-Hans)" snapshots/zh-Hans
//   swift ../../assets/readme/generate.swift snapshots/zh-Hans ../../assets zh-CN
//
// The third argument goes into the file names: overview-light.zh-CN.png is the
// picture of README.zh-CN.md, overview-light.png the one of README.md. Each
// picture is made twice, for the light and the dark theme of GitHub.

import AppKit
import SwiftUI

let screens = URL(filePath: CommandLine.arguments[1])
let assets = URL(filePath: CommandLine.arguments[2])
/// ".zh-CN" for the pictures of README.zh-CN.md, nothing for those of README.md.
let language = CommandLine.arguments.count > 3 ? ".\(CommandLine.arguments[3])" : ""

struct Theme {
  let name: String
  var isDark: Bool { name == "dark" }
  var edge: Color { isDark ? .white.opacity(0.14) : .black.opacity(0.09) }
  var background: Color { isDark ? Color(red: 0.09, green: 0.088, blue: 0.082) : Color(red: 0.965, green: 0.957, blue: 0.937) }

  func screen(_ name: String) -> NSImage {
    let file = screens.appending(path: "\(name)-\(self.name).png")
    guard let pixels = NSImageRep(contentsOf: file) else { fatalError("no \(file.path)") }
    let image = NSImage(size: NSSize(width: pixels.pixelsWide / 2, height: pixels.pixelsHigh / 2))
    image.addRepresentation(pixels)
    return image
  }
}

/// A screen of the main window, with what the system draws around it.
struct Window: View {
  let theme: Theme
  let screen: String

  var body: some View {
    Image(nsImage: theme.screen(screen))
      .overlay(alignment: .topLeading) {
        HStack(spacing: 9) {
          ForEach([Color(red: 1, green: 0.37, blue: 0.34), Color(red: 1, green: 0.74, blue: 0.18), Color(red: 0.16, green: 0.79, blue: 0.25)], id: \.self) {
            Circle().fill($0).frame(width: 13, height: 13)
          }
        }
        .padding(19)
      }
      .clipShape(.rect(cornerRadius: 18))
      .overlay(RoundedRectangle(cornerRadius: 18).strokeBorder(theme.edge))
      .compositingGroup()
      .shadow(color: .black.opacity(theme.isDark ? 0.55 : 0.16), radius: 26, y: 14)
  }
}

/// The panel under the icon in the menu bar.
struct Panel: View {
  let theme: Theme
  let screen: String

  var body: some View {
    Image(nsImage: theme.screen(screen))
      .shadow(color: .black.opacity(theme.isDark ? 0.6 : 0.2), radius: 22, y: 10)
  }
}

struct Hero: View {
  let theme: Theme

  var body: some View {
    ZStack(alignment: .topLeading) {
      Window(theme: theme, screen: "2.1-overview").offset(x: 48, y: 48)
      Panel(theme: theme, screen: "1.1-usual").offset(x: 652, y: 330)
    }
    .frame(width: 1040, height: 650, alignment: .topLeading)
  }
}

@MainActor
func write(_ name: String, _ theme: Theme, _ view: some View) throws {
  let renderer = ImageRenderer(
    content: view.background(theme.background).clipShape(.rect(cornerRadius: 20))
      .environment(\.colorScheme, theme.isDark ? .dark : .light))
  renderer.scale = 2
  let pixels = NSBitmapImageRep(cgImage: renderer.cgImage!)
  try pixels.representation(using: .png, properties: [:])!
    .write(to: assets.appending(path: "readme/\(name)-\(theme.name)\(language).png"))
}

try MainActor.assumeIsolated {
  for theme in [Theme(name: "light"), Theme(name: "dark")] {
    try write("overview", theme, Hero(theme: theme))
  }
}
