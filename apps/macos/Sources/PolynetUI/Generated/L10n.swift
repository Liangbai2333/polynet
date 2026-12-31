// Generated from apps/locales by generate.py. Do not edit.

import Foundation

/// Every text of the app, in the user's language.
public enum L10n {
  private static let bundle = LocalizedStringResource.BundleDescription.atURL(Bundle.module.bundleURL)

  // For tests.
  static var resources: Bundle { .module }
  static let keys = [
    "aboutApp",
    "aboutLicenses",
    "aboutNotAffiliated",
    "aboutVersion",
    "addressOnThisMac",
    "appMenuUninstall",
    "appName",
    "attentionAddressesInThisLAN",
    "attentionAddressesMapped",
    "attentionAddressesUnreachable",
    "attentionDuplicateAddresses",
    "attentionDuplicateRange",
    "attentionDuplicateRangeMapped",
    "attentionRangeOfThisLAN",
    "attentionRangeUnreachable",
    "attentionRelayed",
    "attentionRelayedDetail",
    "attentionSameName",
    "attentionSameNameDetail",
    "attentionTitle",
    "back",
    "cancel",
    "cardCannotConnect",
    "changeSettings",
    "choiceEasyTier",
    "choiceEasyTierDirect",
    "choiceEasyTierJoin",
    "choiceEasyTierNode",
    "choiceEasyTierPassword",
    "choiceInstall",
    "choiceInstallStandard",
    "choiceMessage",
    "choiceTailscale",
    "choiceTailscaleAccount",
    "choiceTailscaleAdmin",
    "choiceTailscaleHeadscale",
    "choiceTailscaleJoin",
    "choiceTitle",
    "collapsed",
    "commandNotCreatedMessage",
    "commandNotCreatedTitle",
    "conditionCannotConnect",
    "conditionConnected",
    "conditionConnecting",
    "conditionFailed",
    "conditionNeedsApproval",
    "conditionNeedsLogin",
    "conditionPaused",
    "copied",
    "copyAddress",
    "copyCommand",
    "copyDetails",
    "copyDomain",
    "copyError",
    "copyErrorMessage",
    "copyFilePath",
    "copyName",
    "destinationDevice",
    "destinationDeviceOffline",
    "destinationDomain",
    "destinationMapped",
    "destinationNetwork",
    "destinationOther",
    "destinationOthers",
    "destinationOutside",
    "destinationOutsideNote",
    "destinationPath",
    "destinationPathDescription",
    "destinationRange",
    "destinationThrough",
    "destinationVia",
    "deviceAddress",
    "deviceAddressInNetwork",
    "deviceAddressLeadsElsewhere",
    "deviceDetails",
    "deviceDirect",
    "deviceDownload",
    "deviceEndpoint",
    "deviceGone",
    "deviceLatencyFailed",
    "deviceLatencyLastMinute",
    "deviceLatencyMeasuring",
    "deviceLatencyNoAnswer",
    "deviceName",
    "deviceNotConnected",
    "deviceOffline",
    "devicePathConnecting",
    "devicePathDirect",
    "devicePathRelayed",
    "devicePathRelayedVia",
    "deviceReceived",
    "deviceRelayed",
    "deviceRelayedVia",
    "deviceRouteMapped",
    "deviceRoutes",
    "deviceSearchPrompt",
    "deviceSent",
    "deviceShortNameElsewhere",
    "deviceShortNameHere",
    "deviceShortNameNowhere",
    "devicesInUse",
    "devicesNoneMessage",
    "devicesNoneTitle",
    "devicesNotConnectedMessage",
    "devicesNotConnectedTitle",
    "devicesOffline",
    "devicesOnline",
    "devicesOnlineOffline",
    "devicesPausedMessage",
    "devicesPausedTitle",
    "deviceUpload",
    "errorNotAllowed",
    "errorOutdated",
    "errorUnknown",
    "errorUnreachable",
    "expanded",
    "failureTitle",
    "fieldAcceptsRoutes",
    "fieldAddress",
    "fieldControlServer",
    "fieldControlServerChange",
    "fieldControlServerNote",
    "fieldControlServerOfficial",
    "fieldHostName",
    "fieldName",
    "fieldNameNote",
    "fieldNetworkName",
    "fieldNode",
    "fieldNodeAdd",
    "fieldNodeNote",
    "fieldNodeRemove",
    "fieldPassword",
    "fieldPasswordKeep",
    "installFailedNothing",
    "join",
    "joinAndLogIn",
    "joinEasyTier",
    "joinKind",
    "joinNetwork",
    "joinTailscale",
    "joinTitle",
    "lanDeviceOffline",
    "lanDuplicate",
    "lanDuplicateUnreachable",
    "lanOfThisMac",
    "lanOfThisMacUnreachable",
    "lanPartDuplicate",
    "lanPartDuplicateUnreachable",
    "lanPartOfThisMac",
    "lanPartOfThisMacUnreachable",
    "lanThrough",
    "lanThroughSeveral",
    "loginConnectedTitle",
    "loginConnecting",
    "loginCopyLink",
    "loginExpired",
    "loginInterrupted",
    "loginNotOpened",
    "loginOffline",
    "loginOpened",
    "loginPreparing",
    "loginReopen",
    "loginReplaced",
    "loginSlow",
    "loginTitle",
    "loginUnsafeLink",
    "logOut",
    "logOutMessage",
    "logOutTitle",
    "menuBarConnected",
    "menuBarConnectedAttention",
    "menuCheckAutomatically",
    "menuCheckForUpdates",
    "mistakeAddress",
    "mistakeAddressPrefix",
    "mistakeAddressTaken",
    "mistakeAddressUnusable",
    "mistakeControlServer",
    "mistakeHostNameCharacters",
    "mistakeHyphen",
    "mistakeMissing",
    "mistakeName",
    "mistakeNameCharacters",
    "mistakeNameHidesServer",
    "mistakeNameReserved",
    "mistakeNode",
    "mistakeNodeDuplicate",
    "mistakeServerInNetwork",
    "mistakeTooLong",
    "moreActions",
    "networkCannotConnectEasyTier",
    "networkCannotConnectTailscale",
    "networkCannotConnectTitle",
    "networkConnectingMessage",
    "networkConnectingTitle",
    "networkDevices",
    "networkEnabled",
    "networkFakeIPMessage",
    "networkInbound",
    "networkInboundEasyTierOff",
    "networkInboundEasyTierOn",
    "networkInboundTailscale",
    "networkLANs",
    "networkLogIn",
    "networkLoginExpiredMessage",
    "networkLoginExpiredTitle",
    "networkLoginFailedMessage",
    "networkLoginFailedTitle",
    "networkMagicDNSOff",
    "networkNeedsApprovalMessage",
    "networkNeedsApprovalTitle",
    "networkNeedsLoginMessage",
    "networkNeedsLoginTitle",
    "networkNoDevices",
    "networkPausedMessage",
    "networkPausedTitle",
    "networkServersLost",
    "networkStartFailedMessage",
    "networkStartFailedTitle",
    "networkThisMac",
    "offlineMessage",
    "offlineTitle",
    "ok",
    "openSystemSettings",
    "overviewAllPaused",
    "overviewAllPausedMessage",
    "overviewCannotConnect",
    "overviewConnected",
    "overviewConnecting",
    "overviewDevices",
    "overviewDevicesOffline",
    "overviewDevicesPaused",
    "overviewDevicesSeveralPaused",
    "overviewFailed",
    "overviewLoginExpired",
    "overviewNeedsApproval",
    "overviewNeedsLogin",
    "overviewNoneConnected",
    "overviewSeveralTroubles",
    "overviewUpdating",
    "overviewUpdatingMessage",
    "panelLogIn",
    "panelLogInTo",
    "panelNetworkConnected",
    "panelNetworkPaused",
    "panelOpenWindow",
    "panelSearch",
    "problemAppChanged",
    "problemAppChangedAdvice",
    "problemConfigDuplicate",
    "problemConfigInvalid",
    "problemConfigKind",
    "problemConfigMissing",
    "problemConfigName",
    "problemConfigSyntax",
    "problemConfigUnknownField",
    "problemDataNotDeleted",
    "problemDetails",
    "problemDeviceNotRemoved",
    "problemDeviceNotRemovedUnknown",
    "problemInstallFailed",
    "problemLoginFailed",
    "problemLoginNotSupported",
    "problemNeedsRoot",
    "problemNetworkExists",
    "problemNetworkNotConnected",
    "problemNetworkNotFound",
    "problemNetworkPaused",
    "problemNewVersionNotStarted",
    "problemNoResult",
    "problemOperatorNotAdded",
    "problemOtherDaemon",
    "problemServiceBusy",
    "problemServiceNotInstalled",
    "problemServiceNotStarted",
    "problemServiceRefused",
    "problemServiceRefusedAdvice",
    "problemServiceStartFailed",
    "problemStartFailed",
    "problemUninstallFailed",
    "problemUpdateFailed",
    "problemUpdateInterrupted",
    "problemUserNotFound",
    "quit",
    "regionAmsterdam",
    "regionAshburn",
    "regionChicago",
    "regionDallas",
    "regionDenver",
    "regionDubai",
    "regionFrankfurt",
    "regionHelsinki",
    "regionHongKong",
    "regionJohannesburg",
    "regionLondon",
    "regionLosAngeles",
    "regionMadrid",
    "regionMiami",
    "regionMumbai",
    "regionNairobi",
    "regionNewYorkCity",
    "regionNuremberg",
    "regionParis",
    "regionSanFrancisco",
    "regionSaoPaulo",
    "regionSeattle",
    "regionSingapore",
    "regionSydney",
    "regionTokyo",
    "regionToronto",
    "regionWarsaw",
    "relayNoteAnother",
    "relayNoteAnotherEncrypted",
    "relayNoteDevice",
    "relayNoteDeviceEncrypted",
    "relayNoteServer",
    "relayNoteUnknown",
    "relayNoteUnknownEncrypted",
    "remove",
    "removeEasyTierMessage",
    "removeNetwork",
    "removePausedMessage",
    "removeTailscaleMessage",
    "removeTitle",
    "retry",
    "save",
    "searchFailedMessage",
    "searchFailedTitle",
    "searchNothingMessage",
    "searchNothingTitle",
    "serviceFailedTitle",
    "serviceInstallFailedTitle",
    "serviceInstallingMessage",
    "serviceInstallingTitle",
    "serviceMisconfiguredAdvice",
    "serviceMisconfiguredMore",
    "serviceMisconfiguredTitle",
    "serviceNotAllowedAdvice",
    "serviceNotAllowedMessage",
    "serviceNotAllowedOperators",
    "serviceNotAllowedTitle",
    "serviceOutdatedMessage",
    "serviceOutdatedNetworks",
    "serviceOutdatedTitle",
    "serviceRetry",
    "serviceStart",
    "serviceStartFailedTitle",
    "serviceStartingMessage",
    "serviceStartingTitle",
    "serviceStoppedMessage",
    "serviceStoppedTitle",
    "serviceTurnedOffDetail",
    "serviceTurnedOffMessage",
    "serviceTurnedOffOpen",
    "serviceTurnedOffTitle",
    "serviceUpdate",
    "serviceUpdateDetail",
    "serviceUpdateFailedBefore",
    "serviceUpdateFailedDetail",
    "serviceUpdateFailedTitle",
    "serviceUpdateTitle",
    "serviceUpdatingDetail",
    "serviceUpdatingMessage",
    "serviceUpdatingTitle",
    "settingsNote",
    "settingsTitle",
    "showInFinder",
    "sidebarDevices",
    "sidebarNetworks",
    "sidebarOverview",
    "speeds",
    "stateFailing",
    "stateNothingInstalled",
    "stateNotInstalled",
    "statePreviousRuns",
    "stateRunning",
    "stateStopped",
    "stateUnknown",
    "thisMac",
    "trafficDownload",
    "trafficHourAgo",
    "trafficNone",
    "trafficNow",
    "trafficSummary",
    "trafficTitle",
    "trafficUpload",
    "uninstall",
    "uninstallData",
    "uninstalledDataDeleted",
    "uninstalledDataKept",
    "uninstalledTitle",
    "uninstalledTrash",
    "uninstallingMessage",
    "uninstallingTitle",
    "uninstallMessage",
    "uninstallPassword",
    "uninstallTitle",
    "unreachableFromThisMac",
    "updateAskDetail",
    "updateAskNo",
    "updateAskTitle",
    "updateAskYes",
    "updateAvailableDetail",
    "updateAvailableTitle",
    "updateCheckFailedMessage",
    "updateCheckFailedTitle",
    "updateDownload",
    "updateDownloadingTitle",
    "updateFailedDetail",
    "updateFailedTitle",
    "updateInstall",
    "updateInstallingDetail",
    "updateInstallingTitle",
    "updateLater",
    "updateMoveDetail",
    "updateNoneMessage",
    "updateNoneTitle",
    "updateNotes",
    "updateRetry",
    "welcomeMessage",
    "welcomeTitle",
  ]

