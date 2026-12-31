import AppKit
import SwiftUI

extension NSWindow {
  /// Fills the window with a view that has no say in how large the window is.
  func setContent(_ view: some View) {
    let host = NSHostingView(rootView: view)
    host.sizingOptions = []
    host.safeAreaRegions = []
    host.autoresizingMask = [.width, .height]
    // As the content view itself it would still change the size of the window,
    // which can go on until AppKit raises an exception.
    let content = NSView(frame: host.frame)
    content.addSubview(host)
    contentView = content
  }
}
