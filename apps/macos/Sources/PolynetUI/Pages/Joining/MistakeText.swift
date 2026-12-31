import Foundation
import PolynetModel

extension Mistake {
  /// What to tell the user under the field.
  func text(in field: NetworkForm.Field, of form: NetworkForm) -> LocalizedStringResource {
    switch self {
    case .missing: L10n.mistakeMissing
    case .malformed:
      switch field {
      case .controlURL: L10n.mistakeControlServer
      case .node: L10n.mistakeNode
      case .address: L10n.mistakeAddress
      case .name, .networkName, .secret, .hostName: L10n.mistakeName
      }
    case .characters: field == .name ? L10n.mistakeNameCharacters : L10n.mistakeHostNameCharacters
    case .hyphenAtEnd: L10n.mistakeHyphen
    case .tooLong(let limit): L10n.mistakeTooLong(count: limit)
    case .taken: L10n.problemNetworkExists(network: form.network)
    case .reserved: L10n.mistakeNameReserved(name: form.network)
    case .hidesServer: L10n.mistakeNameHidesServer(name: form.network)
    case .inNetwork(let network): L10n.mistakeServerInNetwork(network: network)
    case .duplicate: L10n.mistakeNodeDuplicate
    case .prefixLength: L10n.mistakeAddressPrefix
    case .unusable: L10n.mistakeAddressUnusable
    case .usedByPolynet: L10n.mistakeAddressTaken
    case .refused(let problem): problem.unknownText
    }
  }
}
