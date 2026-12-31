import Foundation
import PolynetCommands
import PolynetModel
import SwiftUI

extension Text {
  /// Each text on its own line. Their arguments may come from anywhere.
  init(lines: [LocalizedStringResource]) {
    self.init(verbatim: lines.map { String(localized: $0) }.joined(separator: "\n"))
  }
}

extension ServiceFailure {
  /// What to tell the user: what went wrong, and what the service does now if
  /// that is not clear from it.
  func lines(of command: ServiceCommand) -> [LocalizedStringResource] {
    if command == .install, code == .notStarted, state == .notInstalled { return [L10n.installFailedNothing] }
    return reasonLines(of: command) + [stateText(of: command)].compactMap(\.self)
  }

  /// In the sidebar, for an update. The notice is only there as long as an old
  /// version answers.
  var updateNotice: [LocalizedStringResource] {
    switch code {
    case .busy, .refused, .programChanged, .otherDaemon, .interrupted: reasonLines(of: .update)
    default: [L10n.serviceUpdateFailedDetail]
    }
  }

  /// What to copy for a bug report.
  var report: String {
    if !detail.isEmpty { return detail }
    guard case .problems(let problems) = reason else { return String(describing: reason) }
    return problems.map(\.summary).joined(separator: "\n")
  }

  /// The reasons that this app knows.
  private enum Code: String {
    case needsRoot = "needs_root"
    case userNotFound = "user_not_found"
    case busy = "service_busy"
    case notInstalled = "service_not_installed"
    case otherDaemon = "other_daemon"
    case refused = "service_refused"
    case notStarted = "service_start_failed"
    case failed = "service_failed"
    case operatorNotAdded = "operator_not_added"
    case dataNotDeleted = "data_not_deleted"
    case programChanged, noResult, interrupted
  }

  private var problem: Problem? {
    if case .problems(let problems) = reason { problems.first } else { nil }
  }

  /// Nil for a code that this version of the app does not know, or one of the
  /// configuration file's.
  private var code: Code? {
    switch reason {
    case .problems: problem.flatMap { Code(rawValue: $0.code) }
    case .programChanged: .programChanged
    case .noResult: .noResult
    case .interrupted: .interrupted
    }
  }

  private func reasonLines(of command: ServiceCommand) -> [LocalizedStringResource] {
    switch code {
    case .refused: [L10n.problemServiceRefused, L10n.problemServiceRefusedAdvice]
    case .programChanged: [L10n.problemAppChanged, L10n.problemAppChangedAdvice]
    default: [reasonText(of: command)]
    }
  }

  private func reasonText(of command: ServiceCommand) -> LocalizedStringResource {
    let user = problem?.params["user"] ?? ""
    return switch code {
    case .needsRoot: L10n.problemNeedsRoot
    case .userNotFound: L10n.problemUserNotFound(user: user)
    case .busy: L10n.problemServiceBusy
    case .notInstalled: L10n.problemServiceNotInstalled
    case .otherDaemon: L10n.problemOtherDaemon
    case .notStarted: command == .update ? L10n.problemNewVersionNotStarted : L10n.problemServiceNotStarted
    case .failed: command.failedText
    case .operatorNotAdded: L10n.problemOperatorNotAdded(user: user)
    case .dataNotDeleted: L10n.problemDataNotDeleted(path: problem?.params["path"] ?? "")
    case .noResult: L10n.problemNoResult
    case .interrupted: L10n.problemUpdateInterrupted
    case .refused, .programChanged, nil: problem?.text ?? command.failedText
    }
  }

  private func stateText(of command: ServiceCommand) -> LocalizedStringResource? {
    switch code {
    // Nothing has changed, or the text says how it is.
    case .programChanged, .busy, .notInstalled, .operatorNotAdded, .otherDaemon: return nil
    default: break
    }
    switch (state, command) {
    case (.unknown, _): return L10n.stateUnknown
    case (.notInstalled, .install): return L10n.stateNothingInstalled
    case (.notInstalled, _): return L10n.stateNotInstalled
    // The title says so already.
    case (.stopped, .start), (.failing, .start): return nil
    case (.stopped, _): return L10n.stateStopped
    case (.failing, _): return L10n.stateFailing
    case (.running, .update): return L10n.statePreviousRuns
    case (.running, _): return L10n.stateRunning
    }
  }
}

extension ServiceCommand {
  fileprivate var failedText: LocalizedStringResource {
    switch self {
    case .install: L10n.problemInstallFailed
    case .update: L10n.problemUpdateFailed
    case .start: L10n.problemServiceStartFailed
    case .uninstall: L10n.problemUninstallFailed
    }
  }
}

extension [Problem] {
  /// The networks that still have this Mac in their lists, in one text. Nil if
  /// there are none.
  var devicesNotRemoved: LocalizedStringResource? {
    let found = filter { $0.code == "device_not_removed" }
    if found.isEmpty { return nil }
    let networks = found.compactMap { $0.params["network"] }
    return networks.isEmpty
      ? L10n.problemDeviceNotRemovedUnknown : L10n.problemDeviceNotRemoved(networks: networks.formatted())
  }

  /// The one about the command for the terminal.
  var commandNotCreated: Problem? { first { $0.code == "command_not_created" } }

  /// What to say when the service is gone.
  func uninstalledLines(deletedData: Bool, failure: ServiceFailure?) -> [LocalizedStringResource] {
    var lines: [LocalizedStringResource]
    if case .problems(let problems) = failure?.reason, problems.contains(where: { $0.code == "data_not_deleted" }) {
      lines = problems.map { L10n.problemDataNotDeleted(path: $0.params["path"] ?? "") }
    } else if let failure {
      lines = failure.lines(of: .uninstall(deletesData: true)) + [L10n.uninstalledDataKept]
    } else {
      lines = [deletedData ? L10n.uninstalledDataDeleted : L10n.uninstalledDataKept]
    }
    if let devicesNotRemoved { lines.append(devicesNotRemoved) }
    return lines + [L10n.uninstalledTrash]
  }

  /// What is wrong with the configuration file, as far as there is room, and what
  /// happens when it is fixed.
  var misconfiguredLines: [LocalizedStringResource] {
    let most = 3
    let more = count > most ? [L10n.serviceMisconfiguredMore(count: count - most)] : []
    return prefix(most).map(\.text) + more + [L10n.serviceMisconfiguredAdvice]
  }

  /// All the mistakes in the configuration file, to copy. The reason says more than
  /// the text.
  var report: String {
    map { "\(String(localized: $0.text)) (\($0.params["reason"] ?? $0.code))" }.joined(separator: "\n")
  }
}

extension Problem {
  /// For a bug report.
  fileprivate var summary: String {
    ([code] + params.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }).joined(separator: " ")
  }
}
