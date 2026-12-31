import PolynetModel
import SwiftUI

struct Sidebar: View {
  /// With the networks as lists show them.
  let status: DaemonStatus

  @Environment(Navigator.self) private var navigator
  @Environment(Service.self) private var service
  @Environment(AppUpdate.self) private var update: AppUpdate?
  /// Whether all networks fit. If not, the selection stays in its row, so that
  /// it is not in the way when the networks scroll.
  @State private var fits = true

  var body: some View {
    let connected = status.networks.filter { $0.state == .connected }
    let notice = Notice(service, update)
    VStack(alignment: .leading, spacing: 2) {
      row(.overview, Text(L10n.sidebarOverview)) { LetterIcon().fill(style: FillStyle(eoFill: true)) }
      row(
        .devices(nil), Text(L10n.sidebarDevices),
        count: connected.isEmpty ? nil : connected.reduce(0) { $0 + $1.onlineCount }
      ) { Image(systemName: "display").symbolRenderingMode(.monochrome) }
      if !status.networks.isEmpty {
        Text(L10n.sidebarNetworks).line(.caption).foregroundStyle(.secondary)
          .padding(.init(top: 14, leading: 10, bottom: 4, trailing: 0))
          .accessibilityAddTraits(.isHeader)
      }
      ScrollView {
        VStack(spacing: 2) {
          ForEach(status.networks) { network in
            row(
              .network(network.id), Text(verbatim: network.name),
              count: network.state == .connected ? network.onlineCount : nil
            ) { StatusDot(network: network) }
          }
        }
      }
      .scrollBounceBehavior(.basedOnSize)
      .scrollIndicators(.never)
      .onScrollGeometryChange(for: Bool.self) {
        $0.contentSize.height <= $0.containerSize.height
      } action: {
        fits = $1
      }
      if let notice { NoticeView(notice: notice).padding(.bottom, 6).transition(.notice) }
      Button(L10n.joinNetwork) { navigator.sheet = .join(.tailscale) }
        .buttonStyle(.textLink(.emphasized))
        .needsDaemon()
        .padding(.leading, 10)
        .frame(height: 24)
    }
    .animated(Motion.short, value: notice == nil)
    .animated(Motion.short, value: status.networks.map(\.id))
    // The window's own buttons are above the first row.
    .padding(.init(top: 54, leading: 10, bottom: 12, trailing: 10))
    // One for all rows, which goes from one to the other.
    .backgroundPreferenceValue(SelectedRow.self) { row in
      if fits, let row {
        GeometryReader { geometry in
          let frame = geometry[row]
          selection.frame(width: frame.width, height: frame.height).offset(x: frame.minX, y: frame.minY)
        }
        .animated(Motion.short, value: navigator.page.kind)
      }
    }
    .frame(width: 168)
    .frame(maxHeight: .infinity)
    .background(Color.sidebar)
  }

  private func row(_ target: Page, _ title: Text, count: Int? = nil, @ViewBuilder icon: () -> some View) -> some View {
    let isSelected = isSelected(target)
    return Button {
      navigator.page = target
    } label: {
      HStack(spacing: 6) {
        icon().frame(width: 16, height: 16)
        title.line(.emphasized)
        Spacer(minLength: 0)
        if let count {
          RollingText(count.formatted(), value: Double(count)).line(.caption).foregroundStyle(.secondary)
        }
      }
      .padding(.leading, 8)
      .padding(.trailing, 10)
      .frame(height: 32)
      .background { if isSelected, !fits { selection } }
      .anchorPreference(key: SelectedRow.self, value: .bounds) { isSelected ? $0 : nil }
      .contentShape(.rect)
    }
    .buttonStyle(.plain)
    .accessibilityAddTraits(isSelected ? .isSelected : [])
  }

  private var selection: some View { RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Color.selection) }

  private func isSelected(_ target: Page) -> Bool {
    if case .devices = target, case .devices = navigator.page { return true }
    return navigator.page == target
  }
}

/// Where the selected row is.
private struct SelectedRow: PreferenceKey {
  static let defaultValue: Anchor<CGRect>? = nil

  static func reduce(value: inout Anchor<CGRect>?, nextValue: () -> Anchor<CGRect>?) { value = value ?? nextValue() }
}
