import AppKit
import PolynetUI
import SwiftUI

/// The icon in the menu bar and the panel under it.
@MainActor
final class MenuBarController: NSObject, NSWindowDelegate {
  private let model: Model
  private let openMainWindow: () -> Void

  private var item: NSStatusItem?
  private var icon: MenuBarIcon?
  private var panel: Panel?
  private var monitors: [Any] = []

  init(model: Model, openMainWindow: @escaping () -> Void) {
    self.model = model
    self.openMainWindow = openMainWindow
  }

  var isPanelOpen: Bool { panel != nil }

  func show() {
    let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    item.button?.target = self
    item.button?.action = #selector(toggle)
    self.item = item
    updateIcon()
  }

  private func updateIcon() {
    let icon = withObservationTracking {
      MenuBarIcon(model.store, model.service)
    } onChange: { [weak self] in
      Task { @MainActor in self?.updateIcon() }
    }
    guard icon != self.icon, let button = item?.button else { return }
    self.icon = icon
    // assets/icon/menubar is copied into the app as it is.
    let image = Bundle.main.url(forResource: icon.file, withExtension: "svg", subdirectory: "menubar")
      .flatMap(NSImage.init(contentsOf:))
    image?.isTemplate = true
    button.image = image
    button.setAccessibilityLabel(String(localized: icon.text))
  }

  @objc private func toggle() {
    if panel == nil { openPanel() } else { closePanel() }
  }

  private func openPanel() {
    guard let button = item?.button, let buttonWindow = button.window else { return }
    let icon = buttonWindow.convertToScreen(button.convert(button.bounds, to: nil))
    let panel = Panel(under: icon, on: buttonWindow.screen ?? NSScreen.main)
    panel.show(
      model.host(
        PanelView { [weak self] in
          self?.closePanel()
          self?.openMainWindow()
        }))
    panel.delegate = self
    self.panel = panel
    panel.makeKeyAndOrderFront(nil)
    // The button stops looking pressed when the click is over.
    Task { @MainActor in button.highlight(self.panel != nil) }

    let clicks: NSEvent.EventTypeMask = [.leftMouseDown, .rightMouseDown, .otherMouseDown]
    monitors = [
      NSEvent.addGlobalMonitorForEvents(matching: clicks) { [weak self] _ in
        // A click on the icon closes the panel by itself.
        if !icon.contains(NSEvent.mouseLocation) { self?.closePanel() }
      }
    ].compactMap(\.self)
    NSWorkspace.shared.notificationCenter.addObserver(
      self, selector: #selector(closePanel), name: NSWorkspace.activeSpaceDidChangeNotification, object: nil)
  }

  @objc private func closePanel() {
    guard let panel else { return }
    self.panel = nil
    for monitor in monitors { NSEvent.removeMonitor(monitor) }
    monitors = []
    NSWorkspace.shared.notificationCenter.removeObserver(self)
    panel.delegate = nil
    panel.close()
    item?.button?.highlight(false)
  }

  /// The user pressed Esc.
  func windowWillClose(_ notification: Notification) { closePanel() }

  /// The user went on in a window of the app or in another app.
  func windowDidResignKey(_ notification: Notification) { closePanel() }
}

/// A window without a frame that does not make the app active. It is as high as
/// its contents.
private final class Panel: NSPanel {
  /// The middle of the top edge.
  private let top: CGPoint
  private let screenFrame: CGRect?

  init(under icon: CGRect, on screen: NSScreen?) {
    top = CGPoint(x: icon.midX, y: icon.minY - 6)
    screenFrame = screen?.visibleFrame
    super.init(contentRect: .zero, styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
    isReleasedWhenClosed = false
    level = .popUpMenu
    // Its corners are round, and the shadow follows them.
    isOpaque = false
    backgroundColor = .clear
    hasShadow = true
    hidesOnDeactivate = false
    collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .ignoresCycle]
    animationBehavior = .utilityWindow
    title = String(localized: L10n.appName)
  }

  // Windows without a frame normally cannot, and then there is no typing.
  override var canBecomeKey: Bool { true }

  /// Esc.
  override func cancelOperation(_ sender: Any?) { close() }

  func show(_ view: some View) {
    setContent(
      view
        .onGeometryChange(for: CGSize.self) {
          $0.size
        } action: { [weak self] size in
          self?.fit(size)
        }
        // While the window still has the size from before.
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top))
    fit(NSHostingController(rootView: view).sizeThatFits(in: CGSize(width: PanelView.width, height: 2000)))
  }

  private func fit(_ size: CGSize) {
    var frame = CGRect(x: top.x - size.width / 2, y: top.y - size.height, width: size.width, height: size.height)
    if let screenFrame {
      frame.origin.x = min(max(frame.minX, screenFrame.minX + 8), screenFrame.maxX - 8 - size.width)
    }
    guard frame != self.frame else { return }
    setFrame(frame, display: true)
    invalidateShadow()
  }
}
