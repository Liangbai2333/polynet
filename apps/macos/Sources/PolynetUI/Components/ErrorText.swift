import PolynetModel
import SwiftUI

extension Text {
  /// A text whose arguments may come from anywhere. Text(_:) reads them as
  /// Markdown, so an address would become a link.
  init(plain text: LocalizedStringResource) { self.init(verbatim: String(localized: text)) }
}

extension DaemonError {
  /// What to tell the user.
  var text: LocalizedStringResource {
    switch self {
    case .unreachable: L10n.errorUnreachable
    case .notAllowed: L10n.errorNotAllowed
    case .outdated: L10n.errorOutdated
    case .refused(let problems), .misconfigured(let problems): problems.first?.text ?? L10n.errorUnknown(detail: "")
    case .failed(let detail): L10n.errorUnknown(detail: detail)
    }
  }

  /// What to say when a name could not be looked up. It helps to know that its
  /// network is not connected. Anything else can be over in a moment.
  var lookUpText: LocalizedStringResource {
    guard case .refused(let problems) = self, let problem = problems.first,
      ["network_paused", "network_not_connected"].contains(problem.code)
    else { return L10n.searchFailedMessage }
    return problem.text
  }

  /// What the control server or a library says about it, in English, if text
  /// does not have it.
  var detail: String? {
    guard case .refused(let problems) = self, let problem = problems.first, problem.code == "login_failed",
      let detail = problem.params["detail"], !detail.isEmpty
    else { return nil }
    return detail
  }
}

extension Problem {
  /// What to tell the user, for the codes that a request can fail with
  /// (internal/problem). One that this version of the app does not know is shown
  /// as it is.
  var text: LocalizedStringResource {
    let network = params["network"] ?? ""
    return switch code {
    case "permission_denied": L10n.errorNotAllowed
    case "network_not_found": L10n.problemNetworkNotFound(network: network)
    case Self.networkExists: L10n.problemNetworkExists(network: network)
    case "network_paused": L10n.problemNetworkPaused(network: network)
    case "network_not_connected": L10n.problemNetworkNotConnected(network: network)
    case "network_start_failed": L10n.problemStartFailed(network: network, detail: params["detail"] ?? "")
    case "login_failed": L10n.problemLoginFailed
    case "login_not_supported": L10n.problemLoginNotSupported(network: network)
    case Self.invalidConfig: invalidText
    default: unknownText
    }
  }

  /// A mistake in the configuration file that the user did not make in a form,
  /// but by editing the file.
  private var invalidText: LocalizedStringResource {
    let field = params["field"] ?? ""
    return switch params["reason"] {
    case "syntax": L10n.problemConfigSyntax(detail: params["detail"] ?? "")
    case "missing": L10n.problemConfigMissing(field: field)
    case "unknown_field": L10n.problemConfigUnknownField(field: field)
    case "wrong_type", "invalid": L10n.problemConfigInvalid(field: field)
    case "duplicate": L10n.problemConfigDuplicate(field: field)
    case "reserved_name", "has_server": L10n.problemConfigName(field: field)
    case "kind_count", "other_kind": L10n.problemConfigKind(field: field)
    default: unknownText
    }
  }

  /// The code and its parameters.
  var unknownText: LocalizedStringResource {
    L10n.errorUnknown(
      detail: ([code] + params.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }).joined(separator: " "))
  }
}
