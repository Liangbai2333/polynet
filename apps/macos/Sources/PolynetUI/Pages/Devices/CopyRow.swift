import SwiftUI

/// A row in a card with something that can be copied, like an address.
struct CopyRow: View {
  let title: Text
  let detail: Text?
  let value: String
  /// The name of the button.
  let copy: LocalizedStringResource

  init(_ title: Text, detail: Text? = nil, value: String, copy: LocalizedStringResource) {
    self.title = title
    self.detail = detail
    self.value = value
    self.copy = copy
  }

  var body: some View {
    InfoRow(title, detail: detail) {
      HStack(spacing: 4) {
        CopyButton(text: value, title: copy)
        Text(verbatim: value).truncationMode(.middle).monospacedDigit()
      }
    }
  }
}
