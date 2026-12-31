import Foundation
import PolynetCommands
import PolynetFixtures
import Testing

@testable import PolynetModel
@testable import PolynetUI

@Suite struct ShownTests {
  private static let status = Fixtures.status()

  private func shown(
    _ connection: AppStore.Connection, before: DaemonStatus? = nil, isInstalled: Bool = true,
    isTurnedOff: Bool = false, activity: Service.Activity = .idle
  ) -> Shown {
    Shown(connection, before: before, isInstalled: isInstalled, isTurnedOff: isTurnedOff, activity: activity)
  }

  @Test func theNetworksIfThereAreAny() {
    #expect(shown(.connecting) == .nothing)
    #expect(shown(.connected(Self.status)) == .networks(Self.status, isUpdating: false))
    #expect(shown(.connected(Fixtures.status([]))) == .welcome)
  }

  @Test(arguments: [
    (DaemonError.unreachable, true, Shown.service(.stopped)), (.unreachable, false, .welcome),
    (.notAllowed, true, .service(.notAllowed)), (.outdated, true, .service(.outdated)),
    (.failed("broken"), true, .service(.failed(.failed("broken")))),
    (.misconfigured(Fixtures.mistakes), true, .service(.misconfigured(Fixtures.mistakes))),
    // Something answers although the service is not installed.
    (.notAllowed, false, .service(.notAllowed)), (.outdated, false, .service(.outdated)),
  ])
  func whyThereAreNone(_ error: DaemonError, _ isInstalled: Bool, _ result: Shown) {
    // Networks that are not up to date are not shown.
    #expect(shown(.lost(error), before: Self.status, isInstalled: isInstalled) == result)
  }

  @Test func whileTheServiceStarts() {
    #expect(shown(.lost(.unreachable), activity: .running(.start)) == .service(.starting))
    #expect(shown(.connected(Self.status), activity: .running(.start)) == .networks(Self.status, isUpdating: false))
  }

  @Test func turnedOffInSystemSettings() {
    let failure = Fixtures.startFailed(.failing)
    #expect(shown(.lost(.unreachable), isTurnedOff: true) == .service(.turnedOff))
    #expect(shown(.lost(.unreachable), isTurnedOff: true, activity: .running(.uninstall(deletesData: false))) == .service(.turnedOff))
    // The sidebar says it while the service runs.
    #expect(shown(.connected(Self.status), isTurnedOff: true) == .networks(Self.status, isUpdating: false))
    // What else is wrong, or going on, comes first.
    #expect(shown(.lost(.unreachable), isInstalled: false, isTurnedOff: true) == .welcome)
    #expect(shown(.lost(.notAllowed), isTurnedOff: true) == .service(.notAllowed))
    #expect(shown(.lost(.unreachable), isTurnedOff: true, activity: .running(.start)) == .service(.starting))
    #expect(shown(.lost(.unreachable), isTurnedOff: true, activity: .failed(.start, failure)) == .service(.startFailed(failure)))
  }

  @Test func theNetworksStayDuringAnUpdate() {
    let networks = Shown.networks(Self.status, isUpdating: true)
    #expect(shown(.connected(Self.status), activity: .running(.update)) == networks)
    #expect(shown(.lost(.unreachable), before: Self.status, activity: .running(.update)) == networks)
    // The daemon was too old to say anything, or there were no networks.
    #expect(shown(.lost(.outdated), activity: .running(.update)) == .service(.updating))
    #expect(shown(.lost(.unreachable), before: Fixtures.status([]), activity: .running(.update)) == .service(.updating))
  }

  @Test func nothingIsConnectedInListsWhileOfflineOrUpdating() {
    var status = Fixtures.status([Fixtures.home, Fixtures.Other.corpServersLost, Fixtures.Other.labPaused])
    #expect(status.reconnecting(false) == status)
    #expect(status.reconnecting(true).networks.map(\.condition) == [.connecting, .connecting, .paused])
    status.isOffline = true
    #expect(status.reconnecting(false).networks.map(\.condition) == [.connecting, .connecting, .paused])
  }

  @Test func afterAnUpdateThatFailed() {
    let failure = Fixtures.startFailed(.running)
    let failed = Service.Activity.failed(.update, failure)
    // The daemon from before runs again, and the sidebar says what happened.
    #expect(shown(.connected(Self.status), activity: failed) == .networks(Self.status, isUpdating: false))
    #expect(shown(.lost(.outdated), activity: failed) == .service(.updateFailed(failure)))
    // Somebody stopped it after that.
    #expect(shown(.lost(.unreachable), before: Self.status, activity: failed) == .service(.stopped))
    for state in [ServiceFailure.State.unknown, .notInstalled, .stopped, .failing] {
      let failure = Fixtures.startFailed(state)
      #expect(shown(.lost(.unreachable), activity: .failed(.update, failure)) == .service(.updateFailed(failure)))
    }
  }

