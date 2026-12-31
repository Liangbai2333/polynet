import PolynetModel

/// What the window and the panel show, before any choice of the user.
enum Shown: Equatable {
  /// For the moment until the first answer of the daemon.
  case nothing
  /// The networks as the daemon says they are. While it is being updated, what
  /// it said last.
  case networks(DaemonStatus, isUpdating: Bool)
  /// There is no network, and perhaps no service either.
  case welcome
  case service(ServiceState)

  /// Before is what the daemon said when the command of the activity began.
  init(
    _ connection: AppStore.Connection, before: DaemonStatus? = nil, isInstalled: Bool, isTurnedOff: Bool = false,
    activity: Service.Activity
  ) {
    let stopped = Shown.service(isTurnedOff ? .turnedOff : .stopped)
    switch activity {
    // Whatever the daemon says: it can run already and not know yet that this
    // account may use it.
    case .running(.install):
      self = .service(.installing)
      return
    // The store takes a moment to notice.
    case .uninstalled(let deletedData, let warnings, let failure) where !isInstalled:
      self = .service(.uninstalled(deletedData: deletedData, warnings: warnings, failure: failure))
      return
    default: break
    }
    switch (connection, activity) {
    case (.connecting, _):
      self = .nothing
    case (.connected(let status), _):
      self = status.networks.isEmpty ? .welcome : .networks(status, isUpdating: activity == .running(.update))
    case (.lost, .running(.start)):
      self = .service(.starting)
    case (.lost, .running(.update)):
      if let before, !before.networks.isEmpty {
        self = .networks(before, isUpdating: true)
      } else {
        self = .service(.updating)
      }
    // Nothing changes under the sheet that says that it is being removed.
    case (.lost(.unreachable), .running(.uninstall)):
      if let before {
        self = before.networks.isEmpty ? .welcome : .networks(before, isUpdating: false)
      } else {
        self = stopped
      }
    case (.lost, .failed(.install, let failure)):
      self = .service(.installFailed(failure))
    case (.lost(.outdated), .failed(.update, let failure)):
      self = .service(.updateFailed(failure))
    // Unless it ran after the command and somebody has stopped it since then.
    case (.lost(.unreachable), .failed(.update, let failure)) where failure.state != .running:
      self = .service(.updateFailed(failure))
    case (.lost(.unreachable), .failed(.start, let failure)) where isInstalled:
      self = .service(.startFailed(failure))
    case (.lost(let error), _):
      switch error {
      case .unreachable: self = isInstalled ? stopped : .welcome
      case .notAllowed: self = .service(.notAllowed)
      case .outdated: self = .service(.outdated)
      case .misconfigured(let problems): self = .service(.misconfigured(problems))
      case .refused, .failed: self = .service(.failed(error))
      }
    }
  }

  @MainActor
  init(_ store: AppStore, _ service: Service) {
    self.init(
      store.connection, before: service.statusBefore, isInstalled: service.isInstalled,
      isTurnedOff: service.isTurnedOff, activity: service.activity)
  }

  /// The same as long as the window only changes in some places.
  var kind: Int {
    switch self {
    case .nothing: 0
    case .networks: 1
    case .welcome: 2
    case .service: 3
    }
  }

  /// Whether the window itself says that there is a later version of the app. The
  /// sidebar does it otherwise. Somebody who installs or has just uninstalled the
  /// service has other things to do.
  var hasUpdateNotice: Bool {
    switch self {
    case .nothing, .networks: false
    case .welcome, .service: !hidesSheets
    }
  }

  /// The whole window is about the service, so a sheet has to wait. The form to
  /// join the first network goes on when the service is there.
  var hidesSheets: Bool {
    switch self {
    case .service(.installing), .service(.installFailed), .service(.uninstalled): true
    default: false
    }
  }
}

/// Why there are no networks to show, if it is because of the background
/// service.
enum ServiceState: Equatable {
  case installing
  case installFailed(ServiceFailure)
  case stopped, starting
  /// It does not run because somebody has turned it off in System Settings.
  case turnedOff
  case startFailed(ServiceFailure)
  /// This account may not use the daemon.
  case notAllowed
  /// The daemon is too old for this app.
  case outdated
  /// The daemon waits until its configuration file is fixed.
  case misconfigured([Problem])
  case updating
  case updateFailed(ServiceFailure)
  /// The user removed it.
  case uninstalled(deletedData: Bool, warnings: [Problem], failure: ServiceFailure?)
  /// Something that should not happen.
  case failed(DaemonError)
}

/// What the sidebar says about the service.
enum ServiceNotice: Equatable {
  /// With why it did not work the last time, if that was before the app was
  /// opened.
  case available(after: ServiceFailure?)
  case updating
  case failed(ServiceFailure)
  /// It runs, but not after the next start of the Mac. Less urgent than anything
  /// else.
  case turnedOff

  init?(
    hasUpdate: Bool, activity: Service.Activity, lastFailure: ServiceFailure? = nil, isTurnedOff: Bool = false
  ) {
    switch activity {
    case .running(.update): self = .updating
    case .failed(.update, let failure) where hasUpdate: self = .failed(failure)
    default:
      if hasUpdate {
        self = .available(after: lastFailure)
      } else if isTurnedOff {
        self = .turnedOff
      } else {
        return nil
      }
    }
  }

  @MainActor
  init?(_ service: Service) {
    self.init(
      hasUpdate: service.hasUpdate, activity: service.activity, lastFailure: service.lastUpdateFailure,
      isTurnedOff: service.isTurnedOff)
  }
}

/// What is at the bottom of the sidebar. The service comes first: without it
/// there are no networks. That it does not start with the Mac can wait.
enum Notice: Equatable {
  case service(ServiceNotice)
  case app(AppUpdate.Notice)

  @MainActor
  init?(_ service: Service, _ update: AppUpdate?) {
    let notice = ServiceNotice(service)
    if let notice, notice != .turnedOff {
      self = .service(notice)
    } else if let notice = update?.notice {
      self = .app(notice)
    } else if let notice {
      self = .service(notice)
    } else {
      return nil
    }
  }
}

extension DaemonStatus {
  /// The networks as lists show them while the daemon is being updated or this
  /// Mac is offline, and at any other time.
  func reconnecting(_ isUpdating: Bool) -> DaemonStatus {
    var status = self
    status.networks = networks.map { $0.reconnecting(isUpdating || isOffline) }
    return status
  }
}
