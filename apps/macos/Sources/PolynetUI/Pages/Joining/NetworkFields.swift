import PolynetModel
import SwiftUI

/// The fields of a NetworkForm, for a new network or one whose settings change.
struct NetworkFields: View {
  @Binding var form: NetworkForm
  /// The names that are taken.
  let networks: [Network.ID]
  /// What this Mac is called if the user does not say.
  var defaultHostName = ""
  @FocusState.Binding var focus: NetworkForm.Field?

  var body: some View {
    Group {
      if form.kind == .easyTier, form.nodes.count > 6 {
        // Otherwise the buttons may be below the end of the screen.
        ScrollView { rows.padding(Self.focusRing) }
          .frame(height: 400)
          .padding(-Self.focusRing)
      } else {
        rows
      }
    }
    .onChange(of: focus) { old, _ in
      if let old { form.check(old, networks: form.isNew ? networks : []) }
    }
  }

  /// How far the ring around the field with the focus goes outside of it.
  private static let focusRing: CGFloat = 4

  private var rows: some View {
    FormRows {
      if form.isNew { name }
      Group {
        switch form.kind {
        case .tailscale:
          controlServer
        case .easyTier:
          FormRow(L10n.fieldNetworkName, mistake: mistake(.networkName)) {
            textField(L10n.fieldNetworkName, $form.networkName, .networkName)
          }
          password
          ForEach(form.nodes) { node($0) }
          FormRow(L10n.fieldAddress, mistake: mistake(.address)) {
            textField(L10n.fieldAddress, $form.address, .address)
          }
        }
      }
      .transition(.swap)
      if !form.isNew {
        FormRow(L10n.fieldHostName, mistake: mistake(.hostName)) {
          textField(L10n.fieldHostName, $form.hostName, .hostName, prompt: Text(verbatim: defaultHostName))
        }
        FormRow(nil, height: 16) {
          Toggle(isOn: $form.acceptsRoutes) { Text(L10n.fieldAcceptsRoutes).line(.body) }.toggleStyle(.checkbox)
        }
      }
    }
  }

  private var name: some View {
    FormRow(L10n.fieldName, mistake: mistake(.name)) {
      textField(L10n.fieldName, $form.name, .name)
    } note: {
      FormNote(L10n.fieldNameNote(device: "nas.\(exampleName)"))
    }
  }

  private var controlServer: some View {
    FormRow(L10n.fieldControlServer, mistake: mistake(.controlURL)) {
      // An empty field means Tailscale's own, so that is what it says. It has
      // the color of a value, because it is one.
      textField(
        L10n.fieldControlServer, $form.controlURL, .controlURL,
        prompt: Text(L10n.fieldControlServerOfficial).foregroundStyle(.primary))
    } note: {
      FormNote(form.isNew ? L10n.fieldControlServerNote : L10n.fieldControlServerChange)
    }
  }

  private var password: some View {
    FormRow(L10n.fieldPassword, mistake: mistake(.secret)) {
      SecureField(text: $form.secret, prompt: form.isNew ? Text(verbatim: "") : Text(L10n.fieldPasswordKeep)) {
        Text(L10n.fieldPassword)
      }
      .formField($focus, .secret, L10n.fieldPassword)
      .accessibilityHint(hint(.secret))
    }
  }

  private func node(_ node: NetworkForm.Node) -> some View {
    let isFirst = node.id == form.nodes.first?.id
    let isLast = node.id == form.nodes.last?.id
    return FormRow(isFirst ? L10n.fieldNode : nil, mistake: mistake(.node(node.id))) {
      HStack(spacing: 6) {
        // Not a binding to the element: the line may be gone when the field
        // still has something to say.
        textField(
          L10n.fieldNode,
          Binding {
            form.nodes.first { $0.id == node.id }?.text ?? ""
          } set: { text in
            if let index = form.nodes.firstIndex(where: { $0.id == node.id }) { form.nodes[index].text = text }
          }, .node(node.id))
        if form.nodes.count > 1 {
          Button {
            form.removeNode(node.id)
          } label: {
            Image(systemName: "minus.circle").foregroundStyle(.secondary)
          }
          .buttonStyle(.plain)
          .help(Text(L10n.fieldNodeRemove))
          .accessibilityLabel(Text(L10n.fieldNodeRemove))
        }
      }
    } note: {
      if isLast {
        HStack(spacing: 8) {
          if isFirst, form.isNew {
            FormNote(L10n.fieldNodeNote)
            Spacer(minLength: 0)
          }
          Button {
            focus = form.addNode()
          } label: {
            Text(L10n.fieldNodeAdd).line(.caption)
          }
          .buttonStyle(.link)
        }
      }
    }
  }

  private func textField(
    _ title: LocalizedStringResource, _ text: Binding<String>, _ field: NetworkForm.Field,
    // Without one, the title would be in the field as well.
    prompt: Text = Text(verbatim: "")
  ) -> some View {
    TextField(text: text, prompt: prompt) { Text(title) }
      .formField($focus, field, title)
      .autocorrectionDisabled()
      .accessibilityHint(hint(field))
  }

  private func hint(_ field: NetworkForm.Field) -> Text { mistake(field).map { Text($0) } ?? Text(verbatim: "") }

  private func mistake(_ field: NetworkForm.Field) -> LocalizedStringResource? {
    form.mistakes[field]?.text(in: field, of: form)
  }

  /// The name in the example under it, short enough for one line.
  private var exampleName: String {
    let name = form.network
    if name.isEmpty { return "home" }
    return name.count <= 24 ? name : name.prefix(23) + "…"
  }
}

extension View {
  /// VoiceOver does not get the title from the field's own label.
  fileprivate func formField(
    _ focus: FocusState<NetworkForm.Field?>.Binding, _ field: NetworkForm.Field, _ title: LocalizedStringResource
  ) -> some View {
    textFieldStyle(.roundedBorder).labelsHidden().focused(focus, equals: field).accessibilityLabel(Text(title))
  }
}