  /// About Polynet
  public static var aboutApp: LocalizedStringResource {
    LocalizedStringResource("aboutApp", defaultValue: "", bundle: bundle)
  }

  /// Third-Party Licenses
  public static var aboutLicenses: LocalizedStringResource {
    LocalizedStringResource("aboutLicenses", defaultValue: "", bundle: bundle)
  }

  /// Not affiliated with Tailscale or EasyTier.
  public static var aboutNotAffiliated: LocalizedStringResource {
    LocalizedStringResource("aboutNotAffiliated", defaultValue: "", bundle: bundle)
  }

  /// Version {version}
  public static func aboutVersion(version: String) -> LocalizedStringResource {
    LocalizedStringResource("aboutVersion", defaultValue: "\(version)", bundle: bundle)
  }

  /// Address on this Mac
  public static var addressOnThisMac: LocalizedStringResource {
    LocalizedStringResource("addressOnThisMac", defaultValue: "", bundle: bundle)
  }

  /// Uninstall…
  public static var appMenuUninstall: LocalizedStringResource {
    LocalizedStringResource("appMenuUninstall", defaultValue: "", bundle: bundle)
  }

  /// Polynet
  public static var appName: LocalizedStringResource {
    LocalizedStringResource("appName", defaultValue: "", bundle: bundle)
  }

  /// {count, plural, one {# device} other {# devices}} of {network} and this Mac's LAN share addresses
  public static func attentionAddressesInThisLAN(count: Int, network: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionAddressesInThisLAN", defaultValue: "\(count)\(network)", bundle: bundle)
  }

  /// Access by name is not affected
  public static var attentionAddressesMapped: LocalizedStringResource {
    LocalizedStringResource("attentionAddressesMapped", defaultValue: "", bundle: bundle)
  }

  /// {count, plural, one {# device} other {# devices}} out of reach
  public static func attentionAddressesUnreachable(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("attentionAddressesUnreachable", defaultValue: "\(count)", bundle: bundle)
  }

  /// {first} and {second} share {count, plural, one {# device address} other {# device addresses}}
  public static func attentionDuplicateAddresses(first: String, second: String, count: Int) -> LocalizedStringResource {
    LocalizedStringResource("attentionDuplicateAddresses", defaultValue: "\(first)\(second)\(count)", bundle: bundle)
  }

  /// {first} and {second} share the LAN range {range}
  public static func attentionDuplicateRange(first: String, second: String, range: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionDuplicateRange", defaultValue: "\(first)\(second)\(range)", bundle: bundle)
  }

  /// Reached at {range} in {network}
  public static func attentionDuplicateRangeMapped(range: String, network: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionDuplicateRangeMapped", defaultValue: "\(range)\(network)", bundle: bundle)
  }

  /// {network} and this Mac's LAN share the range {range}
  public static func attentionRangeOfThisLAN(network: String, range: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionRangeOfThisLAN", defaultValue: "\(network)\(range)", bundle: bundle)
  }

  /// Out of reach in {network}
  public static func attentionRangeUnreachable(network: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionRangeUnreachable", defaultValue: "\(network)", bundle: bundle)
  }

  /// {device} is connected through a relay
  public static func attentionRelayed(device: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionRelayed", defaultValue: "\(device)", bundle: bundle)
  }

  /// Latency may be higher
  public static var attentionRelayedDetail: LocalizedStringResource {
    LocalizedStringResource("attentionRelayedDetail", defaultValue: "", bundle: bundle)
  }

  /// {first} and {second} both have a device named {name}
  public static func attentionSameName(first: String, second: String, name: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionSameName", defaultValue: "\(first)\(second)\(name)", bundle: bundle)
  }

  /// {name} leads to {device}
  public static func attentionSameNameDetail(name: String, device: String) -> LocalizedStringResource {
    LocalizedStringResource("attentionSameNameDetail", defaultValue: "\(name)\(device)", bundle: bundle)
  }

  /// Needs Attention
  public static var attentionTitle: LocalizedStringResource {
    LocalizedStringResource("attentionTitle", defaultValue: "", bundle: bundle)
  }

  /// Back
  public static var back: LocalizedStringResource {
    LocalizedStringResource("back", defaultValue: "", bundle: bundle)
  }

  /// Cancel
  public static var cancel: LocalizedStringResource {
    LocalizedStringResource("cancel", defaultValue: "", bundle: bundle)
  }

  /// Cannot connect
  public static var cardCannotConnect: LocalizedStringResource {
    LocalizedStringResource("cardCannotConnect", defaultValue: "", bundle: bundle)
  }

  /// Change Settings…
  public static var changeSettings: LocalizedStringResource {
    LocalizedStringResource("changeSettings", defaultValue: "", bundle: bundle)
  }

  /// Decentralized and open source
  public static var choiceEasyTier: LocalizedStringResource {
    LocalizedStringResource("choiceEasyTier", defaultValue: "", bundle: bundle)
  }

  /// No account: devices connect directly
  public static var choiceEasyTierDirect: LocalizedStringResource {
    LocalizedStringResource("choiceEasyTierDirect", defaultValue: "", bundle: bundle)
  }

  /// Join an EasyTier Network…
  public static var choiceEasyTierJoin: LocalizedStringResource {
    LocalizedStringResource("choiceEasyTierJoin", defaultValue: "", bundle: bundle)
  }

  /// Needs a node’s address from its creator
  public static var choiceEasyTierNode: LocalizedStringResource {
    LocalizedStringResource("choiceEasyTierNode", defaultValue: "", bundle: bundle)
  }

  /// Only takes a network name and password
  public static var choiceEasyTierPassword: LocalizedStringResource {
    LocalizedStringResource("choiceEasyTierPassword", defaultValue: "", bundle: bundle)
  }

  /// The first time, this takes an administrator’s password to install the background service.
  public static var choiceInstall: LocalizedStringResource {
    LocalizedStringResource("choiceInstall", defaultValue: "", bundle: bundle)
  }

  /// The first time, this takes an administrator’s password to install the background service and to let this account use Polynet.
  public static var choiceInstallStandard: LocalizedStringResource {
    LocalizedStringResource("choiceInstallStandard", defaultValue: "", bundle: bundle)
  }

  /// Connect to several at once, such as home and work. Both kinds work together.
  public static var choiceMessage: LocalizedStringResource {
    LocalizedStringResource("choiceMessage", defaultValue: "", bundle: bundle)
  }

  /// Centrally managed networks
  public static var choiceTailscale: LocalizedStringResource {
    LocalizedStringResource("choiceTailscale", defaultValue: "", bundle: bundle)
  }

  /// Log in with Google, GitHub and others
  public static var choiceTailscaleAccount: LocalizedStringResource {
    LocalizedStringResource("choiceTailscaleAccount", defaultValue: "", bundle: bundle)
  }

  /// Manage all devices on a website
  public static var choiceTailscaleAdmin: LocalizedStringResource {
    LocalizedStringResource("choiceTailscaleAdmin", defaultValue: "", bundle: bundle)
  }

  /// Works with your own Headscale
  public static var choiceTailscaleHeadscale: LocalizedStringResource {
    LocalizedStringResource("choiceTailscaleHeadscale", defaultValue: "", bundle: bundle)
  }

  /// Join a Tailscale Network…
  public static var choiceTailscaleJoin: LocalizedStringResource {
    LocalizedStringResource("choiceTailscaleJoin", defaultValue: "", bundle: bundle)
  }

  /// Which Network Do You Want to Join?
  public static var choiceTitle: LocalizedStringResource {
    LocalizedStringResource("choiceTitle", defaultValue: "", bundle: bundle)
  }

  /// Collapsed
  public static var collapsed: LocalizedStringResource {
    LocalizedStringResource("collapsed", defaultValue: "", bundle: bundle)
  }

  /// The background service works, but you cannot use polynet in Terminal.
  public static var commandNotCreatedMessage: LocalizedStringResource {
    LocalizedStringResource("commandNotCreatedMessage", defaultValue: "", bundle: bundle)
  }

  /// Cannot Create the polynet Command
  public static var commandNotCreatedTitle: LocalizedStringResource {
    LocalizedStringResource("commandNotCreatedTitle", defaultValue: "", bundle: bundle)
  }

  /// Cannot connect, trying again
  public static var conditionCannotConnect: LocalizedStringResource {
    LocalizedStringResource("conditionCannotConnect", defaultValue: "", bundle: bundle)
  }

  /// Connected
  public static var conditionConnected: LocalizedStringResource {
    LocalizedStringResource("conditionConnected", defaultValue: "", bundle: bundle)
  }

  /// Connecting
  public static var conditionConnecting: LocalizedStringResource {
    LocalizedStringResource("conditionConnecting", defaultValue: "", bundle: bundle)
  }

  /// Failed to start
  public static var conditionFailed: LocalizedStringResource {
    LocalizedStringResource("conditionFailed", defaultValue: "", bundle: bundle)
  }

  /// Waiting for approval
  public static var conditionNeedsApproval: LocalizedStringResource {
    LocalizedStringResource("conditionNeedsApproval", defaultValue: "", bundle: bundle)
  }

  /// Login needed
  public static var conditionNeedsLogin: LocalizedStringResource {
    LocalizedStringResource("conditionNeedsLogin", defaultValue: "", bundle: bundle)
  }

  /// Paused
  public static var conditionPaused: LocalizedStringResource {
    LocalizedStringResource("conditionPaused", defaultValue: "", bundle: bundle)
  }

  /// Copied
  public static var copied: LocalizedStringResource {
    LocalizedStringResource("copied", defaultValue: "", bundle: bundle)
  }

  /// Copy Address
  public static var copyAddress: LocalizedStringResource {
    LocalizedStringResource("copyAddress", defaultValue: "", bundle: bundle)
  }

  /// Copy Command
  public static var copyCommand: LocalizedStringResource {
    LocalizedStringResource("copyCommand", defaultValue: "", bundle: bundle)
  }

  /// Copy Details
  public static var copyDetails: LocalizedStringResource {
    LocalizedStringResource("copyDetails", defaultValue: "", bundle: bundle)
  }

  /// Copy Domain
  public static var copyDomain: LocalizedStringResource {
    LocalizedStringResource("copyDomain", defaultValue: "", bundle: bundle)
  }

  /// Copy Error
  public static var copyError: LocalizedStringResource {
    LocalizedStringResource("copyError", defaultValue: "", bundle: bundle)
  }

  /// Copy Error Message
  public static var copyErrorMessage: LocalizedStringResource {
    LocalizedStringResource("copyErrorMessage", defaultValue: "", bundle: bundle)
  }

  /// Copy File Path
  public static var copyFilePath: LocalizedStringResource {
    LocalizedStringResource("copyFilePath", defaultValue: "", bundle: bundle)
  }

