import PolynetModel
import SwiftUI

/// The devices of all networks, or the details of one of them.
///
/// What the user searched for stays while they look at a device that was found.
struct DevicesPage: View {
  let status: DaemonStatus
  let selection: DeviceItem?

  @Environment(AppStore.self) private var store
  @Environment(Navigator.self) private var navigator
  @Environment(\.clock) private var clock
  @Environment(\.accessibilityReduceMotion) private var reduceMotion
  /// The device that is shown, with the name by which it is found again.
  @State private var last: ChosenDevice?
  @State private var typed = ""
  @State private var lookUp = AddressLookUp()
  /// The networks whose devices that are offline are there too.
  @State private var open: Set<Network.ID> = []
  /// What was clicked, which becomes the page that opens.
  @State private var opened: Shared?
  /// Where a device's page comes from if another one was there: 1 from below.
  @State private var direction: CGFloat = 0
  @State private var scrolled = Scrolled()
  @Namespace private var places

  var body: some View {
    let search = DeviceSearch(typed)
    let answer = lookUp.answer(to: search)
    let chosen = chosen
    let isAll = chosen == nil && !isAddress
    ZStack(alignment: .top) {
      if let chosen {
        if let (network, device) = status.device(chosen.key) {
          DeviceDetails(
            network: network, device: device, shortNameOwner: status.owner(ofShortName: device.name),
            shared: opened?.item == selection ? opened : selection.map { Shared(item: $0) }, opens: direction == 0,
            back: back
          )
          .id(chosen.key)
          .transition(
            direction == 0 && !reduceMotion
              ? .asymmetric(insertion: .identity, removal: Self.gone)
              : .page(y: direction * 16, isReduced: reduceMotion))
        } else {
          MissingDevice(status: status, device: chosen)
            .overlay(alignment: .topLeading) { BackButton(title: L10n.sidebarDevices, action: back).padding(20) }
        }
      } else if case .address(let network, let address) = selection,
        let destination = answer?.destinations.first(where: { $0.network == network && $0.address == address }),
        let network = status.networks.first(where: { $0.id == network })
      {
        DestinationDetails(
          destination: destination, network: network, domain: search.isAddress ? nil : search.text,
          others: answer?.destinations.filter { $0.network != network.id && $0.address == address } ?? [],
          networks: status.networks, back: back
        )
        .transition(.page(isReduced: reduceMotion))
      } else {
        AllDevices(
          status: status, search: search, answer: answer, scrolled: scrolled, typed: $typed, open: $open,
          returning: opened, show: show
        )
        .transition(.asymmetric(insertion: .identity, removal: Self.gone))
      }
    }
    .environment(\.places, places)
    .animated(Motion.long, value: isAll)
    .animated(Motion.short, value: chosen?.key)
    .background { if chosen != nil { neighbors } }
    .task(id: Question(search: search, networks: status.networks.filter { $0.state == .connected }.map(\.id))) {
      let clock = clock
      await lookUp.ask(search, of: store.daemon, clock: clock)
    }
    .onChange(of: chosen, initial: true) {
      last = chosen
      // It has another ID now, or it is not known at all.
      if case .device(let key) = selection, key != chosen?.key {
        navigator.page = .devices(chosen.map { .device($0.key) })
      }
    }
  }

  private var chosen: ChosenDevice? {
    guard case .device(let key) = selection else { return nil }
    return status.chosen(last?.key == key ? last! : ChosenDevice(key: key))
  }

  /// The arrow keys go to the device before and after this one.
  private var neighbors: some View {
    Group {
      Button { go(-1) } label: { EmptyView() }.keyboardShortcut(.upArrow, modifiers: [])
      Button { go(1) } label: { EmptyView() }.keyboardShortcut(.downArrow, modifiers: [])
    }
    .opacity(0)
    .accessibilityHidden(true)
  }

  private var isAddress: Bool { if case .address = selection { true } else { false } }

  /// What goes makes room at once.
  private static let gone = AnyTransition.opacity.animation(.easeOut(duration: 0.12))

  private func show(_ shared: Shared) {
    (opened, direction) = (shared, 0)
    navigator.page = .devices(shared.item)
  }

  private func go(_ offset: Int) {
    guard let item = DeviceListing(status).item(offset, after: selection), item != selection else { return }
    direction = CGFloat(offset)
    navigator.page = .devices(item)
  }

  private func back() {
    direction = 0
    navigator.page = .devices(nil)
  }

  /// What the daemon is asked. The answer may change when networks come and go.
  private struct Question: Equatable {
    let search: DeviceSearch
    let networks: [Network.ID]
  }
}

/// How far down the page with all devices is, for when the user comes back to
/// it. No view depends on it.
@MainActor
final class Scrolled {
  var offset: CGFloat = 0
}

extension AddressLookUp.Answer {
  var destinations: [Destination] {
    if case .destinations(let destinations) = self { destinations } else { [] }
  }
}

/// In place of the details while the device is away.
private struct MissingDevice: View {
  let status: DaemonStatus
  let device: ChosenDevice

  var body: some View {
    if let name = device.name {
      let network = device.key.network
      let isConnected = status.networks.contains { $0.id == network && $0.state == .connected }
      EmptyState(
        Text(verbatim: "\(name).\(network)"),
        message: Text(isConnected ? L10n.deviceGone(network: network) : L10n.deviceNotConnected(network: network))
      )
      .padding(.top, 66)
    }
  }
}
