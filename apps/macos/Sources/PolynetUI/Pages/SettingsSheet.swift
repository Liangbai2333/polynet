import PolynetModel
import SwiftUI

/// Changes the settings of a network.
public struct SettingsSheet: View {
  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @State private var editor: SettingsEditor
  @FocusState private var focus: NetworkForm.Field?

  init(network: Network.ID) { self.init(SettingsEditor(network: network)) }

  /// With an editor that may have the settings already.
  public init(_ editor: SettingsEditor) { _editor = State(initialValue: editor) }

  public var body: some View {
    SheetLayout {
      Text(L10n.settingsTitle(network: editor.network)).line(.sheetTitle).truncationMode(.middle)
        .accessibilityAddTraits(.isHeader)
      if let failure = editor.failure {
        Text(plain: failure.text).paragraph(.body).padding(.top, 8)
      } else {
        Text(L10n.settingsNote).line(.body).foregroundStyle(.secondary).padding(.bottom, 14)
        fields
      }
      FormFailure(error: editor.form?.failure, room: 22)
    } buttons: {
      if editor.isSaving { ProgressView().controlSize(.small) }
      Button(L10n.cancel) { navigator.sheet = nil }.keyboardShortcut(.cancelAction).disabled(editor.isSaving)
      if editor.failure == nil {
        Button(L10n.save, action: save).keyboardShortcut(.defaultAction).disabled(!editor.canSave)
      } else {
        Button(L10n.retry) { Task { await editor.load(from: store.daemon) } }.keyboardShortcut(.defaultAction)
      }
    }
    .task { if editor.form == nil { await editor.load(from: store.daemon) } }
    .onDisappear { editor.form?.secret = "" }
  }

  /// Until the settings are there, empty fields take their place, so that the
  /// sheet has its size from the start. That is over before it has opened.
  private var fields: some View {
    NetworkFields(
      form: Binding { editor.form ?? placeholder } set: { if editor.form != nil { editor.form = $0 } },
      networks: [], defaultHostName: editor.defaultHostName, focus: $focus
    )
    .opacity(editor.form == nil ? 0 : 1)
    .disabled(editor.form == nil || editor.isSaving)
  }

  private var placeholder: NetworkForm {
    let isEasyTier = store.status?.networks.first { $0.id == editor.network }?.kind == .easyTier
    return NetworkForm(
      changing: editor.network, isEasyTier ? .easyTier(EasyTierSettings()) : .tailscale(TailscaleSettings()))
  }

  private func save() {
    Task {
      guard await editor.save(to: store) else {
        focus = editor.form?.firstMistake
        return
      }
      guard navigator.sheet == .settings(editor.network) else { return }
      if editor.changesTailnet { navigator.page = .network(editor.network) }
      navigator.sheet = nil
    }
  }
}