  /// Copy Name
  public static var copyName: LocalizedStringResource {
    LocalizedStringResource("copyName", defaultValue: "", bundle: bundle)
  }

  /// Through device
  public static var destinationDevice: LocalizedStringResource {
    LocalizedStringResource("destinationDevice", defaultValue: "", bundle: bundle)
  }

  /// {device} is offline
  public static func destinationDeviceOffline(device: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationDeviceOffline", defaultValue: "\(device)", bundle: bundle)
  }

  /// Domain name
  public static var destinationDomain: LocalizedStringResource {
    LocalizedStringResource("destinationDomain", defaultValue: "", bundle: bundle)
  }

  /// {address} leads elsewhere
  public static func destinationMapped(address: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationMapped", defaultValue: "\(address)", bundle: bundle)
  }

  /// Network
  public static var destinationNetwork: LocalizedStringResource {
    LocalizedStringResource("destinationNetwork", defaultValue: "", bundle: bundle)
  }

  /// {network}, through {device}
  public static func destinationOther(network: String, device: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationOther", defaultValue: "\(network)\(device)", bundle: bundle)
  }

  /// Same Address in Other Networks
  public static var destinationOthers: LocalizedStringResource {
    LocalizedStringResource("destinationOthers", defaultValue: "", bundle: bundle)
  }

  /// Not in {network}
  public static func destinationOutside(network: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationOutside", defaultValue: "\(network)", bundle: bundle)
  }

  /// The network’s DNS gave this address, but none of its devices leads there. It is reached without Polynet.
  public static var destinationOutsideNote: LocalizedStringResource {
    LocalizedStringResource("destinationOutsideNote", defaultValue: "", bundle: bundle)
  }

  /// Path
  public static var destinationPath: LocalizedStringResource {
    LocalizedStringResource("destinationPath", defaultValue: "", bundle: bundle)
  }

  /// From this Mac through {device} to {address}.
  public static func destinationPathDescription(device: String, address: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationPathDescription", defaultValue: "\(device)\(address)", bundle: bundle)
  }

  /// LAN
  public static var destinationRange: LocalizedStringResource {
    LocalizedStringResource("destinationRange", defaultValue: "", bundle: bundle)
  }

  /// through {device}
  public static func destinationThrough(device: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationThrough", defaultValue: "\(device)", bundle: bundle)
  }

  /// via {device}
  public static func destinationVia(device: String) -> LocalizedStringResource {
    LocalizedStringResource("destinationVia", defaultValue: "\(device)", bundle: bundle)
  }

  /// Address
  public static var deviceAddress: LocalizedStringResource {
    LocalizedStringResource("deviceAddress", defaultValue: "", bundle: bundle)
  }

  /// Address in {network}
  public static func deviceAddressInNetwork(network: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceAddressInNetwork", defaultValue: "\(network)", bundle: bundle)
  }

  /// Does not lead to this device from this Mac
  public static var deviceAddressLeadsElsewhere: LocalizedStringResource {
    LocalizedStringResource("deviceAddressLeadsElsewhere", defaultValue: "", bundle: bundle)
  }

  /// Connection Details
  public static var deviceDetails: LocalizedStringResource {
    LocalizedStringResource("deviceDetails", defaultValue: "", bundle: bundle)
  }

  /// Direct
  public static var deviceDirect: LocalizedStringResource {
    LocalizedStringResource("deviceDirect", defaultValue: "", bundle: bundle)
  }

  /// Download
  public static var deviceDownload: LocalizedStringResource {
    LocalizedStringResource("deviceDownload", defaultValue: "", bundle: bundle)
  }

  /// Current endpoint
  public static var deviceEndpoint: LocalizedStringResource {
    LocalizedStringResource("deviceEndpoint", defaultValue: "", bundle: bundle)
  }

  /// The device may be offline, or it was removed from {network}.
  public static func deviceGone(network: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceGone", defaultValue: "\(network)", bundle: bundle)
  }

  /// Cannot measure
  public static var deviceLatencyFailed: LocalizedStringResource {
    LocalizedStringResource("deviceLatencyFailed", defaultValue: "", bundle: bundle)
  }

  /// Latency, last minute
  public static var deviceLatencyLastMinute: LocalizedStringResource {
    LocalizedStringResource("deviceLatencyLastMinute", defaultValue: "", bundle: bundle)
  }

  /// Measuring
  public static var deviceLatencyMeasuring: LocalizedStringResource {
    LocalizedStringResource("deviceLatencyMeasuring", defaultValue: "", bundle: bundle)
  }

  /// No answer
  public static var deviceLatencyNoAnswer: LocalizedStringResource {
    LocalizedStringResource("deviceLatencyNoAnswer", defaultValue: "", bundle: bundle)
  }

  /// Name
  public static var deviceName: LocalizedStringResource {
    LocalizedStringResource("deviceName", defaultValue: "", bundle: bundle)
  }

  /// {network} is not connected. The device is shown again as soon as it is.
  public static func deviceNotConnected(network: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceNotConnected", defaultValue: "\(network)", bundle: bundle)
  }

  /// Offline
  public static var deviceOffline: LocalizedStringResource {
    LocalizedStringResource("deviceOffline", defaultValue: "", bundle: bundle)
  }

  /// Connecting to {device}.
  public static func devicePathConnecting(device: String) -> LocalizedStringResource {
    LocalizedStringResource("devicePathConnecting", defaultValue: "\(device)", bundle: bundle)
  }

  /// This Mac is connected directly to {device}.
  public static func devicePathDirect(device: String) -> LocalizedStringResource {
    LocalizedStringResource("devicePathDirect", defaultValue: "\(device)", bundle: bundle)
  }

  /// This Mac is connected to {device} through a relay.
  public static func devicePathRelayed(device: String) -> LocalizedStringResource {
    LocalizedStringResource("devicePathRelayed", defaultValue: "\(device)", bundle: bundle)
  }

  /// This Mac is connected to {device} through the relay {relay}.
  public static func devicePathRelayedVia(device: String, relay: String) -> LocalizedStringResource {
    LocalizedStringResource("devicePathRelayedVia", defaultValue: "\(device)\(relay)", bundle: bundle)
  }

  /// Received
  public static var deviceReceived: LocalizedStringResource {
    LocalizedStringResource("deviceReceived", defaultValue: "", bundle: bundle)
  }

  /// Relayed
  public static var deviceRelayed: LocalizedStringResource {
    LocalizedStringResource("deviceRelayed", defaultValue: "", bundle: bundle)
  }

  /// Relay: {relay}
  public static func deviceRelayedVia(relay: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceRelayedVia", defaultValue: "\(relay)", bundle: bundle)
  }

  /// {range} on this Mac
  public static func deviceRouteMapped(range: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceRouteMapped", defaultValue: "\(range)", bundle: bundle)
  }

  /// Shared LANs
  public static var deviceRoutes: LocalizedStringResource {
    LocalizedStringResource("deviceRoutes", defaultValue: "", bundle: bundle)
  }

  /// Name or address
  public static var deviceSearchPrompt: LocalizedStringResource {
    LocalizedStringResource("deviceSearchPrompt", defaultValue: "", bundle: bundle)
  }

  /// Sent
  public static var deviceSent: LocalizedStringResource {
    LocalizedStringResource("deviceSent", defaultValue: "", bundle: bundle)
  }

  /// {name} alone leads to {device}
  public static func deviceShortNameElsewhere(name: String, device: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceShortNameElsewhere", defaultValue: "\(name)\(device)", bundle: bundle)
  }

  /// {name} alone works too
  public static func deviceShortNameHere(name: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceShortNameHere", defaultValue: "\(name)", bundle: bundle)
  }

  /// {name} alone does not lead to it
  public static func deviceShortNameNowhere(name: String) -> LocalizedStringResource {
    LocalizedStringResource("deviceShortNameNowhere", defaultValue: "\(name)", bundle: bundle)
  }

  /// In Use
  public static var devicesInUse: LocalizedStringResource {
    LocalizedStringResource("devicesInUse", defaultValue: "", bundle: bundle)
  }

  /// Devices show up here as soon as they join your networks.
  public static var devicesNoneMessage: LocalizedStringResource {
    LocalizedStringResource("devicesNoneMessage", defaultValue: "", bundle: bundle)
  }

  /// No Other Devices
  public static var devicesNoneTitle: LocalizedStringResource {
    LocalizedStringResource("devicesNoneTitle", defaultValue: "", bundle: bundle)
  }

  /// Devices show up here as soon as a network is connected.
  public static var devicesNotConnectedMessage: LocalizedStringResource {
    LocalizedStringResource("devicesNotConnectedMessage", defaultValue: "", bundle: bundle)
  }

  /// No Network Connected
  public static var devicesNotConnectedTitle: LocalizedStringResource {
    LocalizedStringResource("devicesNotConnectedTitle", defaultValue: "", bundle: bundle)
  }

  /// {count, plural, one {# offline} other {# offline}}
  public static func devicesOffline(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("devicesOffline", defaultValue: "\(count)", bundle: bundle)
  }

  /// {online, plural, one {# device online} other {# devices online}}
  public static func devicesOnline(online: Int) -> LocalizedStringResource {
    LocalizedStringResource("devicesOnline", defaultValue: "\(online)", bundle: bundle)
  }

  /// {online, plural, one {# online} other {# online}}, {offline, plural, one {# offline} other {# offline}}
  public static func devicesOnlineOffline(online: Int, offline: Int) -> LocalizedStringResource {
    LocalizedStringResource("devicesOnlineOffline", defaultValue: "\(online)\(offline)", bundle: bundle)
  }

  /// Turn a network on to see its devices here.
  public static var devicesPausedMessage: LocalizedStringResource {
    LocalizedStringResource("devicesPausedMessage", defaultValue: "", bundle: bundle)
  }

  /// All Networks Are Paused
  public static var devicesPausedTitle: LocalizedStringResource {
    LocalizedStringResource("devicesPausedTitle", defaultValue: "", bundle: bundle)
  }

  /// Upload
  public static var deviceUpload: LocalizedStringResource {
    LocalizedStringResource("deviceUpload", defaultValue: "", bundle: bundle)
  }

  /// This account may not use Polynet on this Mac.
  public static var errorNotAllowed: LocalizedStringResource {
    LocalizedStringResource("errorNotAllowed", defaultValue: "", bundle: bundle)
  }

  /// The background service is too old for this version of the app.
  public static var errorOutdated: LocalizedStringResource {
    LocalizedStringResource("errorOutdated", defaultValue: "", bundle: bundle)
  }

  /// Something went wrong: {detail}
  public static func errorUnknown(detail: String) -> LocalizedStringResource {
    LocalizedStringResource("errorUnknown", defaultValue: "\(detail)", bundle: bundle)
  }

  /// The background service is not running.
  public static var errorUnreachable: LocalizedStringResource {
    LocalizedStringResource("errorUnreachable", defaultValue: "", bundle: bundle)
  }

  /// Expanded
  public static var expanded: LocalizedStringResource {
    LocalizedStringResource("expanded", defaultValue: "", bundle: bundle)
  }

  /// That Did Not Work
  public static var failureTitle: LocalizedStringResource {
    LocalizedStringResource("failureTitle", defaultValue: "", bundle: bundle)
  }

  /// Reach the LANs that devices share
  public static var fieldAcceptsRoutes: LocalizedStringResource {
    LocalizedStringResource("fieldAcceptsRoutes", defaultValue: "", bundle: bundle)
  }

  /// This Mac’s IP
  public static var fieldAddress: LocalizedStringResource {
    LocalizedStringResource("fieldAddress", defaultValue: "", bundle: bundle)
  }

  /// Control server
  public static var fieldControlServer: LocalizedStringResource {
    LocalizedStringResource("fieldControlServer", defaultValue: "", bundle: bundle)
  }

  /// If you change this, you have to log in again.
  public static var fieldControlServerChange: LocalizedStringResource {
    LocalizedStringResource("fieldControlServerChange", defaultValue: "", bundle: bundle)
  }

