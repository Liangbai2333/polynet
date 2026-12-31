import AppKit
import PolynetModel
import SwiftUI

/// Fills the window or the panel when the background service is why there are
/// no networks to show.
struct ServicePage: View {
  let state: ServiceState

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @Environment(Service.self) private var service
  @Environment(\.openPage) private var openPage

  var body: some View {
    FullPage(state.title, message: Text(lines: message)) {
      actions.disabled(service.isBusy)
    }
  }

  @ViewBuilder private var actions: some View {
    switch state {
    case .stopped:
      Button(L10n.serviceStart, action: start).buttonStyle(.borderedProminent)
    // Starting it would only help until the Mac restarts.
    case .turnedOff:
      Button(L10n.openSystemSettings, action: service.openSystemSettings).buttonStyle(.borderedProminent)
    case .outdated:
      Button(L10n.serviceUpdate, action: update).buttonStyle(.borderedProminent)
    case .installFailed(let failure):
      copyButton(failure)
      Button(L10n.retry, action: install).buttonStyle(.borderedProminent)
    case .startFailed(let failure):
      copyButton(failure)
      Button(L10n.serviceRetry, action: start).buttonStyle(.borderedProminent)
    case .updateFailed(let failure):
      copyButton(failure)
      Button(L10n.serviceRetry, action: update).buttonStyle(.borderedProminent)
    case .installing, .starting, .updating:
      ProgressView().progressViewStyle(.linear).frame(width: 200, height: 4)
    case .uninstalled(_, _, let failure):
      if let failure { copyButton(failure) }
      Button(L10n.showInFinder) { NSWorkspace.shared.activateFileViewerSelecting([Bundle.main.bundleURL]) }
      Button(L10n.quit) { NSApp.terminate(nil) }.buttonStyle(.borderedProminent)
    case .misconfigured(let problems):
      CopyButton(text: problems.report, title: L10n.copyErrorMessage, hasTitle: true)
      if let file = service.configurationFile {
        CopyButton(text: file, title: L10n.copyFilePath, hasTitle: true)
      }
    case .notAllowed:
      if let command = service.commandToAllow { CommandToCopy(command: command) }
    case .failed:
      EmptyView()
    }
  }

  private func copyButton(_ failure: ServiceFailure) -> some View {
    CopyButton(text: failure.report, title: L10n.copyErrorMessage, hasTitle: true)
  }

  private var message: [LocalizedStringResource] {
    switch state {
    case .installing: [L10n.serviceInstallingMessage]
    case .installFailed(let failure): failure.lines(of: .install)
    case .stopped: [L10n.serviceStoppedMessage]
    case .turnedOff: [L10n.serviceTurnedOffMessage]
    case .starting: [L10n.serviceStartingMessage]
    case .startFailed(let failure): failure.lines(of: .start)
    case .notAllowed:
      [
        L10n.serviceNotAllowedMessage,
        service.commandToAllow == nil ? L10n.serviceNotAllowedOperators : L10n.serviceNotAllowedAdvice,
      ]
    case .outdated: [L10n.serviceOutdatedMessage, L10n.serviceOutdatedNetworks]
    case .misconfigured(let problems): problems.misconfiguredLines
    case .updating: [L10n.serviceUpdatingMessage]
    case .updateFailed(let failure): failure.lines(of: .update)
    case .uninstalled(let deletedData, let warnings, let failure):
      warnings.uninstalledLines(deletedData: deletedData, failure: failure)
    case .failed(let error): [error.text]
    }
  }

  private func start() { Task { await service.start() } }
  private func update() { Task { await service.update() } }

  /// Goes on with the network that the user wanted to join.
  private func install() {
    guard let joining = service.joining else { return service.dismissFailure() }
    Task { await joining.run(in: store, service, navigator, open: openPage) }
  }
}

extension ServiceState {
  var title: LocalizedStringResource {
    switch self {
    case .installing: L10n.serviceInstallingTitle
    case .installFailed: L10n.serviceInstallFailedTitle
    case .stopped, .turnedOff: L10n.serviceStoppedTitle
    case .starting: L10n.serviceStartingTitle
    case .startFailed: L10n.serviceStartFailedTitle
    case .notAllowed: L10n.serviceNotAllowedTitle
    case .outdated: L10n.serviceOutdatedTitle
    case .misconfigured: L10n.serviceMisconfiguredTitle
    case .updating: L10n.serviceUpdatingTitle
    case .updateFailed: L10n.serviceUpdateFailedTitle
    case .uninstalled: L10n.uninstalledTitle
    case .failed: L10n.serviceFailedTitle
    }
  }
}

/// A command for Terminal, all of it, and a button that copies it.
private struct CommandToCopy: View {
  let command: String

  var body: some View {
    VStack(spacing: 14) {
      // Lines end at spaces, not in the middle of "--operator". What does that is
      // invisible and must not be copied, so the text cannot be selected.
      Text(verbatim: command.replacing("-", with: "-\u{2060}")).paragraph(.body).monospaced()
        .accessibilityLabel(Text(verbatim: command))
        .padding(.horizontal, 10).padding(.vertical, 7)
        .background(Shade.notice, in: .rect(cornerRadius: 8, style: .continuous))
        .frame(maxWidth: 440)
      CopyButton(text: command, title: L10n.copyCommand, hasTitle: true)
    }
  }
}

/// What the sidebar says about the background service.
struct ServiceNoticeText: View {
  let notice: ServiceNotice

  @Environment(Service.self) private var service

  var body: some View {
    switch notice {
    case .available(let failure):
      NoticeText(notice.title, detail: detail) {
        NoticeLinks {
          Button(L10n.serviceUpdate, action: update)
          copyButton(failure)
        }
        .disabled(service.isBusy)
      }
    case .updating:
      NoticeText(notice.title, detail: detail) { NoticeProgress() }
    case .failed(let failure):
      NoticeText(notice.title, detail: detail) {
        NoticeLinks {
          Button(L10n.serviceRetry, action: update)
          copyButton(failure)
        }
        .disabled(service.isBusy)
      }
    case .turnedOff:
      NoticeText(notice.title, detail: detail) {
        NoticeLinks { Button(L10n.serviceTurnedOffOpen, action: service.openSystemSettings) }
      }
    }
  }

  private var detail: [LocalizedStringResource] {
    switch notice {
    case .available(nil): [L10n.serviceUpdateDetail]
    case .available: [L10n.serviceUpdateFailedBefore]
    case .updating: [L10n.serviceUpdatingDetail]
    case .failed(let failure): failure.updateNotice
    case .turnedOff: [L10n.serviceTurnedOffDetail]
    }
  }

  @ViewBuilder private func copyButton(_ failure: ServiceFailure?) -> some View {
    if let failure { CopyButton(text: failure.report, title: L10n.copyError, hasTitle: true, isTextLink: true) }
  }

  private func update() { Task { await service.update() } }
}

extension ServiceNotice {
  var title: LocalizedStringResource {
    switch self {
    case .available: L10n.serviceUpdateTitle
    case .updating: L10n.serviceUpdatingTitle
    case .failed: L10n.serviceUpdateFailedTitle
    case .turnedOff: L10n.serviceTurnedOffTitle
    }
  }
}
