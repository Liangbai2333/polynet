import AppKit
import PolynetUI
import SwiftUI

/// The main window. It exists only while it is open, so that nothing is drawn or
/// watched for it otherwise.
@MainActor
final class MainWindowController: NSObject, NSWindowDelegate {
  private static let frameName = "main"

  private let model: Model
  private var window: NSWindow?

  init(model: Model) { self.model = model }

  var isOpen: Bool { window != nil }

  /// Opens the window or brings it to the front.
  func show() {
    // The app is in the Dock and has menus only while the window is open.
    NSApp.setActivationPolicy(.regular)
    let window = window ?? open()
    if window.isMiniaturized { window.deminiaturize(nil) }
    window.makeKeyAndOrderFront(nil)
    NSApp.activate()
  }

  private func open() -> NSWindow {
    let window = MainAppWindow(size: MainWindow.size)
    window.setContent(model.host(MainWindow()))
    window.delegate = self
    if !window.setFrameUsingName(Self.frameName) { window.center() }
    window.setFrameAutosaveName(Self.frameName)
    self.window = window
    return window
  }

  func windowWillClose(_ notification: Notification) {
    // The next window takes the name while this one may still exist.
    window?.setFrameAutosaveName("")
    window?.contentView = nil
    window = nil
    // Whoever comes back after uninstalling can begin again.
    Task { await model.service.dismissUninstalled() }
    // Not before the window is gone, or it would take the focus along.
    Task { @MainActor in
      if self.window == nil { NSApp.setActivationPolicy(.accessory) }
    }
  }
}

/// A window whose contents go up to its top edge, with its buttons where the
/// sidebar leaves room for them.
private final class MainAppWindow: NSWindow {
  /// The upper left corner of the first button, and from each to the next.
  private static let corner = CGPoint(x: 18, y: 18)
  private static let distance: CGFloat = 23

  init(size: CGSize) {
    super.init(
      contentRect: CGRect(origin: .zero, size: size),
      styleMask: [.titled, .closable, .miniaturizable, .resizable, .fullSizeContentView], backing: .buffered,
      defer: false)
    isReleasedWhenClosed = false
    titlebarAppearsTransparent = true
    titleVisibility = .hidden
    backgroundColor = .textBackgroundColor
    contentMinSize = size
    isRestorable = false
    title = String(localized: L10n.appName)
    placeButtons()
    let notifications = NotificationCenter.default
    for name in [NSWindow.didResizeNotification, NSWindow.didExitFullScreenNotification] {
      notifications.addObserver(self, selector: #selector(placeButtons), name: name, object: self)
    }
    for view in [closeButton?.superview?.superview, closeButton].compactMap(\.self) {
      view.postsFrameChangedNotifications = true
      notifications.addObserver(
        self, selector: #selector(placeButtonsSoon), name: NSView.frameDidChangeNotification, object: view)
    }
  }

  private var closeButton: NSButton? { standardWindowButton(.closeButton) }

  /// AppKit puts the buttons back not only when the window is resized. It is
  /// still busy with that now, but done before anything is drawn.
  @objc private func placeButtonsSoon() {
    RunLoop.main.perform(inModes: [.common]) { [weak self] in
      MainActor.assumeIsolated { self?.placeButtons() }
    }
  }

  @objc private func placeButtons() {
    // In full screen the title bar is apart from the window and slides in.
    guard !styleMask.contains(.fullScreen), let bar = closeButton?.superview?.superview else { return }
    let buttons = [closeButton, standardWindowButton(.miniaturizeButton), standardWindowButton(.zoomButton)]
      .compactMap(\.self)
    // With the buttons in the middle of the bar.
    let height = 2 * Self.corner.y + buttons[0].frame.height
    let barFrame = CGRect(x: 0, y: frame.height - height, width: frame.width, height: height)
    if bar.frame != barFrame { bar.frame = barFrame }
    for (index, button) in buttons.enumerated() {
      let origin = CGPoint(x: Self.corner.x + CGFloat(index) * Self.distance, y: Self.corner.y)
      if button.frame.origin != origin { button.setFrameOrigin(origin) }
    }
  }
}
