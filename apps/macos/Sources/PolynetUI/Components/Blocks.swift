import SwiftUI

/// The title of a page, with a line about its state and buttons on the right.
struct PageHeader<Icon: View, Actions: View>: View {
  let title: Text
  let subtitle: Text
  /// What the title and the subtitle are about. If that is something else, they
  /// fade into the next ones.
  let topics: [AnyHashable]
  @ViewBuilder var icon: Icon
  @ViewBuilder var actions: Actions

  init(
    _ title: Text, subtitle: Text, topics: [AnyHashable] = [0, 0], @ViewBuilder icon: () -> Icon = { EmptyView() },
    @ViewBuilder actions: () -> Actions = { EmptyView() }
  ) {
    self.title = title
    self.subtitle = subtitle
    self.topics = topics
    self.icon = icon()
    self.actions = actions()
  }

  var body: some View {
    HStack(spacing: 14) {
      icon
      VStack(alignment: .leading, spacing: 0) {
        title.line(.pageTitle).contentTransition(.numericText()).swaps(topics[0])
        subtitle.line(.body).foregroundStyle(.secondary).monospacedDigit().contentTransition(.identity).swaps(topics[1])
      }
      Spacer(minLength: 0)
      HStack(spacing: 10) { actions }
    }
    .frame(minHeight: 49)
    .accessibilityElement(children: .contain)
  }
}

/// The title of a block on a page.
struct SectionHeader<Trailing: View>: View {
  let title: LocalizedStringResource
  let space: CGFloat
  @ViewBuilder var trailing: Trailing

  /// The space is what is between the title and the block above.
  init(
    _ title: LocalizedStringResource, space: CGFloat = 18, @ViewBuilder trailing: () -> Trailing = { EmptyView() }
  ) {
    self.title = title
    self.space = space
    self.trailing = trailing()
  }

  var body: some View {
    HStack(spacing: 6) {
      Text(title).line(.headline).accessibilityAddTraits(.isHeader)
      Spacer(minLength: 0)
      trailing
    }
    .padding(.top, space)
    .padding(.bottom, 6)
  }
}

/// A block of rows with lines between them.
struct Card<Content: View>: View {
  @ViewBuilder var content: Content

  var body: some View {
    VStack(spacing: 0) {
      Group(subviews: content) { rows in
        ForEach(rows) { row in
          if row.id != rows.first?.id {
            Rectangle().fill(Color.divider).frame(height: 1).padding(.horizontal, 14)
          }
          row
        }
      }
    }
    .background(Color.card, in: .rect(cornerRadius: 10, style: .continuous))
  }
}

/// A row in a card: what it is on the left, its value or a control on the
/// right.
struct InfoRow<Trailing: View>: View {
  let title: Text
  let detail: Text?
  @ViewBuilder var trailing: Trailing

  init(_ title: Text, detail: Text? = nil, @ViewBuilder trailing: () -> Trailing) {
    self.title = title
    self.detail = detail
    self.trailing = trailing()
  }

  var body: some View {
    HStack(spacing: 12) {
      VStack(alignment: .leading, spacing: 2) {
        title.line(.body)
        detail?.line(.caption).foregroundStyle(.secondary)
      }
      Spacer(minLength: 0)
      trailing.font(TextRole.body.font).foregroundStyle(.secondary).lineLimit(1)
    }
    .padding(.horizontal, 14)
    .padding(.vertical, detail == nil ? 8 : 9)
  }
}

/// Whether what belongs to a row is shown below it.
struct DisclosureChevron: View {
  let isOpen: Bool

  var body: some View {
    Image(systemName: "chevron.right")
      .font(.system(size: 9, weight: .semibold))
      .rotationEffect(isOpen ? .degrees(90) : .zero)
      .animated(Motion.short, value: isOpen)
      .accessibilityHidden(true)
  }
}

/// What a page says when it has nothing else to show.
struct EmptyState<Action: View>: View {
  let title: Text
  let message: Text
  @ViewBuilder var action: Action

  init(_ title: Text, message: Text, @ViewBuilder action: () -> Action = { EmptyView() }) {
    self.title = title
    self.message = message
    self.action = action()
  }

  var body: some View {
    VStack(spacing: 6) {
      title.line(.sheetTitle)
      message.paragraph(.body).foregroundStyle(.secondary).multilineTextAlignment(.center).frame(maxWidth: 360)
      Group(subviews: action) { views in
        if !views.isEmpty { HStack(spacing: 8) { views }.padding(.top, 14) }
      }
    }
    .padding(.bottom, 66)
    .frame(maxWidth: .infinity, maxHeight: .infinity)
  }
}

/// Fills the window, or the menu bar panel, when there is nothing else to show.
struct FullPage<Action: View>: View {
  let title: LocalizedStringResource
  let message: Text
  @ViewBuilder var action: Action

  init(_ title: LocalizedStringResource, message: Text, @ViewBuilder action: () -> Action = { EmptyView() }) {
    self.title = title
    self.message = message
    self.action = action()
  }

  var body: some View {
    VStack(spacing: 0) {
      // Stays when the page says something else.
      LiveIcon(connected: 0, size: 56, isWhole: true).padding(.bottom, 18)
        .animated(Motion.short, value: String(localized: title))
      VStack(spacing: 0) {
        Text(title).line(.panelTitle).padding(.bottom, 4)
        message.paragraph(.body).foregroundStyle(.secondary).multilineTextAlignment(.center).frame(maxWidth: 320)
        Group(subviews: action) { views in
          if !views.isEmpty { HStack(spacing: 8) { views }.padding(.top, 18) }
        }
      }
      .swaps(title)
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity)
  }
}