  @Test(arguments: [
    AppStore.Connection.connecting, .lost(.unreachable), .lost(.notAllowed), .lost(.failed("x")),
    .connected(Fixtures.status([])), .connected(Fixtures.status()),
  ])
  func theInstallationWhateverTheDaemonSays(_ connection: AppStore.Connection) {
    for isInstalled in [false, true] {
      #expect(shown(connection, isInstalled: isInstalled, activity: .running(.install)) == .service(.installing))
    }
    let removed = Service.Activity.uninstalled(deletedData: true, warnings: [], failure: nil)
    let page = Shown.service(.uninstalled(deletedData: true, warnings: [], failure: nil))
    #expect(shown(connection, isInstalled: false, activity: removed) == page)
    // Somebody has installed it again.
    #expect(shown(connection, isInstalled: true, activity: removed) != page)
  }

  @Test func afterAnInstallationOrAStartThatFailed() {
    let failure = Fixtures.startFailed(.notInstalled)
    let page = Shown.service(.installFailed(failure))
    #expect(shown(.lost(.unreachable), isInstalled: false, activity: .failed(.install, failure)) == page)
    #expect(shown(.lost(.notAllowed), activity: .failed(.install, failure)) == page)
    // It works after all.
    #expect(shown(.connected(Fixtures.status([])), activity: .failed(.install, failure)) == .welcome)

    let start = Service.Activity.failed(.start, failure)
    #expect(shown(.lost(.unreachable), activity: start) == .service(.startFailed(failure)))
    #expect(shown(.connected(Self.status), activity: start) == .networks(Self.status, isUpdating: false))
    #expect(shown(.lost(.unreachable), isInstalled: false, activity: start) == .welcome)
    // It did start, and waits.
    let mistakes = Fixtures.mistakes
    #expect(shown(.lost(.misconfigured(mistakes)), activity: start) == .service(.misconfigured(mistakes)))
  }

  @Test func nothingChangesUnderTheSheetDuringUninstalling() {
    let command = Service.Activity.running(.uninstall(deletesData: true))
    let networks = Shown.networks(Self.status, isUpdating: false)
    #expect(shown(.connected(Self.status), before: Self.status, activity: command) == networks)
    #expect(shown(.lost(.unreachable), before: Self.status, activity: command) == networks)
    #expect(shown(.lost(.unreachable), before: Self.status, isInstalled: false, activity: command) == networks)
    #expect(shown(.lost(.unreachable), activity: command) == .service(.stopped))
    #expect(shown(.lost(.unreachable), before: Fixtures.status([]), activity: command) == .welcome)
  }

  @Test func whichPagesHaveNoSheets() {
    let failure = Fixtures.startFailed(.notInstalled)
    let removed = ServiceState.uninstalled(deletedData: true, warnings: [], failure: nil)
    for state in [ServiceState.installing, .installFailed(failure), removed] {
      #expect(Shown.service(state).hidesSheets)
    }
    for state in [ServiceState.stopped, .starting, .notAllowed, .outdated, .updateFailed(failure)] {
      #expect(!Shown.service(state).hidesSheets)
    }
    #expect(!Shown.welcome.hidesSheets)
    #expect(!Shown.networks(Self.status, isUpdating: true).hidesSheets)
  }

  @Test func noticesInTheSidebar() {
    #expect(ServiceNotice(hasUpdate: false, activity: .idle) == nil)
    #expect(ServiceNotice(hasUpdate: true, activity: .idle) == .available(after: nil))
    #expect(ServiceNotice(hasUpdate: true, activity: .running(.update)) == .updating)
    let failure = Fixtures.startFailed(.running)
    #expect(ServiceNotice(hasUpdate: true, activity: .failed(.update, failure)) == .failed(failure))
    // Somebody updated it with the command line since then.
    #expect(ServiceNotice(hasUpdate: false, activity: .failed(.update, failure)) == nil)
    #expect(ServiceNotice(hasUpdate: true, activity: .failed(.uninstall(deletesData: true), failure)) == .available(after: nil))
    // From before the app was opened. It says no more than that while there is
    // something else to say.
    #expect(ServiceNotice(hasUpdate: true, activity: .idle, lastFailure: failure) == .available(after: failure))
    #expect(ServiceNotice(hasUpdate: true, activity: .running(.update), lastFailure: failure) == .updating)
    #expect(ServiceNotice(hasUpdate: false, activity: .idle, lastFailure: failure) == nil)
    // Only if there is nothing else to say.
    #expect(ServiceNotice(hasUpdate: false, activity: .idle, isTurnedOff: true) == .turnedOff)
    #expect(ServiceNotice(hasUpdate: true, activity: .idle, isTurnedOff: true) == .available(after: nil))
    #expect(ServiceNotice(hasUpdate: true, activity: .running(.update), isTurnedOff: true) == .updating)
    #expect(ServiceNotice(hasUpdate: true, activity: .failed(.update, failure), isTurnedOff: true) == .failed(failure))
  }
}

