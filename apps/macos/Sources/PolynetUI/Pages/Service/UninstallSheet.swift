import PolynetModel
import SwiftUI

/// Asks before the background service is removed, and shows that it is.
struct UninstallSheet: View {
  @Environment(Navigator.self) private var navigator
  @Environment(Service.self) private var service
  @State private var deletesData = false

  var body: some View {
    ZStack(alignment: .top) {
      if case .running(.uninstall) = service.activity {
        UninstallProgress().transition(.swap)
      } else {
        question.transition(.swap)
      }
    }
    .frame(width: 440)
    .interactiveDismissDisabled(service.isBusy)
    .onDisappear { service.dismissFailure() }
  }

  private var question: some View {
    VStack(alignment: .leading, spacing: 0) {
      Text(L10n.uninstallTitle).line(.sheetTitle).padding(.bottom, 2).accessibilityAddTraits(.isHeader)
      Text(lines: [L10n.uninstallMessage, L10n.uninstallPassword]).paragraph(.body).foregroundStyle(.secondary)
      Toggle(isOn: $deletesData) { Text(L10n.uninstallData).line(.body) }
        .toggleStyle(.checkbox)
        .disabled(service.isBusy)
        .padding(.top, 14)
      if let failure {
        Text(lines: failure.lines(of: .uninstall(deletesData: deletesData)))
          .paragraph(.body).foregroundStyle(Color.mistake).textSelection(.enabled).padding(.top, 14)
      }
      HStack(spacing: 8) {
        if service.isBusy { ProgressView().controlSize(.small) }
        if let failure { CopyButton(text: failure.report, title: L10n.copyErrorMessage, hasTitle: true) }
        Spacer(minLength: 0)
        Button(L10n.cancel, role: .cancel) { navigator.sheet = nil }.keyboardShortcut(.cancelAction)
        // Return does not do what cannot be undone.
        Button(role: .destructive, action: uninstall) {
          // Before macOS 26 the tint does not make the text red.
          if service.isBusy { Text(L10n.uninstall) } else { Text(L10n.uninstall).foregroundStyle(.red) }
        }
        .buttonStyle(.bordered)
        .tint(.red)
      }
      .disabled(service.isBusy)
      .padding(.top, 18)
    }
    .padding(.init(top: 22, leading: 24, bottom: 20, trailing: 24))
    .frame(maxWidth: .infinity, alignment: .leading)
  }

  private var failure: ServiceFailure? {
    if case .failed(.uninstall, let failure) = service.activity { failure } else { nil }
  }

  private func uninstall() {
    Task {
      if await service.uninstall(deletingData: deletesData) {
        navigator.sheet = nil
      } else if let failure {
        let text = failure.lines(of: .uninstall(deletesData: deletesData)).map { String(localized: $0) }
        AccessibilityNotification.Announcement(text.joined(separator: " ")).post()
      }
    }
  }
}

private struct UninstallProgress: View {
  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      Text(L10n.uninstallingTitle).line(.sheetTitle).padding(.bottom, 2).accessibilityAddTraits(.isHeader)
      Text(L10n.uninstallingMessage).line(.body).foregroundStyle(.secondary)
      ProgressView().progressViewStyle(.linear).frame(height: 4).padding(.top, 16)
    }
    .padding(.init(top: 22, leading: 24, bottom: 26, trailing: 24))
  }
}
