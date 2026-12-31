import Foundation
import PolynetModel

extension Network.Kind {
  /// Product names, the same in every language.
  var name: String {
    switch self {
    case .tailscale: "Tailscale"
    case .easyTier: "EasyTier"
    }
  }
}

extension Network.Condition {
  /// A few words for a line under the network's name.
  var text: LocalizedStringResource {
    switch self {
    case .connected: L10n.conditionConnected
    case .connecting: L10n.conditionConnecting
    case .paused: L10n.conditionPaused
    case .needsLogin: L10n.conditionNeedsLogin
    case .needsApproval: L10n.conditionNeedsApproval
    case .cannotConnect: L10n.conditionCannotConnect
    case .failed: L10n.conditionFailed
    }
  }
}

extension Speed {
  var text: LocalizedStringResource { L10n.speeds(download: Self.text(received), upload: Self.text(sent)) }

  private static func text(_ speed: Double) -> String { ByteCount.text(speed) + "/s" }
}

enum ByteCount {
  /// "48 KB", "0.3 MB", "1.2 GB": at most one decimal, and only below 10.
  static func text(_ bytes: Double) -> String {
    let units = ["KB", "MB", "GB", "TB"]
    var value = bytes / 1000
    var unit = 0
    // 999.5 would be shown as 1000.
    while value >= 999.5, unit < units.count - 1 {
      value /= 1000
      unit += 1
    }
    let digits = value >= 9.95 || value == 0 || unit == 0 ? 0 : 1
    // Something is not nothing.
    if unit == 0, value > 0 { value = max(value, 1) }
    return "\(value.formatted(.number.precision(.fractionLength(0...digits)))) \(units[unit])"
  }
}
