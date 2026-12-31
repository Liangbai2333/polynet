import AppKit
import PolynetFixtures
import PolynetModel
import PolynetUI
import SwiftUI

// Draws the screens into PNG files:
//
//   Snapshots -AppleLanguages "(en)" snapshots/en
//   Snapshots -AppleLanguages "(en)" -only 4. snapshots/en
//
// With -only, just those whose names start like that.
// The windows are never on the screen, so what the system draws around them is
// missing.

let app = NSApplication.shared
app.setActivationPolicy(.prohibited)

guard let folder = CommandLine.arguments.dropFirst().last else { fatalError("no folder given") }
let output = URL(filePath: folder, directoryHint: .isDirectory)
try FileManager.default.createDirectory(at: output, withIntermediateDirectories: true)

/// Looks like the window that the user works in, whose controls have colors.
/// AppKit has no public way to ask for that; this tool is not in the app.
final class ActiveWindow: NSWindow {
  override var isKeyWindow: Bool { true }
  override var isMainWindow: Bool { true }
  @objc(hasKeyAppearance) var hasKeyAppearance: Bool { true }
  @objc(_hasKeyAppearance) var privateHasKeyAppearance: Bool { true }
  @objc(_hasActiveAppearance) var privateHasActiveAppearance: Bool { true }
  @objc(_hasActiveControls) var privateHasActiveControls: Bool { true }
}

@MainActor
func draw(_ screen: Screen) async throws {
  let view = screen.view.environment(\.controlActiveState, .key)
    // The pictures are of what comes after a movement.
    .transaction { $0.disablesAnimations = true }
  let size = screen.size ?? NSHostingView(rootView: view).fittingSize
  for (suffix, appearance) in [("light", NSAppearance.Name.aqua), ("dark", .darkAqua)] {
    let host = NSHostingView(rootView: view.frame(width: size.width, height: size.height))
    let window = ActiveWindow(
      contentRect: CGRect(origin: .zero, size: size), styleMask: .borderless, backing: .buffered, defer: false)
    window.isReleasedWhenClosed = false
    window.appearance = NSAppearance(named: appearance)
    window.contentView = host
    host.layoutSubtreeIfNeeded()
    // Let the tasks of the view run once.
    try await Task.sleep(for: .milliseconds(50))
    host.layoutSubtreeIfNeeded()
    let pixels = NSBitmapImageRep(
      bitmapDataPlanes: nil, pixelsWide: Int(size.width) * 2, pixelsHigh: Int(size.height) * 2, bitsPerSample: 8,
      samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    pixels.size = size
    host.cacheDisplay(in: host.bounds, to: pixels)
    try pixels.representation(using: .png, properties: [:])!.write(to: output.appending(path: "\(screen.name)-\(suffix).png"))
    window.close()
  }
}

let only = UserDefaults.standard.string(forKey: "only") ?? ""
for screen in Screens.all where screen.name.hasPrefix(only) {
  try await draw(screen)
}