@MainActor
@Suite struct ServiceTests {
  private func service(
    _ connection: AppStore.Connection = .connected(Fixtures.status()), next: DaemonStatus = Fixtures.status(),
    outcome: ServiceOutcome = .done(warnings: []), bundledVersion: String = "v0.2.0"
  ) -> (service: Service, store: AppStore) {
    let store = AppStore(daemon: FakeDaemon(status: next), connection: connection)
    var pace = Service.Pace()
    pace.start = .seconds(2)
    return (
      Service(
        store: store, manager: FakeServiceManager(outcome: outcome), bundledVersion: bundledVersion, pace: pace), store
    )
  }

  @Test(arguments: [
    ("v0.1.9", "v0.2.0", true), ("v0.9.0", "v0.10.0", true), ("v0.9.9", "v1.0.0", true),
    ("v0.2.0", "v0.2.0", false), ("v0.2.1", "v0.2.0", false), ("v1.0.0", "v0.9.9", false),
    // Builds of commits, before the first release and after one.
    ("v0.0.0-20261227113621-aabd7da8dc3d+dirty", "v0.0.0-20261227214251-10b767f27d8a", true),
    ("v0.0.0-20261227214251-10b767f27d8a", "v0.0.0-20261227113621-aabd7da8dc3d", false),
    ("v0.0.0-20261227113621-aabd7da8dc3d", "v0.0.0-20261227113621-aabd7da8dc3d+dirty", false),
    ("v0.1.1-0.20261227113621-aabd7da8dc3d", "v0.1.1-0.20261227214251-10b767f27d8a", true),
    ("v0.0.0-20261227214251-10b767f27d8a", "v0.1.0", true), ("v0.1.0", "v0.0.0-20261227214251-10b767f27d8a", false),
    ("v0.1.0", "v0.1.1-0.20261227214251-10b767f27d8a", true), ("v0.1.1-0.20261227214251-10b767f27d8a", "v0.1.1", true),
    ("v0.1.1", "v0.1.1-0.20261227214251-10b767f27d8a", false),
    // Before a release.
    ("v0.2.0-rc.1", "v0.2.0", true), ("v0.2.0", "v0.2.0-rc.1", false), ("v0.2.0-rc.9", "v0.2.0-rc.10", true),
    ("v0.2.0-rc", "v0.2.0-rc.1", true), ("v0.2.0-1", "v0.2.0-beta", true), ("v0.2.0-beta", "v0.2.0-1", false),
    ("v0.2.0-rc.1", "v0.2.0-rc.1", false),
    // Not versions.
    ("", "v0.2.0", false), ("dev", "v0.2.0", false), ("a1b2c3d", "v0.2.0", false), ("0.1.0", "v0.2.0", false),
    ("v0.1", "v0.2.0", false), ("v0.1.0-", "v0.2.0", false), ("v0.1.0", "v", false),
  ])
  func olderThanTheApp(_ running: String, _ bundled: String, _ hasUpdate: Bool) {
    var status = Fixtures.status()
    status.version = running
    #expect(service(.connected(status), bundledVersion: bundled).service.hasUpdate == hasUpdate)
  }

  /// Otherwise the app would say for a moment that the service does not run.
  @Test func startingUntilTheDaemonAnswers() async throws {
    let (service, store) = service(.lost(.unreachable))
    let start = Task { await service.start() }
    try await Task.sleep(for: .milliseconds(150))
    #expect(service.activity == .running(.start))
    let run = Task { await store.run() }
    defer { run.cancel() }
    await start.value
    #expect(service.activity == .idle)
    #expect(store.status != nil)
  }

