import PolynetModel
import SwiftUI

/// Explains the kinds of networks to somebody who has none yet.
struct KindChoice: View {
  /// What joining the first network does besides.
  let note: LocalizedStringResource?
  let back: () -> Void
  let join: (Network.Kind) -> Void

  var body: some View {
    VStack(spacing: 0) {
      Text(L10n.choiceTitle).line(.pageTitle).padding(.bottom, 6).accessibilityAddTraits(.isHeader)
      Text(L10n.choiceMessage).line(.body).foregroundStyle(.secondary).padding(.bottom, 24)
      HStack(spacing: 20) {
        KindCard(
          kind: .tailscale, summary: L10n.choiceTailscale,
          points: [
            ("person", L10n.choiceTailscaleAccount), ("display", L10n.choiceTailscaleAdmin),
            ("server.rack", L10n.choiceTailscaleHeadscale),
          ], button: L10n.choiceTailscaleJoin, join: join)
        KindCard(
          kind: .easyTier, summary: L10n.choiceEasyTier,
          points: [
            ("key", L10n.choiceEasyTierPassword),
            ("point.3.connected.trianglepath.dotted", L10n.choiceEasyTierDirect), ("link", L10n.choiceEasyTierNode),
          ], button: L10n.choiceEasyTierJoin, join: join)
      }
      .fixedSize()
      // Takes up its room without a text, too.
      Text(note ?? L10n.choiceInstall).line(.caption).foregroundStyle(.secondary).padding(.top, 24)
        .opacity(note == nil ? 0 : 1)
        .accessibilityHidden(note == nil)
    }
    // A little below the middle, because the window's buttons are above.
    .padding(.top, 16)
    .frame(maxWidth: .infinity, maxHeight: .infinity)
    .overlay(alignment: .topLeading) {
      BackButton(action: back).padding(BackButton.corner)
    }
  }
}

/// In the upper left corner of a page that fills the window.
struct BackButton: View {
  /// Where it is on a page that fills the window: below the window's own
  /// buttons.
  static let corner = EdgeInsets(top: 48, leading: 20, bottom: 0, trailing: 0)

  var title = L10n.back
  let action: () -> Void

  var body: some View {
    Button(action: action) {
      HStack(spacing: 4) {
        Image(systemName: "chevron.left").accessibilityHidden(true)
        Text(title)
      }
    }
    .buttonStyle(.textLink)
    .keyboardShortcut(.cancelAction)
  }
}

private struct KindCard: View {
  let kind: Network.Kind
  let summary: LocalizedStringResource
  let points: [(symbol: String, text: LocalizedStringResource)]
  let button: LocalizedStringResource
  let join: (Network.Kind) -> Void

  var body: some View {
    VStack(alignment: .leading, spacing: 18) {
      HStack(spacing: 12) {
        KindLogo(kind: kind)
        VStack(alignment: .leading, spacing: 2) {
          Text(verbatim: kind.name).line(.sheetTitle).accessibilityAddTraits(.isHeader)
          Text(summary).line(.body).foregroundStyle(.secondary)
        }
      }
      VStack(alignment: .leading, spacing: 12) {
        ForEach(points, id: \.symbol) { point in
          HStack(spacing: 10) {
            Image(systemName: point.symbol).symbolRenderingMode(.monochrome).font(.system(size: 14))
              .frame(width: 18, height: 18)
              .accessibilityHidden(true)
            Text(point.text).line(.body)
          }
        }
      }
      Button(button) { join(kind) }.buttonStyle(.borderedProminent)
    }
    .padding(20)
    .frame(width: 320, alignment: .leading)
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
    .accessibilityElement(children: .contain)
  }
}
