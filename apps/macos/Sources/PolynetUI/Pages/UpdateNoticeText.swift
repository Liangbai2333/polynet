import PolynetModel
import SwiftUI

/// What the sidebar says about the version of the app.
struct UpdateNoticeText: View {
  let notice: AppUpdate.Notice

  @Environment(AppUpdate.self) private var update: AppUpdate?
  @Environment(\.openPage) private var openPage

  var body: some View {
    switch notice {
    case .question:
      NoticeText(notice.title, detail: [L10n.updateAskDetail]) {
        NoticeLinks {
          Button(L10n.updateAskYes) { update?.setChecksAutomatically(true) }
          Button(L10n.updateAskNo) { update?.setChecksAutomatically(false) }
        }
      }
    case .available(let version, .replaceable):
      NoticeText(notice.title, detail: [L10n.updateAvailableDetail]) {
        NoticeLinks {
          installButton(L10n.updateInstall)
          laterButton
        }
        NoticeLinks { pageButton(L10n.updateNotes, version) }
      }
    case .available(let version, let place):
      NoticeText(notice.title, detail: place == .notMoved ? [L10n.updateMoveDetail] : []) {
        NoticeLinks {
          pageButton(L10n.updateDownload, version)
          laterButton
        }
      }
    case .running(.downloading(let progress)):
      NoticeText(notice.title, detail: []) { NoticeProgress(value: progress) }
    case .running(.installing):
      NoticeText(notice.title, detail: [L10n.updateInstallingDetail]) { NoticeProgress() }
    case .failed(let version, let detail):
      NoticeText(notice.title, detail: [L10n.updateFailedDetail]) {
        NoticeLinks {
          installButton(L10n.updateRetry)
          pageButton(L10n.updateDownload, version)
        }
        NoticeLinks { CopyButton(text: detail, title: L10n.copyError, hasTitle: true, isTextLink: true) }
      }
    }
  }

  private func installButton(_ title: LocalizedStringResource) -> some View {
    Button(title) { Task { await update?.install() } }.disabled(update?.isBlocked != false)
  }

  private var laterButton: some View { Button(L10n.updateLater) { update?.postpone() } }

  /// The new version and what is new in it are on the same page.
  private func pageButton(_ title: LocalizedStringResource, _ version: String) -> some View {
    Button(title) {
      if let page = AppUpdate.page(of: version) { _ = openPage(page) }
    }
  }
}

extension AppUpdate.Notice {
  var title: LocalizedStringResource {
    switch self {
    case .question: L10n.updateAskTitle
    case .available(let version, _): L10n.updateAvailableTitle(version: version)
    case .running(.downloading): L10n.updateDownloadingTitle
    case .running(.installing): L10n.updateInstallingTitle
    case .failed: L10n.updateFailedTitle
    }
  }
}