  @Test func updatingUntilTheNewDaemonAnswers() async throws {
    var next = Fixtures.status()
    next.startedAt += 60
    let (service, store) = service(next: next)
    let update = Task { await service.update() }
    try await Task.sleep(for: .milliseconds(150))
    // The store still has what the old daemon said.
    #expect(store.status != nil)
    #expect(service.activity == .running(.update))
    let run = Task { await store.run() }
    defer { run.cancel() }
    await update.value
    #expect(service.activity == .idle)
    #expect(store.status == next)
  }

  @Test func failures() async {
    let failure = Fixtures.startFailed(.stopped)
    let (service, _) = service(.lost(.unreachable), outcome: .failed(failure))
    await service.start()
    #expect(service.activity == .failed(.start, failure))
    await service.update()
    #expect(service.activity == .failed(.update, failure))
    service.dismissFailure()
    #expect(service.activity == .idle)
  }

  @Test func noPasswordIsNoFailure() async {
    let (service, _) = service(.lost(.unreachable), outcome: .cancelled)
    await service.start()
    #expect(service.activity == .idle)
    await service.update()
    #expect(service.activity == .idle)
  }
}

@Suite struct ServiceTextTests {
  private static let commands: [ServiceCommand] = [.install, .update, .start, .uninstall(deletesData: true)]
  private static let states: [ServiceFailure.State] = [.unknown, .notInstalled, .stopped, .running, .failing]

  private func failure(
    _ code: String, _ state: ServiceFailure.State, _ params: [String: String] = [:]
  ) -> ServiceFailure {
    ServiceFailure(.problems([Problem(code: code, params: params)]), detail: "", state: state)
  }

  @Test(arguments: [
    ("needs_root", L10n.problemNeedsRoot), ("user_not_found", L10n.problemUserNotFound(user: "sam")),
    ("service_busy", L10n.problemServiceBusy), ("service_not_installed", L10n.problemServiceNotInstalled),
    ("other_daemon", L10n.problemOtherDaemon),
    ("service_start_failed", L10n.problemServiceNotStarted), ("service_failed", L10n.problemServiceStartFailed),
    ("operator_not_added", L10n.problemOperatorNotAdded(user: "sam")),
    ("data_not_deleted", L10n.problemDataNotDeleted(path: "/x")),
    // Of the configuration file, and one that this app does not know.
    ("invalid_config", L10n.problemConfigMissing(field: "networks")),
    ("too_blue", L10n.errorUnknown(detail: "too_blue field=networks path=/x reason=missing user=sam")),
  ])
  func everyCode(_ code: String, _ text: LocalizedStringResource) {
    let params = ["user": "sam", "path": "/x", "field": "networks", "reason": "missing"]
    #expect(failure(code, .stopped, params).lines(of: .start) == [text])
  }