  /// For your own Headscale, enter its address.
  public static var fieldControlServerNote: LocalizedStringResource {
    LocalizedStringResource("fieldControlServerNote", defaultValue: "", bundle: bundle)
  }

  /// Tailscale’s own
  public static var fieldControlServerOfficial: LocalizedStringResource {
    LocalizedStringResource("fieldControlServerOfficial", defaultValue: "", bundle: bundle)
  }

  /// This Mac’s name
  public static var fieldHostName: LocalizedStringResource {
    LocalizedStringResource("fieldHostName", defaultValue: "", bundle: bundle)
  }

  /// Local name
  public static var fieldName: LocalizedStringResource {
    LocalizedStringResource("fieldName", defaultValue: "", bundle: bundle)
  }

  /// Only used on this Mac, for names like {device}.
  public static func fieldNameNote(device: String) -> LocalizedStringResource {
    LocalizedStringResource("fieldNameNote", defaultValue: "\(device)", bundle: bundle)
  }

  /// Network name
  public static var fieldNetworkName: LocalizedStringResource {
    LocalizedStringResource("fieldNetworkName", defaultValue: "", bundle: bundle)
  }

  /// Node
  public static var fieldNode: LocalizedStringResource {
    LocalizedStringResource("fieldNode", defaultValue: "", bundle: bundle)
  }

  /// Add Node…
  public static var fieldNodeAdd: LocalizedStringResource {
    LocalizedStringResource("fieldNodeAdd", defaultValue: "", bundle: bundle)
  }

  /// Ask its creator, or use your own.
  public static var fieldNodeNote: LocalizedStringResource {
    LocalizedStringResource("fieldNodeNote", defaultValue: "", bundle: bundle)
  }

  /// Remove This Node
  public static var fieldNodeRemove: LocalizedStringResource {
    LocalizedStringResource("fieldNodeRemove", defaultValue: "", bundle: bundle)
  }

  /// Password
  public static var fieldPassword: LocalizedStringResource {
    LocalizedStringResource("fieldPassword", defaultValue: "", bundle: bundle)
  }

  /// Leave empty to keep it
  public static var fieldPasswordKeep: LocalizedStringResource {
    LocalizedStringResource("fieldPasswordKeep", defaultValue: "", bundle: bundle)
  }

  /// The background service did not start. Nothing was installed.
  public static var installFailedNothing: LocalizedStringResource {
    LocalizedStringResource("installFailedNothing", defaultValue: "", bundle: bundle)
  }

  /// Join
  public static var join: LocalizedStringResource {
    LocalizedStringResource("join", defaultValue: "", bundle: bundle)
  }

  /// Continue to Login
  public static var joinAndLogIn: LocalizedStringResource {
    LocalizedStringResource("joinAndLogIn", defaultValue: "", bundle: bundle)
  }

  /// Use the same network name and password as its other devices.
  public static var joinEasyTier: LocalizedStringResource {
    LocalizedStringResource("joinEasyTier", defaultValue: "", bundle: bundle)
  }

  /// Kind of network
  public static var joinKind: LocalizedStringResource {
    LocalizedStringResource("joinKind", defaultValue: "", bundle: bundle)
  }

  /// Join Network…
  public static var joinNetwork: LocalizedStringResource {
    LocalizedStringResource("joinNetwork", defaultValue: "", bundle: bundle)
  }

  /// Log in with an account. Your own Headscale works too.
  public static var joinTailscale: LocalizedStringResource {
    LocalizedStringResource("joinTailscale", defaultValue: "", bundle: bundle)
  }

  /// Join a Network
  public static var joinTitle: LocalizedStringResource {
    LocalizedStringResource("joinTitle", defaultValue: "", bundle: bundle)
  }

  /// {device} is offline
  public static func lanDeviceOffline(device: String) -> LocalizedStringResource {
    LocalizedStringResource("lanDeviceOffline", defaultValue: "\(device)", bundle: bundle)
  }

  /// {network} has the same LAN range. On this Mac it is {range}; access by name is not affected.
  public static func lanDuplicate(network: String, range: String) -> LocalizedStringResource {
    LocalizedStringResource("lanDuplicate", defaultValue: "\(network)\(range)", bundle: bundle)
  }

  /// {network} has the same LAN range, and there is no room to map this one. It is out of reach.
  public static func lanDuplicateUnreachable(network: String) -> LocalizedStringResource {
    LocalizedStringResource("lanDuplicateUnreachable", defaultValue: "\(network)", bundle: bundle)
  }

  /// This Mac's LAN has the same range. On this Mac it is {range}; access by name is not affected.
  public static func lanOfThisMac(range: String) -> LocalizedStringResource {
    LocalizedStringResource("lanOfThisMac", defaultValue: "\(range)", bundle: bundle)
  }

  /// This Mac's LAN has the same range, and there is no room to map this one. It is out of reach.
  public static var lanOfThisMacUnreachable: LocalizedStringResource {
    LocalizedStringResource("lanOfThisMacUnreachable", defaultValue: "", bundle: bundle)
  }

  /// {part} is also in the LAN of {network}. On this Mac it is {range}.
  public static func lanPartDuplicate(part: String, network: String, range: String) -> LocalizedStringResource {
    LocalizedStringResource("lanPartDuplicate", defaultValue: "\(part)\(network)\(range)", bundle: bundle)
  }

  /// {part} is also in the LAN of {network}, and there is no room to map it. It is out of reach.
  public static func lanPartDuplicateUnreachable(part: String, network: String) -> LocalizedStringResource {
    LocalizedStringResource("lanPartDuplicateUnreachable", defaultValue: "\(part)\(network)", bundle: bundle)
  }

  /// {part} is also this Mac's LAN. On this Mac it is {range}.
  public static func lanPartOfThisMac(part: String, range: String) -> LocalizedStringResource {
    LocalizedStringResource("lanPartOfThisMac", defaultValue: "\(part)\(range)", bundle: bundle)
  }

  /// {part} is also this Mac's LAN, and there is no room to map it. It is out of reach.
  public static func lanPartOfThisMacUnreachable(part: String) -> LocalizedStringResource {
    LocalizedStringResource("lanPartOfThisMacUnreachable", defaultValue: "\(part)", bundle: bundle)
  }

  /// Through {device}
  public static func lanThrough(device: String) -> LocalizedStringResource {
    LocalizedStringResource("lanThrough", defaultValue: "\(device)", bundle: bundle)
  }

  /// Through {device} and {others, plural, one {# other} other {# others}}
  public static func lanThroughSeveral(device: String, others: Int) -> LocalizedStringResource {
    LocalizedStringResource("lanThroughSeveral", defaultValue: "\(device)\(others)", bundle: bundle)
  }

