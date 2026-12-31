import AppKit
import SwiftUI

/// Copies a text and shows for a moment that it did.
struct CopyButton: View {
  let text: String
  let title: LocalizedStringResource
  /// Shows the title instead of a symbol.
  var hasTitle = false
  /// With a title: only the text in the accent color, without a border.
  var isTextLink = false

  /// Counts, so that a second click starts the moment again.
  @State private var copies = 0
  @State private var isCopied = false

  var body: some View {
    Button {
      NSPasteboard.general.clearContents()
      NSPasteboard.general.setString(text, forType: .string)
      AccessibilityNotification.Announcement(String(localized: L10n.copied)).post()
      copies += 1
      isCopied = true
    } label: {
      if hasTitle {
        // Both are there, so that the button keeps its width.
        ZStack {
          Text(title).opacity(isCopied ? 0 : 1)
          Text(L10n.copied).opacity(isCopied ? 1 : 0)
        }
      } else {
        Image(systemName: isCopied ? "checkmark" : "square.on.square")
          .contentTransition(.symbolEffect(.replace))
          .font(.system(size: 11, weight: .medium))
          .frame(width: 16, height: 16)
          .contentShape(.rect.inset(by: -4))
      }
    }
    .animated(Motion.short, value: isCopied)
    .buttonStyle(CopyButtonStyle(hasTitle: hasTitle, isTextLink: isTextLink))
    .accessibilityLabel(Text(title))
    .help(Text(title))
    .task(id: copies) {
      guard copies > 0 else { return }
      try? await Task.sleep(for: .seconds(1.5))
      if !Task.isCancelled { isCopied = false }
    }
  }
}

private struct CopyButtonStyle: PrimitiveButtonStyle {
  let hasTitle: Bool
  let isTextLink: Bool

  func makeBody(configuration: Configuration) -> some View {
    if hasTitle, isTextLink {
      Button(configuration).buttonStyle(.textLink)
    } else if hasTitle {
      Button(configuration).buttonStyle(.bordered)
    } else {
      Button(configuration).buttonStyle(.plain).foregroundStyle(.secondary)
    }
  }
}
