import PolynetModel
import SwiftProtobuf

extension ServiceOutcome {
  /// Reads what a RootCommand printed. AppleScript ends lines with a carriage
  /// return.
  public init(output: String) {
    let lines = output.split(whereSeparator: \.isNewline)
    switch lines.last {
    case "changed", "missing":
      self = .failed(ServiceFailure(.programChanged, detail: "The polynet in the app is \(lines.last!)."))
      return
    default: break
    }
    guard lines.last?.hasPrefix("exit ") == true,
      let result = try? Polynet_V1_ServiceResult(
        jsonString: lines.dropLast().joined(separator: "\n"), options: .lenient),
      result.ok == (lines.last == "exit 0"), result.ok || !result.problems.isEmpty
    else {
      // Not too much of it, whatever it is.
      let start = output.prefix(2000).debugDescription
      self = .failed(ServiceFailure(.noResult, detail: "polynet has no result: \(start)"))
      return
    }
    let warnings = result.warnings.map(Problem.init)
    if result.ok {
      self = .done(warnings: warnings)
    } else {
      self = .failed(
        ServiceFailure(
          .problems(result.problems.map(Problem.init)), warnings: warnings, detail: result.detail,
          state: ServiceFailure.State(result.service)))
    }
  }
}

extension JSONDecodingOptions {
  /// Another version of polynet may say more.
  fileprivate static var lenient: JSONDecodingOptions {
    var options = JSONDecodingOptions()
    options.ignoreUnknownFields = true
    return options
  }
}

extension ServiceFailure.State {
  init(_ message: Polynet_V1_ServiceState) {
    switch message {
    case .notInstalled: self = .notInstalled
    case .stopped: self = .stopped
    case .running: self = .running
    case .failing: self = .failing
    case .unspecified, .UNRECOGNIZED: self = .unknown
    }
  }
}
