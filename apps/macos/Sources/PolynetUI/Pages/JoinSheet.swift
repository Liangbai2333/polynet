import PolynetModel
import SwiftUI

/// Joins a network.
public struct JoinSheet: View {
  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @Environment(Service.self) private var service
  @Environment(\.openPage) private var openPage
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  @State private var joining: Joining
  @FocusState private var focus: NetworkForm.Field?

  /// Goes on with a network that is being joined.
  init(_ joining: Joining) { _joining = State(initialValue: joining) }

  /// With a form that is filled in already.
  public init(_ form: NetworkForm) { self.init(Joining(form)) }

  public var body: some View {
    ZStack(alignment: .top) {
      switch joining.step {
      case .form, .adding, .cancelling(nil):
        form.transition(.step(x: -40, isReduced: reduceMotion))
      case .login(let login), .cancelling(let login?):
        LoginView(
          network: login.network, phase: login.phase, connected: store.connectedCount, isCancelling: isCancelling,
          reopen: { login.reopen(with: openPage) }, retry: login.retry, cancel: joining.cancel
        )
        .transition(.step(x: 40, isReduced: reduceMotion))
      }
    }
    .animation(reduceMotion ? nil : .smooth(duration: 0.35), value: isLoggingIn)
    // The ring around the field would stay a moment longer than the field.
    .onChange(of: isLoggingIn) { if isLoggingIn { focus = nil } }
    .onDisappear {
      // Unless the form was sent. It goes on without the sheet then.
      if service.joining !== joining { joining.form.secret = "" }
    }
  }

  private var form: some View {
    SheetLayout {
      Text(L10n.joinTitle).line(.sheetTitle).accessibilityAddTraits(.isHeader)
      KindPicker(kind: $joining.form.kind).padding(.top, 10).padding(.bottom, 8)
      Text(joining.form.kind == .tailscale ? L10n.joinTailscale : L10n.joinEasyTier)
        .line(.body).foregroundStyle(.secondary).padding(.bottom, 14)
        .swaps(joining.form.kind)
      NetworkFields(form: $joining.form, networks: store.status?.networks.map(\.id) ?? [], focus: $focus)
      FormFailure(error: joining.form.failure)
    } buttons: {
      if !isEditing { ProgressView().controlSize(.small) }
      Button(L10n.cancel) { isEditing ? navigator.sheet = nil : joining.cancel() }
        .keyboardShortcut(.cancelAction)
        .disabled(isCancelling)
      Button(joining.form.kind == .tailscale ? L10n.joinAndLogIn : L10n.join, action: submit)
        .keyboardShortcut(.defaultAction)
        .disabled(!isEditing || joining.form.hasMistakes)
    }
    .disabled(isCancelling)
    // The default focus alone would go to the kind if the keyboard can reach all
    // controls.
    .defaultFocus($focus, joining.form.firstMistake ?? .name)
    .onAppear { focus = joining.form.firstMistake ?? .name }
  }

  private var isEditing: Bool { joining.isEditing }

  private var isLoggingIn: Bool {
    if case .login = joining.step { true } else { false }
  }

  private var isCancelling: Bool {
    if case .cancelling = joining.step { true } else { false }
  }

  private func submit() {
    Task {
      if await joining.run(in: store, service, navigator, open: openPage) == .refused {
        focus = joining.form.firstMistake
      }
    }
  }
}

/// Which kind of network to join.
private struct KindPicker: View {
  @Binding var kind: Network.Kind

  var body: some View {
    Group {
      if #available(macOS 27, *) {
        picker.pickerStyle(.tabs).buttonSizing(.flexible)
      } else if #available(macOS 26, *) {
        picker.pickerStyle(.segmented).buttonSizing(.flexible)
      } else {
        // As wide as the sheet by itself.
        picker.pickerStyle(.segmented)
      }
    }
    .controlSize(.large)
    .buttonBorderShape(.roundedRectangle)
    .labelsHidden()
    .frame(height: 30)
  }

  private var picker: some View {
    Picker(selection: $kind) {
      ForEach([Network.Kind.tailscale, .easyTier], id: \.self) { Text(verbatim: $0.name).tag($0) }
    } label: {
      Text(L10n.joinKind)
    }
  }
}
