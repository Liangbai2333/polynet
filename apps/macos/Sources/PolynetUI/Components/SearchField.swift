import AppKit
import SwiftUI

/// The system's search field, which SwiftUI only has in toolbars.
struct SearchField: NSViewRepresentable {
  let prompt: LocalizedStringResource
  @Binding var text: String
  /// In the panel it has the focus whenever that opens, and Esc closes the panel
  /// instead of clearing the field.
  var isInPanel = false
  /// Moves the selection in the list below by some lines.
  let move: (Int) -> Void
  /// For the Return key.
  var submit: (() -> Void)?

  func makeNSView(context: Context) -> NSSearchField {
    let field = isInPanel ? FirstField() : NSSearchField()
    field.placeholderString = String(localized: prompt)
    field.delegate = context.coordinator
    // The delegate is not told when the button in the field or Esc clears it.
    field.target = context.coordinator
    field.action = #selector(Coordinator.changed)
    field.sendsSearchStringImmediately = true
    // The caret says enough where the field always has the focus.
    if isInPanel { field.focusRingType = .none }
    field.setContentHuggingPriority(.defaultLow, for: .horizontal)
    return field
  }

  func updateNSView(_ field: NSSearchField, context: Context) {
    context.coordinator.field = self
    if field.stringValue != text { field.stringValue = text }
  }

  func makeCoordinator() -> Coordinator { Coordinator(field: self) }

  private final class FirstField: NSSearchField {
    override func viewDidMoveToWindow() {
      super.viewDidMoveToWindow()
      window?.initialFirstResponder = self
    }
  }

  @MainActor
  final class Coordinator: NSObject, NSSearchFieldDelegate {
    var field: SearchField

    init(field: SearchField) { self.field = field }

    @objc func changed(_ sender: NSSearchField) {
      if field.text != sender.stringValue { field.text = sender.stringValue }
    }

    func controlTextDidChange(_ notification: Notification) {
      if let sender = notification.object as? NSSearchField { changed(sender) }
    }

    func control(_ control: NSControl, textView: NSTextView, doCommandBy command: Selector) -> Bool {
      switch command {
      case #selector(NSResponder.moveUp): field.move(-1)
      case #selector(NSResponder.moveDown): field.move(1)
      case #selector(NSResponder.insertNewline):
        guard let submit = field.submit else { return false }
        submit()
      case #selector(NSResponder.cancelOperation) where field.isInPanel: control.window?.cancelOperation(nil)
      default: return false
      }
      return true
    }
  }
}