  /// Connected to {network}
  public static func loginConnectedTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("loginConnectedTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// You are logged in.
  public static var loginConnecting: LocalizedStringResource {
    LocalizedStringResource("loginConnecting", defaultValue: "", bundle: bundle)
  }

  /// Copy Link
  public static var loginCopyLink: LocalizedStringResource {
    LocalizedStringResource("loginCopyLink", defaultValue: "", bundle: bundle)
  }

  /// Login no longer valid
  public static var loginExpired: LocalizedStringResource {
    LocalizedStringResource("loginExpired", defaultValue: "", bundle: bundle)
  }

  /// Waiting for the background service to answer again.
  public static var loginInterrupted: LocalizedStringResource {
    LocalizedStringResource("loginInterrupted", defaultValue: "", bundle: bundle)
  }

  /// The browser did not open. Copy the link and open it yourself.
  public static var loginNotOpened: LocalizedStringResource {
    LocalizedStringResource("loginNotOpened", defaultValue: "", bundle: bundle)
  }

  /// This Mac is offline. Login continues once it is online.
  public static var loginOffline: LocalizedStringResource {
    LocalizedStringResource("loginOffline", defaultValue: "", bundle: bundle)
  }

  /// Log in on the page that has opened. The rest is automatic.
  public static var loginOpened: LocalizedStringResource {
    LocalizedStringResource("loginOpened", defaultValue: "", bundle: bundle)
  }

  /// The login page is about to open.
  public static var loginPreparing: LocalizedStringResource {
    LocalizedStringResource("loginPreparing", defaultValue: "", bundle: bundle)
  }

  /// Open Page Again
  public static var loginReopen: LocalizedStringResource {
    LocalizedStringResource("loginReopen", defaultValue: "", bundle: bundle)
  }

  /// The earlier page has expired. Open the new one to log in.
  public static var loginReplaced: LocalizedStringResource {
    LocalizedStringResource("loginReplaced", defaultValue: "", bundle: bundle)
  }

  /// The control server has not answered yet. Check the network connection and the address of the server.
  public static var loginSlow: LocalizedStringResource {
    LocalizedStringResource("loginSlow", defaultValue: "", bundle: bundle)
  }

  /// Log In in Your Browser
  public static var loginTitle: LocalizedStringResource {
    LocalizedStringResource("loginTitle", defaultValue: "", bundle: bundle)
  }

  /// The control server’s login link does not use https, so it was not opened.
  public static var loginUnsafeLink: LocalizedStringResource {
    LocalizedStringResource("loginUnsafeLink", defaultValue: "", bundle: bundle)
  }

  /// Log Out
  public static var logOut: LocalizedStringResource {
    LocalizedStringResource("logOut", defaultValue: "", bundle: bundle)
  }

  /// {network} will disconnect, and its settings are kept. Log in again to reconnect.
  public static func logOutMessage(network: String) -> LocalizedStringResource {
    LocalizedStringResource("logOutMessage", defaultValue: "\(network)", bundle: bundle)
  }

  /// Log out of {network}?
  public static func logOutTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("logOutTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// {count, plural, one {# network connected} other {# networks connected}}
  public static func menuBarConnected(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("menuBarConnected", defaultValue: "\(count)", bundle: bundle)
  }

  /// {count, plural, one {# network connected} other {# networks connected}}, {attention, plural, one {# needs attention} other {# need attention}}
  public static func menuBarConnectedAttention(count: Int, attention: Int) -> LocalizedStringResource {
    LocalizedStringResource("menuBarConnectedAttention", defaultValue: "\(count)\(attention)", bundle: bundle)
  }

  /// Check for Updates Automatically
  public static var menuCheckAutomatically: LocalizedStringResource {
    LocalizedStringResource("menuCheckAutomatically", defaultValue: "", bundle: bundle)
  }

  /// Check for Updates…
  public static var menuCheckForUpdates: LocalizedStringResource {
    LocalizedStringResource("menuCheckForUpdates", defaultValue: "", bundle: bundle)
  }

  /// It has to look like 10.200.0.5/24.
  public static var mistakeAddress: LocalizedStringResource {
    LocalizedStringResource("mistakeAddress", defaultValue: "", bundle: bundle)
  }

  /// The number after the slash has to be from 8 to 31.
  public static var mistakeAddressPrefix: LocalizedStringResource {
    LocalizedStringResource("mistakeAddressPrefix", defaultValue: "", bundle: bundle)
  }

  /// Polynet uses this range itself. Choose another one.
  public static var mistakeAddressTaken: LocalizedStringResource {
    LocalizedStringResource("mistakeAddressTaken", defaultValue: "", bundle: bundle)
  }

  /// No device can have this address. Choose another one.
  public static var mistakeAddressUnusable: LocalizedStringResource {
    LocalizedStringResource("mistakeAddressUnusable", defaultValue: "", bundle: bundle)
  }

  /// It has to look like https://hs.example.com.
  public static var mistakeControlServer: LocalizedStringResource {
    LocalizedStringResource("mistakeControlServer", defaultValue: "", bundle: bundle)
  }

  /// Use only letters, digits and hyphens.
  public static var mistakeHostNameCharacters: LocalizedStringResource {
    LocalizedStringResource("mistakeHostNameCharacters", defaultValue: "", bundle: bundle)
  }

  /// It cannot start or end with a hyphen.
  public static var mistakeHyphen: LocalizedStringResource {
    LocalizedStringResource("mistakeHyphen", defaultValue: "", bundle: bundle)
  }

  /// Fill this in.
  public static var mistakeMissing: LocalizedStringResource {
    LocalizedStringResource("mistakeMissing", defaultValue: "", bundle: bundle)
  }

  /// This name cannot be used.
  public static var mistakeName: LocalizedStringResource {
    LocalizedStringResource("mistakeName", defaultValue: "", bundle: bundle)
  }

  /// Use only small letters, digits and hyphens.
  public static var mistakeNameCharacters: LocalizedStringResource {
    LocalizedStringResource("mistakeNameCharacters", defaultValue: "", bundle: bundle)
  }

  /// A control server or node has a domain that ends in .{name}. Choose another name.
  public static func mistakeNameHidesServer(name: String) -> LocalizedStringResource {
    LocalizedStringResource("mistakeNameHidesServer", defaultValue: "\(name)", bundle: bundle)
  }

  /// {name} is a public domain or has a special meaning. Choose another name, such as my-{name}.
  public static func mistakeNameReserved(name: String) -> LocalizedStringResource {
    LocalizedStringResource("mistakeNameReserved", defaultValue: "\(name)", bundle: bundle)
  }

  /// It has to look like tcp://node.example.com:11010.
  public static var mistakeNode: LocalizedStringResource {
    LocalizedStringResource("mistakeNode", defaultValue: "", bundle: bundle)
  }

  /// This node is already there.
  public static var mistakeNodeDuplicate: LocalizedStringResource {
    LocalizedStringResource("mistakeNodeDuplicate", defaultValue: "", bundle: bundle)
  }

  /// Names that end in .{network} lead to the devices in {network}, so this server could not be found.
  public static func mistakeServerInNetwork(network: String) -> LocalizedStringResource {
    LocalizedStringResource("mistakeServerInNetwork", defaultValue: "\(network)", bundle: bundle)
  }

  /// {count, plural, one {It can have at most # character.} other {It can have at most # characters.}}
  public static func mistakeTooLong(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("mistakeTooLong", defaultValue: "\(count)", bundle: bundle)
  }

  /// More
  public static var moreActions: LocalizedStringResource {
    LocalizedStringResource("moreActions", defaultValue: "", bundle: bundle)
  }

  /// Check the node addresses, the network name and the password.
  public static var networkCannotConnectEasyTier: LocalizedStringResource {
    LocalizedStringResource("networkCannotConnectEasyTier", defaultValue: "", bundle: bundle)
  }

  /// Check the internet connection and the address of the control server.
  public static var networkCannotConnectTailscale: LocalizedStringResource {
    LocalizedStringResource("networkCannotConnectTailscale", defaultValue: "", bundle: bundle)
  }

  /// Cannot Connect to {network}
  public static func networkCannotConnectTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("networkCannotConnectTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// Its devices appear here once it is connected.
  public static var networkConnectingMessage: LocalizedStringResource {
    LocalizedStringResource("networkConnectingMessage", defaultValue: "", bundle: bundle)
  }

  /// Connecting to {network}
  public static func networkConnectingTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("networkConnectingTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// Devices
  public static var networkDevices: LocalizedStringResource {
    LocalizedStringResource("networkDevices", defaultValue: "", bundle: bundle)
  }

  /// Connect to {network}
  public static func networkEnabled(network: String) -> LocalizedStringResource {
    LocalizedStringResource("networkEnabled", defaultValue: "\(network)", bundle: bundle)
  }

  /// A proxy on this Mac or on the router gives {host} the made-up address {address}. Exclude this domain from its fake IPs.
  public static func networkFakeIPMessage(host: String, address: String) -> LocalizedStringResource {
    LocalizedStringResource("networkFakeIPMessage", defaultValue: "\(host)\(address)", bundle: bundle)
  }

  /// Let devices in the network reach this Mac
  public static var networkInbound: LocalizedStringResource {
    LocalizedStringResource("networkInbound", defaultValue: "", bundle: bundle)
  }

  /// No access control: if this is on, every device in the network can reach this Mac
  public static var networkInboundEasyTierOff: LocalizedStringResource {
    LocalizedStringResource("networkInboundEasyTierOff", defaultValue: "", bundle: bundle)
  }

  /// EasyTier has no access control: every device in the network can reach this Mac
  public static var networkInboundEasyTierOn: LocalizedStringResource {
    LocalizedStringResource("networkInboundEasyTierOn", defaultValue: "", bundle: bundle)
  }

  /// The tailnet's access rules still apply
  public static var networkInboundTailscale: LocalizedStringResource {
    LocalizedStringResource("networkInboundTailscale", defaultValue: "", bundle: bundle)
  }

  /// Reachable LANs
  public static var networkLANs: LocalizedStringResource {
    LocalizedStringResource("networkLANs", defaultValue: "", bundle: bundle)
  }

  /// Log In in Browser
  public static var networkLogIn: LocalizedStringResource {
    LocalizedStringResource("networkLogIn", defaultValue: "", bundle: bundle)
  }

  /// Log in again in the browser, and it connects by itself. Your other networks are not affected.
  public static var networkLoginExpiredMessage: LocalizedStringResource {
    LocalizedStringResource("networkLoginExpiredMessage", defaultValue: "", bundle: bundle)
  }

  /// Login No Longer Valid
  public static var networkLoginExpiredTitle: LocalizedStringResource {
    LocalizedStringResource("networkLoginExpiredTitle", defaultValue: "", bundle: bundle)
  }

  /// The control server did not accept the login. Try again; your other networks are not affected.
  public static var networkLoginFailedMessage: LocalizedStringResource {
    LocalizedStringResource("networkLoginFailedMessage", defaultValue: "", bundle: bundle)
  }

  /// Login Failed
  public static var networkLoginFailedTitle: LocalizedStringResource {
    LocalizedStringResource("networkLoginFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Off
  public static var networkMagicDNSOff: LocalizedStringResource {
    LocalizedStringResource("networkMagicDNSOff", defaultValue: "", bundle: bundle)
  }

  /// You are logged in. It connects as soon as an admin approves this Mac.
  public static var networkNeedsApprovalMessage: LocalizedStringResource {
    LocalizedStringResource("networkNeedsApprovalMessage", defaultValue: "", bundle: bundle)
  }

  /// Waiting for Approval
  public static var networkNeedsApprovalTitle: LocalizedStringResource {
    LocalizedStringResource("networkNeedsApprovalTitle", defaultValue: "", bundle: bundle)
  }

  /// It connects by itself after you log in. Your other networks are not affected.
  public static var networkNeedsLoginMessage: LocalizedStringResource {
    LocalizedStringResource("networkNeedsLoginMessage", defaultValue: "", bundle: bundle)
  }

  /// Login Needed
  public static var networkNeedsLoginTitle: LocalizedStringResource {
    LocalizedStringResource("networkNeedsLoginTitle", defaultValue: "", bundle: bundle)
  }

  /// No other devices in this network
  public static var networkNoDevices: LocalizedStringResource {
    LocalizedStringResource("networkNoDevices", defaultValue: "", bundle: bundle)
  }

  /// Its settings are kept. Turn on the switch at the top right to connect again.
  public static var networkPausedMessage: LocalizedStringResource {
    LocalizedStringResource("networkPausedMessage", defaultValue: "", bundle: bundle)
  }

  /// {network} Is Paused
  public static func networkPausedTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("networkPausedTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// Direct connections to devices may still work. Others may be interrupted.
  public static var networkServersLost: LocalizedStringResource {
    LocalizedStringResource("networkServersLost", defaultValue: "", bundle: bundle)
  }

  /// Check the settings of this network.
  public static var networkStartFailedMessage: LocalizedStringResource {
    LocalizedStringResource("networkStartFailedMessage", defaultValue: "", bundle: bundle)
  }

  /// {network} Failed to Start
  public static func networkStartFailedTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("networkStartFailedTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// This Mac {address}
  public static func networkThisMac(address: String) -> LocalizedStringResource {
    LocalizedStringResource("networkThisMac", defaultValue: "\(address)", bundle: bundle)
  }

  /// Your networks reconnect as soon as it is back online.
  public static var offlineMessage: LocalizedStringResource {
    LocalizedStringResource("offlineMessage", defaultValue: "", bundle: bundle)
  }

  /// This Mac Is Offline
  public static var offlineTitle: LocalizedStringResource {
    LocalizedStringResource("offlineTitle", defaultValue: "", bundle: bundle)
  }

  /// OK
  public static var ok: LocalizedStringResource {
    LocalizedStringResource("ok", defaultValue: "", bundle: bundle)
  }

  /// Open System Settings…
  public static var openSystemSettings: LocalizedStringResource {
    LocalizedStringResource("openSystemSettings", defaultValue: "", bundle: bundle)
  }

  /// All Networks Are Paused
  public static var overviewAllPaused: LocalizedStringResource {
    LocalizedStringResource("overviewAllPaused", defaultValue: "", bundle: bundle)
  }

  /// Their settings are kept. Turn one on to connect again.
  public static var overviewAllPausedMessage: LocalizedStringResource {
    LocalizedStringResource("overviewAllPausedMessage", defaultValue: "", bundle: bundle)
  }

  /// {network} cannot connect
  public static func overviewCannotConnect(network: String) -> LocalizedStringResource {
    LocalizedStringResource("overviewCannotConnect", defaultValue: "\(network)", bundle: bundle)
  }

  /// {count, plural, one {# Network Connected} other {# Networks Connected}}
  public static func overviewConnected(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("overviewConnected", defaultValue: "\(count)", bundle: bundle)
  }

  /// Connecting
  public static var overviewConnecting: LocalizedStringResource {
    LocalizedStringResource("overviewConnecting", defaultValue: "", bundle: bundle)
  }

  /// {online, plural, one {# device online} other {# devices online}}
  public static func overviewDevices(online: Int) -> LocalizedStringResource {
    LocalizedStringResource("overviewDevices", defaultValue: "\(online)", bundle: bundle)
  }

  /// {online, plural, one {# device online} other {# devices online}}, {offline, plural, one {# offline} other {# offline}}
  public static func overviewDevicesOffline(online: Int, offline: Int) -> LocalizedStringResource {
    LocalizedStringResource("overviewDevicesOffline", defaultValue: "\(online)\(offline)", bundle: bundle)
  }

  /// {online, plural, one {# device online} other {# devices online}}, {network} is paused
  public static func overviewDevicesPaused(online: Int, network: String) -> LocalizedStringResource {
    LocalizedStringResource("overviewDevicesPaused", defaultValue: "\(online)\(network)", bundle: bundle)
  }

  /// {online, plural, one {# device online} other {# devices online}}, {count, plural, one {# network} other {# networks}} paused
  public static func overviewDevicesSeveralPaused(online: Int, count: Int) -> LocalizedStringResource {
    LocalizedStringResource("overviewDevicesSeveralPaused", defaultValue: "\(online)\(count)", bundle: bundle)
  }

  /// {network} failed to start
  public static func overviewFailed(network: String) -> LocalizedStringResource {
    LocalizedStringResource("overviewFailed", defaultValue: "\(network)", bundle: bundle)
  }

  /// {network} needs a new login
  public static func overviewLoginExpired(network: String) -> LocalizedStringResource {
    LocalizedStringResource("overviewLoginExpired", defaultValue: "\(network)", bundle: bundle)
  }

  /// {network} is waiting for approval
  public static func overviewNeedsApproval(network: String) -> LocalizedStringResource {
    LocalizedStringResource("overviewNeedsApproval", defaultValue: "\(network)", bundle: bundle)
  }

  /// {network} needs a login
  public static func overviewNeedsLogin(network: String) -> LocalizedStringResource {
    LocalizedStringResource("overviewNeedsLogin", defaultValue: "\(network)", bundle: bundle)
  }

  /// No Networks Connected
  public static var overviewNoneConnected: LocalizedStringResource {
    LocalizedStringResource("overviewNoneConnected", defaultValue: "", bundle: bundle)
  }

  /// {count, plural, one {# network needs} other {# networks need}} attention
  public static func overviewSeveralTroubles(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("overviewSeveralTroubles", defaultValue: "\(count)", bundle: bundle)
  }

  /// Reconnecting
  public static var overviewUpdating: LocalizedStringResource {
    LocalizedStringResource("overviewUpdating", defaultValue: "", bundle: bundle)
  }

  /// Your networks are back as soon as the background service is updated
  public static var overviewUpdatingMessage: LocalizedStringResource {
    LocalizedStringResource("overviewUpdatingMessage", defaultValue: "", bundle: bundle)
  }

  /// Log In
  public static var panelLogIn: LocalizedStringResource {
    LocalizedStringResource("panelLogIn", defaultValue: "", bundle: bundle)
  }

  /// Log in to {network}
  public static func panelLogInTo(network: String) -> LocalizedStringResource {
    LocalizedStringResource("panelLogInTo", defaultValue: "\(network)", bundle: bundle)
  }

  /// {kind} · {online, plural, one {# device online} other {# devices online}}
  public static func panelNetworkConnected(kind: String, online: Int) -> LocalizedStringResource {
    LocalizedStringResource("panelNetworkConnected", defaultValue: "\(kind)\(online)", bundle: bundle)
  }

  /// Paused, settings are kept
  public static var panelNetworkPaused: LocalizedStringResource {
    LocalizedStringResource("panelNetworkPaused", defaultValue: "", bundle: bundle)
  }

  /// Open Main Window
  public static var panelOpenWindow: LocalizedStringResource {
    LocalizedStringResource("panelOpenWindow", defaultValue: "", bundle: bundle)
  }

  /// Search devices by name or address
  public static var panelSearch: LocalizedStringResource {
    LocalizedStringResource("panelSearch", defaultValue: "", bundle: bundle)
  }

  /// Polynet is damaged or was changed, so it did not run.
  public static var problemAppChanged: LocalizedStringResource {
    LocalizedStringResource("problemAppChanged", defaultValue: "", bundle: bundle)
  }

  /// Download Polynet again.
  public static var problemAppChangedAdvice: LocalizedStringResource {
    LocalizedStringResource("problemAppChangedAdvice", defaultValue: "", bundle: bundle)
  }

  /// The configuration file has the same value twice: {field}.
  public static func problemConfigDuplicate(field: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigDuplicate", defaultValue: "\(field)", bundle: bundle)
  }

  /// The configuration file has a value that is not valid: {field}.
  public static func problemConfigInvalid(field: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigInvalid", defaultValue: "\(field)", bundle: bundle)
  }

  /// The configuration file has to say either Tailscale or EasyTier for {field}. To change it, remove the network and join it again.
  public static func problemConfigKind(field: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigKind", defaultValue: "\(field)", bundle: bundle)
  }

  /// The configuration file lacks a value: {field}.
  public static func problemConfigMissing(field: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigMissing", defaultValue: "\(field)", bundle: bundle)
  }

  /// The configuration file has a network name that cannot be used: {field}.
  public static func problemConfigName(field: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigName", defaultValue: "\(field)", bundle: bundle)
  }

  /// The configuration file cannot be read: {detail}
  public static func problemConfigSyntax(detail: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigSyntax", defaultValue: "\(detail)", bundle: bundle)
  }

  /// The configuration file has a setting that does not exist: {field}.
  public static func problemConfigUnknownField(field: String) -> LocalizedStringResource {
    LocalizedStringResource("problemConfigUnknownField", defaultValue: "\(field)", bundle: bundle)
  }

  /// Could not delete {path}. You can delete it yourself.
  public static func problemDataNotDeleted(path: String) -> LocalizedStringResource {
    LocalizedStringResource("problemDataNotDeleted", defaultValue: "\(path)", bundle: bundle)
  }

  /// Details
  public static var problemDetails: LocalizedStringResource {
    LocalizedStringResource("problemDetails", defaultValue: "", bundle: bundle)
  }

  /// This Mac is still in the device list of {networks}. Remove it in the admin console: login.tailscale.com for Tailscale, or your own server for Headscale.
  public static func problemDeviceNotRemoved(networks: String) -> LocalizedStringResource {
    LocalizedStringResource("problemDeviceNotRemoved", defaultValue: "\(networks)", bundle: bundle)
  }

  /// This Mac may still be in the device lists of your tailnets. Remove it in the admin console: login.tailscale.com for Tailscale, or your own server for Headscale.
  public static var problemDeviceNotRemovedUnknown: LocalizedStringResource {
    LocalizedStringResource("problemDeviceNotRemovedUnknown", defaultValue: "", bundle: bundle)
  }

  /// Something went wrong during the installation.
  public static var problemInstallFailed: LocalizedStringResource {
    LocalizedStringResource("problemInstallFailed", defaultValue: "", bundle: bundle)
  }

  /// The control server refused the login.
  public static var problemLoginFailed: LocalizedStringResource {
    LocalizedStringResource("problemLoginFailed", defaultValue: "", bundle: bundle)
  }

  /// {network} is an EasyTier network, which has no login.
  public static func problemLoginNotSupported(network: String) -> LocalizedStringResource {
    LocalizedStringResource("problemLoginNotSupported", defaultValue: "\(network)", bundle: bundle)
  }

  /// Polynet did not get an administrator’s permission.
  public static var problemNeedsRoot: LocalizedStringResource {
    LocalizedStringResource("problemNeedsRoot", defaultValue: "", bundle: bundle)
  }

  /// The name {network} is already in use.
  public static func problemNetworkExists(network: String) -> LocalizedStringResource {
    LocalizedStringResource("problemNetworkExists", defaultValue: "\(network)", bundle: bundle)
  }

  /// {network} is not connected.
  public static func problemNetworkNotConnected(network: String) -> LocalizedStringResource {
    LocalizedStringResource("problemNetworkNotConnected", defaultValue: "\(network)", bundle: bundle)
  }

  /// {network} is not there any more. It may have been removed.
  public static func problemNetworkNotFound(network: String) -> LocalizedStringResource {
    LocalizedStringResource("problemNetworkNotFound", defaultValue: "\(network)", bundle: bundle)
  }

  /// {network} is paused. Turn it on first.
  public static func problemNetworkPaused(network: String) -> LocalizedStringResource {
    LocalizedStringResource("problemNetworkPaused", defaultValue: "\(network)", bundle: bundle)
  }

  /// The new version did not start.
  public static var problemNewVersionNotStarted: LocalizedStringResource {
    LocalizedStringResource("problemNewVersionNotStarted", defaultValue: "", bundle: bundle)
  }

  /// The operation ended unexpectedly.
  public static var problemNoResult: LocalizedStringResource {
    LocalizedStringResource("problemNoResult", defaultValue: "", bundle: bundle)
  }

  /// The background service is installed, but the account {user} could not be allowed to use it. Try again.
  public static func problemOperatorNotAdded(user: String) -> LocalizedStringResource {
    LocalizedStringResource("problemOperatorNotAdded", defaultValue: "\(user)", bundle: bundle)
  }

  /// Another Polynet daemon is running that the system did not start. Quit it first.
  public static var problemOtherDaemon: LocalizedStringResource {
    LocalizedStringResource("problemOtherDaemon", defaultValue: "", bundle: bundle)
  }

  /// Another program is installing, updating or uninstalling Polynet. Try again later.
  public static var problemServiceBusy: LocalizedStringResource {
    LocalizedStringResource("problemServiceBusy", defaultValue: "", bundle: bundle)
  }

  /// The background service is not installed.
  public static var problemServiceNotInstalled: LocalizedStringResource {
    LocalizedStringResource("problemServiceNotInstalled", defaultValue: "", bundle: bundle)
  }

  /// It was started but did not answer.
  public static var problemServiceNotStarted: LocalizedStringResource {
    LocalizedStringResource("problemServiceNotStarted", defaultValue: "", bundle: bundle)
  }

  /// The system did not accept the background service. It may be turned off.
  public static var problemServiceRefused: LocalizedStringResource {
    LocalizedStringResource("problemServiceRefused", defaultValue: "", bundle: bundle)
  }

  /// Look for Polynet in System Settings > General > Login Items & Extensions.
  public static var problemServiceRefusedAdvice: LocalizedStringResource {
    LocalizedStringResource("problemServiceRefusedAdvice", defaultValue: "", bundle: bundle)
  }

  /// Something went wrong while starting it.
  public static var problemServiceStartFailed: LocalizedStringResource {
    LocalizedStringResource("problemServiceStartFailed", defaultValue: "", bundle: bundle)
  }

  /// {network} could not start: {detail}
  public static func problemStartFailed(network: String, detail: String) -> LocalizedStringResource {
    LocalizedStringResource("problemStartFailed", defaultValue: "\(network)\(detail)", bundle: bundle)
  }

  /// Something went wrong while uninstalling.
  public static var problemUninstallFailed: LocalizedStringResource {
    LocalizedStringResource("problemUninstallFailed", defaultValue: "", bundle: bundle)
  }

  /// Something went wrong during the update.
  public static var problemUpdateFailed: LocalizedStringResource {
    LocalizedStringResource("problemUpdateFailed", defaultValue: "", bundle: bundle)
  }

  /// The update was interrupted, perhaps because the Mac was turned off.
  public static var problemUpdateInterrupted: LocalizedStringResource {
    LocalizedStringResource("problemUpdateInterrupted", defaultValue: "", bundle: bundle)
  }

  /// There is no account {user} on this Mac.
  public static func problemUserNotFound(user: String) -> LocalizedStringResource {
    LocalizedStringResource("problemUserNotFound", defaultValue: "\(user)", bundle: bundle)
  }

  /// Quit
  public static var quit: LocalizedStringResource {
    LocalizedStringResource("quit", defaultValue: "", bundle: bundle)
  }

  /// Amsterdam
  public static var regionAmsterdam: LocalizedStringResource {
    LocalizedStringResource("regionAmsterdam", defaultValue: "", bundle: bundle)
  }

  /// Ashburn
  public static var regionAshburn: LocalizedStringResource {
    LocalizedStringResource("regionAshburn", defaultValue: "", bundle: bundle)
  }

  /// Chicago
  public static var regionChicago: LocalizedStringResource {
    LocalizedStringResource("regionChicago", defaultValue: "", bundle: bundle)
  }

  /// Dallas
  public static var regionDallas: LocalizedStringResource {
    LocalizedStringResource("regionDallas", defaultValue: "", bundle: bundle)
  }

  /// Denver
  public static var regionDenver: LocalizedStringResource {
    LocalizedStringResource("regionDenver", defaultValue: "", bundle: bundle)
  }

  /// Dubai
  public static var regionDubai: LocalizedStringResource {
    LocalizedStringResource("regionDubai", defaultValue: "", bundle: bundle)
  }

  /// Frankfurt
  public static var regionFrankfurt: LocalizedStringResource {
    LocalizedStringResource("regionFrankfurt", defaultValue: "", bundle: bundle)
  }

  /// Helsinki
  public static var regionHelsinki: LocalizedStringResource {
    LocalizedStringResource("regionHelsinki", defaultValue: "", bundle: bundle)
  }

  /// Hong Kong
  public static var regionHongKong: LocalizedStringResource {
    LocalizedStringResource("regionHongKong", defaultValue: "", bundle: bundle)
  }

  /// Johannesburg
  public static var regionJohannesburg: LocalizedStringResource {
    LocalizedStringResource("regionJohannesburg", defaultValue: "", bundle: bundle)
  }

  /// London
  public static var regionLondon: LocalizedStringResource {
    LocalizedStringResource("regionLondon", defaultValue: "", bundle: bundle)
  }

  /// Los Angeles
  public static var regionLosAngeles: LocalizedStringResource {
    LocalizedStringResource("regionLosAngeles", defaultValue: "", bundle: bundle)
  }

  /// Madrid
  public static var regionMadrid: LocalizedStringResource {
    LocalizedStringResource("regionMadrid", defaultValue: "", bundle: bundle)
  }

  /// Miami
  public static var regionMiami: LocalizedStringResource {
    LocalizedStringResource("regionMiami", defaultValue: "", bundle: bundle)
  }

  /// Mumbai
  public static var regionMumbai: LocalizedStringResource {
    LocalizedStringResource("regionMumbai", defaultValue: "", bundle: bundle)
  }

  /// Nairobi
  public static var regionNairobi: LocalizedStringResource {
    LocalizedStringResource("regionNairobi", defaultValue: "", bundle: bundle)
  }

  /// New York City
  public static var regionNewYorkCity: LocalizedStringResource {
    LocalizedStringResource("regionNewYorkCity", defaultValue: "", bundle: bundle)
  }

  /// Nuremberg
  public static var regionNuremberg: LocalizedStringResource {
    LocalizedStringResource("regionNuremberg", defaultValue: "", bundle: bundle)
  }

  /// Paris
  public static var regionParis: LocalizedStringResource {
    LocalizedStringResource("regionParis", defaultValue: "", bundle: bundle)
  }

  /// San Francisco
  public static var regionSanFrancisco: LocalizedStringResource {
    LocalizedStringResource("regionSanFrancisco", defaultValue: "", bundle: bundle)
  }

  /// São Paulo
  public static var regionSaoPaulo: LocalizedStringResource {
    LocalizedStringResource("regionSaoPaulo", defaultValue: "", bundle: bundle)
  }

  /// Seattle
  public static var regionSeattle: LocalizedStringResource {
    LocalizedStringResource("regionSeattle", defaultValue: "", bundle: bundle)
  }

  /// Singapore
  public static var regionSingapore: LocalizedStringResource {
    LocalizedStringResource("regionSingapore", defaultValue: "", bundle: bundle)
  }

  /// Sydney
  public static var regionSydney: LocalizedStringResource {
    LocalizedStringResource("regionSydney", defaultValue: "", bundle: bundle)
  }

  /// Tokyo
  public static var regionTokyo: LocalizedStringResource {
    LocalizedStringResource("regionTokyo", defaultValue: "", bundle: bundle)
  }

  /// Toronto
  public static var regionToronto: LocalizedStringResource {
    LocalizedStringResource("regionToronto", defaultValue: "", bundle: bundle)
  }

  /// Warsaw
  public static var regionWarsaw: LocalizedStringResource {
    LocalizedStringResource("regionWarsaw", defaultValue: "", bundle: bundle)
  }

  /// There is no direct path, so data goes through another device in the network and latency may be higher. A direct connection is used as soon as possible.
  public static var relayNoteAnother: LocalizedStringResource {
    LocalizedStringResource("relayNoteAnother", defaultValue: "", bundle: bundle)
  }

  /// There is no direct path, so data goes through another device in the network and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.
  public static var relayNoteAnotherEncrypted: LocalizedStringResource {
    LocalizedStringResource("relayNoteAnotherEncrypted", defaultValue: "", bundle: bundle)
  }

  /// There is no direct path, so data goes through {device} in the same network and latency may be higher. A direct connection is used as soon as possible.
  public static func relayNoteDevice(device: String) -> LocalizedStringResource {
    LocalizedStringResource("relayNoteDevice", defaultValue: "\(device)", bundle: bundle)
  }

  /// There is no direct path, so data goes through {device} in the same network and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.
  public static func relayNoteDeviceEncrypted(device: String) -> LocalizedStringResource {
    LocalizedStringResource("relayNoteDeviceEncrypted", defaultValue: "\(device)", bundle: bundle)
  }

  /// There is no direct path, so data goes through a relay server and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.
  public static var relayNoteServer: LocalizedStringResource {
    LocalizedStringResource("relayNoteServer", defaultValue: "", bundle: bundle)
  }

  /// There is no direct path, so data goes through a relay and latency may be higher. A direct connection is used as soon as possible.
  public static var relayNoteUnknown: LocalizedStringResource {
    LocalizedStringResource("relayNoteUnknown", defaultValue: "", bundle: bundle)
  }

  /// There is no direct path, so data goes through a relay and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.
  public static var relayNoteUnknownEncrypted: LocalizedStringResource {
    LocalizedStringResource("relayNoteUnknownEncrypted", defaultValue: "", bundle: bundle)
  }

  /// Remove
  public static var remove: LocalizedStringResource {
    LocalizedStringResource("remove", defaultValue: "", bundle: bundle)
  }

  /// This deletes the settings of this network. To join again, you need its name and password.
  public static var removeEasyTierMessage: LocalizedStringResource {
    LocalizedStringResource("removeEasyTierMessage", defaultValue: "", bundle: bundle)
  }

  /// Remove Network…
  public static var removeNetwork: LocalizedStringResource {
    LocalizedStringResource("removeNetwork", defaultValue: "", bundle: bundle)
  }

  /// This deletes the settings and the login of this network. To join again, you have to log in.
  public static var removePausedMessage: LocalizedStringResource {
    LocalizedStringResource("removePausedMessage", defaultValue: "", bundle: bundle)
  }

  /// This logs out and deletes the settings of this network. To join again, you have to log in.
  public static var removeTailscaleMessage: LocalizedStringResource {
    LocalizedStringResource("removeTailscaleMessage", defaultValue: "", bundle: bundle)
  }

  /// Remove {network}?
  public static func removeTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("removeTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// Try Again
  public static var retry: LocalizedStringResource {
    LocalizedStringResource("retry", defaultValue: "", bundle: bundle)
  }

  /// Save
  public static var save: LocalizedStringResource {
    LocalizedStringResource("save", defaultValue: "", bundle: bundle)
  }

  /// Try again in a moment.
  public static var searchFailedMessage: LocalizedStringResource {
    LocalizedStringResource("searchFailedMessage", defaultValue: "", bundle: bundle)
  }

  /// Could Not Look This Up
  public static var searchFailedTitle: LocalizedStringResource {
    LocalizedStringResource("searchFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Check the name or the address.
  public static var searchNothingMessage: LocalizedStringResource {
    LocalizedStringResource("searchNothingMessage", defaultValue: "", bundle: bundle)
  }

  /// No Device Found
  public static var searchNothingTitle: LocalizedStringResource {
    LocalizedStringResource("searchNothingTitle", defaultValue: "", bundle: bundle)
  }

  /// Cannot Read the Network Status
  public static var serviceFailedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Cannot Install the Background Service
  public static var serviceInstallFailedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceInstallFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Polynet joins your network when it is done.
  public static var serviceInstallingMessage: LocalizedStringResource {
    LocalizedStringResource("serviceInstallingMessage", defaultValue: "", bundle: bundle)
  }

  /// Installing the Background Service
  public static var serviceInstallingTitle: LocalizedStringResource {
    LocalizedStringResource("serviceInstallingTitle", defaultValue: "", bundle: bundle)
  }

  /// Polynet continues by itself once the file is fixed.
  public static var serviceMisconfiguredAdvice: LocalizedStringResource {
    LocalizedStringResource("serviceMisconfiguredAdvice", defaultValue: "", bundle: bundle)
  }

  /// {count, plural, one {There is # more error.} other {There are # more errors.}}
  public static func serviceMisconfiguredMore(count: Int) -> LocalizedStringResource {
    LocalizedStringResource("serviceMisconfiguredMore", defaultValue: "\(count)", bundle: bundle)
  }

  /// Configuration File Has Errors
  public static var serviceMisconfiguredTitle: LocalizedStringResource {
    LocalizedStringResource("serviceMisconfiguredTitle", defaultValue: "", bundle: bundle)
  }

  /// Ask an administrator to run this command in Terminal:
  public static var serviceNotAllowedAdvice: LocalizedStringResource {
    LocalizedStringResource("serviceNotAllowedAdvice", defaultValue: "", bundle: bundle)
  }

  /// Your account on this Mac is not an administrator.
  public static var serviceNotAllowedMessage: LocalizedStringResource {
    LocalizedStringResource("serviceNotAllowedMessage", defaultValue: "", bundle: bundle)
  }

  /// Ask an administrator to add it to the operators in the configuration file.
  public static var serviceNotAllowedOperators: LocalizedStringResource {
    LocalizedStringResource("serviceNotAllowedOperators", defaultValue: "", bundle: bundle)
  }

  /// Administrator Approval Needed
  public static var serviceNotAllowedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceNotAllowedTitle", defaultValue: "", bundle: bundle)
  }

  /// The background service is too old to show your networks.
  public static var serviceOutdatedMessage: LocalizedStringResource {
    LocalizedStringResource("serviceOutdatedMessage", defaultValue: "", bundle: bundle)
  }

  /// Connected networks keep working. They disconnect briefly during the update.
  public static var serviceOutdatedNetworks: LocalizedStringResource {
    LocalizedStringResource("serviceOutdatedNetworks", defaultValue: "", bundle: bundle)
  }

  /// Background Service Update Needed
  public static var serviceOutdatedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceOutdatedTitle", defaultValue: "", bundle: bundle)
  }

  /// Retry…
  public static var serviceRetry: LocalizedStringResource {
    LocalizedStringResource("serviceRetry", defaultValue: "", bundle: bundle)
  }

  /// Start
  public static var serviceStart: LocalizedStringResource {
    LocalizedStringResource("serviceStart", defaultValue: "", bundle: bundle)
  }

  /// Cannot Start the Background Service
  public static var serviceStartFailedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceStartFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Your networks reconnect when it is done.
  public static var serviceStartingMessage: LocalizedStringResource {
    LocalizedStringResource("serviceStartingMessage", defaultValue: "", bundle: bundle)
  }

  /// Starting the Background Service
  public static var serviceStartingTitle: LocalizedStringResource {
    LocalizedStringResource("serviceStartingTitle", defaultValue: "", bundle: bundle)
  }

  /// All networks are disconnected. Starting the service takes an administrator’s password.
  public static var serviceStoppedMessage: LocalizedStringResource {
    LocalizedStringResource("serviceStoppedMessage", defaultValue: "", bundle: bundle)
  }

  /// Background Service Not Running
  public static var serviceStoppedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceStoppedTitle", defaultValue: "", bundle: bundle)
  }

  /// It is turned off in System Settings
  public static var serviceTurnedOffDetail: LocalizedStringResource {
    LocalizedStringResource("serviceTurnedOffDetail", defaultValue: "", bundle: bundle)
  }

  /// Polynet is turned off in System Settings, under Login Items & Extensions. Once you turn it on, the service starts by itself.
  public static var serviceTurnedOffMessage: LocalizedStringResource {
    LocalizedStringResource("serviceTurnedOffMessage", defaultValue: "", bundle: bundle)
  }

  /// Open Settings…
  public static var serviceTurnedOffOpen: LocalizedStringResource {
    LocalizedStringResource("serviceTurnedOffOpen", defaultValue: "", bundle: bundle)
  }

  /// Won't Start After a Restart
  public static var serviceTurnedOffTitle: LocalizedStringResource {
    LocalizedStringResource("serviceTurnedOffTitle", defaultValue: "", bundle: bundle)
  }

  /// Update…
  public static var serviceUpdate: LocalizedStringResource {
    LocalizedStringResource("serviceUpdate", defaultValue: "", bundle: bundle)
  }

  /// Networks disconnect briefly during the update
  public static var serviceUpdateDetail: LocalizedStringResource {
    LocalizedStringResource("serviceUpdateDetail", defaultValue: "", bundle: bundle)
  }

  /// The last update did not work
  public static var serviceUpdateFailedBefore: LocalizedStringResource {
    LocalizedStringResource("serviceUpdateFailedBefore", defaultValue: "", bundle: bundle)
  }

  /// The previous version is still running
  public static var serviceUpdateFailedDetail: LocalizedStringResource {
    LocalizedStringResource("serviceUpdateFailedDetail", defaultValue: "", bundle: bundle)
  }

  /// Service Update Failed
  public static var serviceUpdateFailedTitle: LocalizedStringResource {
    LocalizedStringResource("serviceUpdateFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Service Update Available
  public static var serviceUpdateTitle: LocalizedStringResource {
    LocalizedStringResource("serviceUpdateTitle", defaultValue: "", bundle: bundle)
  }

  /// Networks reconnect when it is done
  public static var serviceUpdatingDetail: LocalizedStringResource {
    LocalizedStringResource("serviceUpdatingDetail", defaultValue: "", bundle: bundle)
  }

  /// Your networks reconnect when it is done.
  public static var serviceUpdatingMessage: LocalizedStringResource {
    LocalizedStringResource("serviceUpdatingMessage", defaultValue: "", bundle: bundle)
  }

  /// Updating the Service
  public static var serviceUpdatingTitle: LocalizedStringResource {
    LocalizedStringResource("serviceUpdatingTitle", defaultValue: "", bundle: bundle)
  }

  /// Saving reconnects this network. The others are not affected.
  public static var settingsNote: LocalizedStringResource {
    LocalizedStringResource("settingsNote", defaultValue: "", bundle: bundle)
  }

  /// Settings of {network}
  public static func settingsTitle(network: String) -> LocalizedStringResource {
    LocalizedStringResource("settingsTitle", defaultValue: "\(network)", bundle: bundle)
  }

  /// Show in Finder
  public static var showInFinder: LocalizedStringResource {
    LocalizedStringResource("showInFinder", defaultValue: "", bundle: bundle)
  }

  /// Devices
  public static var sidebarDevices: LocalizedStringResource {
    LocalizedStringResource("sidebarDevices", defaultValue: "", bundle: bundle)
  }

  /// Networks
  public static var sidebarNetworks: LocalizedStringResource {
    LocalizedStringResource("sidebarNetworks", defaultValue: "", bundle: bundle)
  }

  /// Overview
  public static var sidebarOverview: LocalizedStringResource {
    LocalizedStringResource("sidebarOverview", defaultValue: "", bundle: bundle)
  }

  /// ↓ {download} ↑ {upload}
  public static func speeds(download: String, upload: String) -> LocalizedStringResource {
    LocalizedStringResource("speeds", defaultValue: "\(download)\(upload)", bundle: bundle)
  }

  /// The background service does not work now.
  public static var stateFailing: LocalizedStringResource {
    LocalizedStringResource("stateFailing", defaultValue: "", bundle: bundle)
  }

  /// Nothing was installed.
  public static var stateNothingInstalled: LocalizedStringResource {
    LocalizedStringResource("stateNothingInstalled", defaultValue: "", bundle: bundle)
  }

  /// The background service is not installed now.
  public static var stateNotInstalled: LocalizedStringResource {
    LocalizedStringResource("stateNotInstalled", defaultValue: "", bundle: bundle)
  }

  /// The previous version is still running.
  public static var statePreviousRuns: LocalizedStringResource {
    LocalizedStringResource("statePreviousRuns", defaultValue: "", bundle: bundle)
  }

  /// The background service is still running.
  public static var stateRunning: LocalizedStringResource {
    LocalizedStringResource("stateRunning", defaultValue: "", bundle: bundle)
  }

  /// The background service is not running now.
  public static var stateStopped: LocalizedStringResource {
    LocalizedStringResource("stateStopped", defaultValue: "", bundle: bundle)
  }

  /// It is not known whether the background service runs now.
  public static var stateUnknown: LocalizedStringResource {
    LocalizedStringResource("stateUnknown", defaultValue: "", bundle: bundle)
  }

  /// This Mac
  public static var thisMac: LocalizedStringResource {
    LocalizedStringResource("thisMac", defaultValue: "", bundle: bundle)
  }

  /// Download {amount}
  public static func trafficDownload(amount: String) -> LocalizedStringResource {
    LocalizedStringResource("trafficDownload", defaultValue: "\(amount)", bundle: bundle)
  }

  /// 1 hour ago
  public static var trafficHourAgo: LocalizedStringResource {
    LocalizedStringResource("trafficHourAgo", defaultValue: "", bundle: bundle)
  }

  /// No traffic in the last hour
  public static var trafficNone: LocalizedStringResource {
    LocalizedStringResource("trafficNone", defaultValue: "", bundle: bundle)
  }

  /// Now
  public static var trafficNow: LocalizedStringResource {
    LocalizedStringResource("trafficNow", defaultValue: "", bundle: bundle)
  }

  /// In the last hour {download} came in and {upload} went out, at most {highest} in one minute.
  public static func trafficSummary(download: String, upload: String, highest: String) -> LocalizedStringResource {
    LocalizedStringResource("trafficSummary", defaultValue: "\(download)\(upload)\(highest)", bundle: bundle)
  }

  /// Traffic in the Last Hour
  public static var trafficTitle: LocalizedStringResource {
    LocalizedStringResource("trafficTitle", defaultValue: "", bundle: bundle)
  }

  /// Upload {amount}
  public static func trafficUpload(amount: String) -> LocalizedStringResource {
    LocalizedStringResource("trafficUpload", defaultValue: "\(amount)", bundle: bundle)
  }

  /// Uninstall
  public static var uninstall: LocalizedStringResource {
    LocalizedStringResource("uninstall", defaultValue: "", bundle: bundle)
  }

  /// Also delete network settings and logins
  public static var uninstallData: LocalizedStringResource {
    LocalizedStringResource("uninstallData", defaultValue: "", bundle: bundle)
  }

  /// Your network settings and logins are deleted.
  public static var uninstalledDataDeleted: LocalizedStringResource {
    LocalizedStringResource("uninstalledDataDeleted", defaultValue: "", bundle: bundle)
  }

  /// Your network settings and logins are kept.
  public static var uninstalledDataKept: LocalizedStringResource {
    LocalizedStringResource("uninstalledDataKept", defaultValue: "", bundle: bundle)
  }

  /// Polynet Is Uninstalled
  public static var uninstalledTitle: LocalizedStringResource {
    LocalizedStringResource("uninstalledTitle", defaultValue: "", bundle: bundle)
  }

  /// You can move Polynet to the Trash now.
  public static var uninstalledTrash: LocalizedStringResource {
    LocalizedStringResource("uninstalledTrash", defaultValue: "", bundle: bundle)
  }

  /// The background service is being stopped.
  public static var uninstallingMessage: LocalizedStringResource {
    LocalizedStringResource("uninstallingMessage", defaultValue: "", bundle: bundle)
  }

  /// Uninstalling
  public static var uninstallingTitle: LocalizedStringResource {
    LocalizedStringResource("uninstallingTitle", defaultValue: "", bundle: bundle)
  }

  /// All networks disconnect, and the background service and the command line tool are removed.
  public static var uninstallMessage: LocalizedStringResource {
    LocalizedStringResource("uninstallMessage", defaultValue: "", bundle: bundle)
  }

  /// This takes an administrator’s password.
  public static var uninstallPassword: LocalizedStringResource {
    LocalizedStringResource("uninstallPassword", defaultValue: "", bundle: bundle)
  }

  /// Uninstall Polynet?
  public static var uninstallTitle: LocalizedStringResource {
    LocalizedStringResource("uninstallTitle", defaultValue: "", bundle: bundle)
  }

  /// Cannot be reached from this Mac
  public static var unreachableFromThisMac: LocalizedStringResource {
    LocalizedStringResource("unreachableFromThisMac", defaultValue: "", bundle: bundle)
  }

  /// Once a day, on GitHub
  public static var updateAskDetail: LocalizedStringResource {
    LocalizedStringResource("updateAskDetail", defaultValue: "", bundle: bundle)
  }

  /// Don't Check
  public static var updateAskNo: LocalizedStringResource {
    LocalizedStringResource("updateAskNo", defaultValue: "", bundle: bundle)
  }

  /// Check for New Versions?
  public static var updateAskTitle: LocalizedStringResource {
    LocalizedStringResource("updateAskTitle", defaultValue: "", bundle: bundle)
  }

  /// Check
  public static var updateAskYes: LocalizedStringResource {
    LocalizedStringResource("updateAskYes", defaultValue: "", bundle: bundle)
  }

  /// Polynet reopens and networks disconnect briefly
  public static var updateAvailableDetail: LocalizedStringResource {
    LocalizedStringResource("updateAvailableDetail", defaultValue: "", bundle: bundle)
  }

  /// Version {version} Available
  public static func updateAvailableTitle(version: String) -> LocalizedStringResource {
    LocalizedStringResource("updateAvailableTitle", defaultValue: "\(version)", bundle: bundle)
  }

  /// Check your internet connection and try again.
  public static var updateCheckFailedMessage: LocalizedStringResource {
    LocalizedStringResource("updateCheckFailedMessage", defaultValue: "", bundle: bundle)
  }

  /// Could Not Check for Updates
  public static var updateCheckFailedTitle: LocalizedStringResource {
    LocalizedStringResource("updateCheckFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Download…
  public static var updateDownload: LocalizedStringResource {
    LocalizedStringResource("updateDownload", defaultValue: "", bundle: bundle)
  }

  /// Downloading Update
  public static var updateDownloadingTitle: LocalizedStringResource {
    LocalizedStringResource("updateDownloadingTitle", defaultValue: "", bundle: bundle)
  }

  /// Nothing was changed
  public static var updateFailedDetail: LocalizedStringResource {
    LocalizedStringResource("updateFailedDetail", defaultValue: "", bundle: bundle)
  }

  /// Update Failed
  public static var updateFailedTitle: LocalizedStringResource {
    LocalizedStringResource("updateFailedTitle", defaultValue: "", bundle: bundle)
  }

  /// Update
  public static var updateInstall: LocalizedStringResource {
    LocalizedStringResource("updateInstall", defaultValue: "", bundle: bundle)
  }

  /// Polynet reopens when it is done
  public static var updateInstallingDetail: LocalizedStringResource {
    LocalizedStringResource("updateInstallingDetail", defaultValue: "", bundle: bundle)
  }

  /// Installing Update
  public static var updateInstallingTitle: LocalizedStringResource {
    LocalizedStringResource("updateInstallingTitle", defaultValue: "", bundle: bundle)
  }

  /// Later
  public static var updateLater: LocalizedStringResource {
    LocalizedStringResource("updateLater", defaultValue: "", bundle: bundle)
  }

  /// Move Polynet to the Applications folder first
  public static var updateMoveDetail: LocalizedStringResource {
    LocalizedStringResource("updateMoveDetail", defaultValue: "", bundle: bundle)
  }

  /// Version {version} is the newest.
  public static func updateNoneMessage(version: String) -> LocalizedStringResource {
    LocalizedStringResource("updateNoneMessage", defaultValue: "\(version)", bundle: bundle)
  }

  /// Polynet Is Up to Date
  public static var updateNoneTitle: LocalizedStringResource {
    LocalizedStringResource("updateNoneTitle", defaultValue: "", bundle: bundle)
  }

  /// What's New
  public static var updateNotes: LocalizedStringResource {
    LocalizedStringResource("updateNotes", defaultValue: "", bundle: bundle)
  }

  /// Retry
  public static var updateRetry: LocalizedStringResource {
    LocalizedStringResource("updateRetry", defaultValue: "", bundle: bundle)
  }

  /// Join one to reach its devices by name, such as nas.home.
  public static var welcomeMessage: LocalizedStringResource {
    LocalizedStringResource("welcomeMessage", defaultValue: "", bundle: bundle)
  }

  /// No Networks Yet
  public static var welcomeTitle: LocalizedStringResource {
    LocalizedStringResource("welcomeTitle", defaultValue: "", bundle: bundle)
  }
}