  @Test func whatEachCommandDid() {
    let texts = Self.commands.map { failure("service_failed", .stopped).lines(of: $0)[0] }
    #expect(
      texts == [
        L10n.problemInstallFailed, L10n.problemUpdateFailed, L10n.problemServiceStartFailed,
        L10n.problemUninstallFailed,
      ])
    #expect(
      ServiceFailure(.programChanged, detail: "").lines(of: .install)
        == [L10n.problemAppChanged, L10n.problemAppChangedAdvice])
    #expect(
      failure("service_refused", .stopped).lines(of: .start)
        == [L10n.problemServiceRefused, L10n.problemServiceRefusedAdvice])
    #expect(
      ServiceFailure(.noResult, detail: "").lines(of: .install) == [L10n.problemNoResult, L10n.stateUnknown])
  }

  /// "Nothing was installed" only if that is so.
  @Test(arguments: Self.states)
  func afterAnInstallation(_ state: ServiceFailure.State) {
    let lines = failure("service_start_failed", state).lines(of: .install)
    let failed = L10n.problemServiceNotStarted
    let expected: [LocalizedStringResource] =
      switch state {
      case .unknown: [failed, L10n.stateUnknown]
      case .notInstalled: [L10n.installFailedNothing]
      case .stopped: [failed, L10n.stateStopped]
      case .running: [failed, L10n.stateRunning]
      case .failing: [failed, L10n.stateFailing]
      }
    #expect(lines == expected)
    let refused = failure("service_refused", state).lines(of: .install)
    #expect(refused.contains(L10n.stateNothingInstalled) == (state == .notInstalled))
    // It says already that the service is installed.
    #expect(
      failure("operator_not_added", state, ["user": "sam"]).lines(of: .install)
        == [L10n.problemOperatorNotAdded(user: "sam")])
  }

  /// "The previous version is still running" only if that is so.
  @Test(arguments: Self.states)
  func afterAnUpdate(_ state: ServiceFailure.State) {
    let expected: LocalizedStringResource =
      switch state {
      case .unknown: L10n.stateUnknown
      case .notInstalled: L10n.stateNotInstalled
      case .stopped: L10n.stateStopped
      case .running: L10n.statePreviousRuns
      case .failing: L10n.stateFailing
      }
    let lines = failure("service_start_failed", state, ["version": "v0.3.0"]).lines(of: .update)
    #expect(lines == [L10n.problemNewVersionNotStarted, expected])
  }

  @Test func anUpdateThatWasInterrupted() {
    let failure = ServiceFailure(FailedUpdate(version: "v0.3.0", problems: [], detail: ""))
    #expect(failure.lines(of: .update) == [L10n.problemUpdateInterrupted, L10n.statePreviousRuns])
    #expect(failure.report == "interrupted")
  }

  @Test func whatTheSidebarSaysAfterAnUpdate() {
    #expect(failure("service_start_failed", .running).updateNotice == [L10n.serviceUpdateFailedDetail])
    #expect(
      failure("service_refused", .running).updateNotice
        == [L10n.problemServiceRefused, L10n.problemServiceRefusedAdvice])
    #expect(ServiceFailure(.programChanged, detail: "").updateNotice.first == L10n.problemAppChanged)
    #expect(ServiceFailure(.interrupted, detail: "").updateNotice == [L10n.problemUpdateInterrupted])
  }

  @Test func afterUninstalling() {
    let none: [Problem] = []
    #expect(
      none.uninstalledLines(deletedData: false, failure: nil) == [L10n.uninstalledDataKept, L10n.uninstalledTrash])
    #expect(
      none.uninstalledLines(deletedData: true, failure: nil) == [L10n.uninstalledDataDeleted, L10n.uninstalledTrash])
    let left = ServiceFailure(
      .problems(["/a", "/b"].map { Problem(code: "data_not_deleted", params: ["path": $0]) }), detail: "",
      state: .notInstalled)
    #expect(
      none.uninstalledLines(deletedData: false, failure: left)
        == [L10n.problemDataNotDeleted(path: "/a"), L10n.problemDataNotDeleted(path: "/b"), L10n.uninstalledTrash])
    #expect(
      none.uninstalledLines(deletedData: false, failure: failure("other_daemon", .notInstalled))
        == [L10n.problemOtherDaemon, L10n.uninstalledDataKept, L10n.uninstalledTrash])
  }

  @Test func devicesThatAreStillInATailnet() {
    let devices = ["home", "corp"].map { Problem(code: "device_not_removed", params: ["network": $0]) }
    let names = ["home", "corp"].formatted()
    #expect(devices.devicesNotRemoved == L10n.problemDeviceNotRemoved(networks: names))
    #expect(
      devices.uninstalledLines(deletedData: true, failure: nil)
        == [L10n.uninstalledDataDeleted, L10n.problemDeviceNotRemoved(networks: names), L10n.uninstalledTrash])
    #expect([Problem(code: "device_not_removed")].devicesNotRemoved == L10n.problemDeviceNotRemovedUnknown)
    #expect([Problem(code: "command_not_created")].devicesNotRemoved == nil)
  }

  @Test func whatIsWrongWithTheConfigurationFile() {
    let mistakes = Fixtures.mistakes
    let first = [
      L10n.problemConfigName(field: "networks[0].name"),
      L10n.problemConfigInvalid(field: "networks[1].easytier.ipv4"),
      L10n.problemConfigUnknownField(field: "networks[1].easytier.peer"),
    ]
    let last = [L10n.serviceMisconfiguredAdvice]
    #expect(Array(mistakes.prefix(1)).misconfiguredLines == first.prefix(1) + last)
    #expect(Array(mistakes.prefix(3)).misconfiguredLines == first + last)
    #expect(mistakes.misconfiguredLines == first + [L10n.serviceMisconfiguredMore(count: 2)] + last)
    // All of them can be copied.
    let copied = mistakes.report.split(separator: "\n")
    #expect(copied.count == mistakes.count)
    for (line, mistake) in zip(copied, mistakes) {
      #expect(line.contains(mistake.params["field"]!) && line.hasSuffix("(\(mistake.params["reason"]!))"))
    }
  }

  @Test func whatIsCopied() {
    #expect(Fixtures.startFailed(.running).report.hasPrefix("the service did not start"))
    #expect(failure("service_failed", .running, ["detail": "x"]).report == "service_failed detail=x")
    #expect(ServiceFailure(.noResult, detail: "").report == "noResult")
  }
}
