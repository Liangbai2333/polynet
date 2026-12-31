import PolynetModel
import SwiftUI

/// Above the button at the bottom of the sidebar, when there is something to
/// say about the version of the background service or of the app.
struct NoticeView: View {
  static let width: CGFloat = 148

  let notice: Notice

  var body: some View {
    let title = title
    // What is around it stays.
    ZStack(alignment: .topLeading) { text.swaps(title) }
      .padding(.init(top: 8, leading: 10, bottom: 9, trailing: 10))
      .frame(width: Self.width, alignment: .leading)
      .background(Shade.notice, in: .rect(cornerRadius: 8, style: .continuous))
      .animated(Motion.short, value: String(localized: title))
  }

  @ViewBuilder private var text: some View {
    switch notice {
    case .service(let notice): ServiceNoticeText(notice: notice)
    case .app(let notice): UpdateNoticeText(notice: notice)
    }
  }

  private var title: LocalizedStringResource {
    switch notice {
    case .service(let notice): notice.title
    case .app(let notice): notice.title
    }
  }
}

/// What is in a notice, one below the other.
struct NoticeText<Content: View>: View {
  let title: LocalizedStringResource
  let detail: [LocalizedStringResource]
  @ViewBuilder let content: Content

  init(_ title: LocalizedStringResource, detail: [LocalizedStringResource], @ViewBuilder content: () -> Content) {
    self.title = title
    self.detail = detail
    self.content = content()
  }

  var body: some View {
    VStack(alignment: .leading, spacing: 1) {
      Text(title).paragraph(.emphasized).frame(minHeight: TextRole.emphasized.lineHeight)
      if !detail.isEmpty {
        Text(lines: detail).paragraph(.caption).foregroundStyle(.secondary).frame(minHeight: TextRole.caption.lineHeight)
      }
      content
    }
  }
}

/// What the user can do about it.
struct NoticeLinks<Links: View>: View {
  @ViewBuilder let links: Links

  var body: some View {
    // No more than that, or else two do not fit in English.
    HStack(spacing: 8) { links }.buttonStyle(.textLink).padding(.top, 5)
  }
}

struct NoticeProgress: View {
  /// From 0 to 1. Nil if it is not known.
  var value: Double?

  var body: some View {
    ProgressView(value: value).progressViewStyle(.linear).frame(height: 4).padding(.top, 8).padding(.bottom, 3)
  }
}

extension AnyTransition {
  /// It comes up from the edge below it.
  static var notice: AnyTransition { .opacity.combined(with: .offset(y: 12)) }
}
