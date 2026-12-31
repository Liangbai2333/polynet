// Code generated from apps/locales by generate.py. DO NOT EDIT.

package text

// AboutApp says "About Polynet".
func AboutApp() string {
	if language() == "zh-Hans" {
		return "关于 Polynet"
	}
	return "About Polynet"
}

// AboutLicenses says "Third-Party Licenses".
func AboutLicenses() string {
	if language() == "zh-Hans" {
		return "第三方许可证"
	}
	return "Third-Party Licenses"
}

// AboutNotAffiliated says "Not affiliated with Tailscale or EasyTier.".
func AboutNotAffiliated() string {
	if language() == "zh-Hans" {
		return "与 Tailscale 和 EasyTier 无隶属关系。"
	}
	return "Not affiliated with Tailscale or EasyTier."
}

// AboutVersion says "Version {version}".
func AboutVersion(version string) string {
	if language() == "zh-Hans" {
		return "版本 " + version
	}
	return "Version " + version
}

// AddressOnThisMac says "Address on this PC".
func AddressOnThisMac() string {
	if language() == "zh-Hans" {
		return "本机访问地址"
	}
	return "Address on this PC"
}

// AppMenuUninstall says "Uninstall…".
func AppMenuUninstall() string {
	if language() == "zh-Hans" {
		return "卸载…"
	}
	return "Uninstall…"
}

// AppName says "Polynet".
func AppName() string {
	if language() == "zh-Hans" {
		return "Polynet"
	}
	return "Polynet"
}

// AskInstall says "Polynet needs to install the background service that connects your networks.".
func AskInstall() string {
	if language() == "zh-Hans" {
		return "Polynet 需要安装后台服务，用来连接你的网络。"
	}
	return "Polynet needs to install the background service that connects your networks."
}

// AskInstallStandard says "Polynet needs to install its background service and to let this account use it.".
func AskInstallStandard() string {
	if language() == "zh-Hans" {
		return "Polynet 需要安装后台服务，并允许此账户使用它。"
	}
	return "Polynet needs to install its background service and to let this account use it."
}

// AskStart says "Polynet needs to start its background service.".
func AskStart() string {
	if language() == "zh-Hans" {
		return "Polynet 需要启动后台服务。"
	}
	return "Polynet needs to start its background service."
}

// AskUninstall says "Polynet needs to remove its background service and command line tool.".
func AskUninstall() string {
	if language() == "zh-Hans" {
		return "Polynet 需要移除后台服务和命令行工具。"
	}
	return "Polynet needs to remove its background service and command line tool."
}

// AskUninstallData says "Polynet needs to remove its background service and command line tool, and to delete your network settings and logins.".
func AskUninstallData() string {
	if language() == "zh-Hans" {
		return "Polynet 需要移除后台服务和命令行工具，并删除网络设置和登录信息。"
	}
	return "Polynet needs to remove its background service and command line tool, and to delete your network settings and logins."
}

// AskUpdate says "Polynet needs to update its background service.".
func AskUpdate() string {
	if language() == "zh-Hans" {
		return "Polynet 需要更新后台服务。"
	}
	return "Polynet needs to update its background service."
}

// AttentionAddressesInThisLAN says "{count, plural, one {# device} other {# devices}} of {network} and this PC's LAN share addresses".
func AttentionAddressesInThisLAN(count int, network string) string {
	if language() == "zh-Hans" {
		return network + " 有 " + number(count) + " 台设备" + "的地址与本机所在的局域网重复"
	}
	return plural(count, number(count)+" device", number(count)+" devices") + " of " + network + " and this PC's LAN share addresses"
}

// AttentionAddressesMapped says "Access by name is not affected".
func AttentionAddressesMapped() string {
	if language() == "zh-Hans" {
		return "通过名称访问不受影响"
	}
	return "Access by name is not affected"
}

// AttentionAddressesUnreachable says "{count, plural, one {# device} other {# devices}} out of reach".
func AttentionAddressesUnreachable(count int) string {
	if language() == "zh-Hans" {
		return "其中 " + number(count) + " 台设备" + "无法访问"
	}
	return plural(count, number(count)+" device", number(count)+" devices") + " out of reach"
}

// AttentionDuplicateAddresses says "{first} and {second} share {count, plural, one {# device address} other {# device addresses}}".
type AttentionDuplicateAddresses struct {
	First  string
	Second string
	Count  int
}

func (m AttentionDuplicateAddresses) String() string {
	if language() == "zh-Hans" {
		return m.First + " 和 " + m.Second + " 有 " + number(m.Count) + " 台设备" + "的地址重复"
	}
	return m.First + " and " + m.Second + " share " + plural(m.Count, number(m.Count)+" device address", number(m.Count)+" device addresses")
}

// AttentionDuplicateRange says "{first} and {second} share the LAN range {range}".
type AttentionDuplicateRange struct {
	First  string
	Second string
	Range  string
}

func (m AttentionDuplicateRange) String() string {
	if language() == "zh-Hans" {
		return m.First + " 和 " + m.Second + " 的局域网地址 " + m.Range + " 重复"
	}
	return m.First + " and " + m.Second + " share the LAN range " + m.Range
}

// AttentionDuplicateRangeMapped says "Reached at {range} in {network}".
type AttentionDuplicateRangeMapped struct {
	Range   string
	Network string
}

func (m AttentionDuplicateRangeMapped) String() string {
	if language() == "zh-Hans" {
		return m.Network + " 映射为 " + m.Range
	}
	return "Reached at " + m.Range + " in " + m.Network
}

// AttentionRangeOfThisLAN says "{network} and this PC's LAN share the range {range}".
type AttentionRangeOfThisLAN struct {
	Network string
	Range   string
}

func (m AttentionRangeOfThisLAN) String() string {
	if language() == "zh-Hans" {
		return m.Network + " 的局域网地址 " + m.Range + " 与本机所在的局域网重复"
	}
	return m.Network + " and this PC's LAN share the range " + m.Range
}

// AttentionRangeUnreachable says "Out of reach in {network}".
func AttentionRangeUnreachable(network string) string {
	if language() == "zh-Hans" {
		return network + " 的这段地址无法访问"
	}
	return "Out of reach in " + network
}

// AttentionRelayed says "{device} is connected through a relay".
func AttentionRelayed(device string) string {
	if language() == "zh-Hans" {
		return device + " 通过中转连接"
	}
	return device + " is connected through a relay"
}

// AttentionRelayedDetail says "Latency may be higher".
func AttentionRelayedDetail() string {
	if language() == "zh-Hans" {
		return "延迟可能较高"
	}
	return "Latency may be higher"
}

// AttentionSameName says "{first} and {second} both have a device named {name}".
type AttentionSameName struct {
	First  string
	Second string
	Name   string
}

func (m AttentionSameName) String() string {
	if language() == "zh-Hans" {
		return m.First + " 和 " + m.Second + " 有同名设备 " + m.Name
	}
	return m.First + " and " + m.Second + " both have a device named " + m.Name
}

// AttentionSameNameDetail says "{name} leads to {device}".
type AttentionSameNameDetail struct {
	Name   string
	Device string
}

func (m AttentionSameNameDetail) String() string {
	if language() == "zh-Hans" {
		return m.Name + " 指向 " + m.Device
	}
	return m.Name + " leads to " + m.Device
}

// AttentionTitle says "Needs Attention".
func AttentionTitle() string {
	if language() == "zh-Hans" {
		return "需要注意"
	}
	return "Needs Attention"
}

// Back says "Back".
func Back() string {
	if language() == "zh-Hans" {
		return "返回"
	}
	return "Back"
}

// Cancel says "Cancel".
func Cancel() string {
	if language() == "zh-Hans" {
		return "取消"
	}
	return "Cancel"
}

// CardCannotConnect says "Cannot connect".
func CardCannotConnect() string {
	if language() == "zh-Hans" {
		return "无法连接，正在重试"
	}
	return "Cannot connect"
}

// ChangeSettings says "Change Settings…".
func ChangeSettings() string {
	if language() == "zh-Hans" {
		return "修改设置…"
	}
	return "Change Settings…"
}

// ChoiceEasyTier says "Decentralized and open source".
func ChoiceEasyTier() string {
	if language() == "zh-Hans" {
		return "去中心化的开源组网工具"
	}
	return "Decentralized and open source"
}

// ChoiceEasyTierDirect says "No account: devices connect directly".
func ChoiceEasyTierDirect() string {
	if language() == "zh-Hans" {
		return "无需账号，设备之间直接组网"
	}
	return "No account: devices connect directly"
}

// ChoiceEasyTierJoin says "Join an EasyTier Network…".
func ChoiceEasyTierJoin() string {
	if language() == "zh-Hans" {
		return "加入 EasyTier 网络…"
	}
	return "Join an EasyTier Network…"
}

// ChoiceEasyTierNode says "Needs a node’s address from its creator".
func ChoiceEasyTierNode() string {
	if language() == "zh-Hans" {
		return "需要一个节点地址，可向网络创建者索取"
	}
	return "Needs a node’s address from its creator"
}

// ChoiceEasyTierPassword says "Only takes a network name and password".
func ChoiceEasyTierPassword() string {
	if language() == "zh-Hans" {
		return "输入网络名称和密码即可加入"
	}
	return "Only takes a network name and password"
}

// ChoiceInstall says "The first time, this takes an administrator’s password to install the background service.".
func ChoiceInstall() string {
	if language() == "zh-Hans" {
		return "首次加入时需要管理员密码，用于安装后台服务。"
	}
	return "The first time, this takes an administrator’s password to install the background service."
}

// ChoiceInstallStandard says "The first time, this takes an administrator’s password to install the background service and to let this account use Polynet.".
func ChoiceInstallStandard() string {
	if language() == "zh-Hans" {
		return "首次加入时需要管理员密码，用于安装后台服务，并允许此账户使用 Polynet。"
	}
	return "The first time, this takes an administrator’s password to install the background service and to let this account use Polynet."
}

// ChoiceMessage says "Connect to several at once, such as home and work. Both kinds work together.".
func ChoiceMessage() string {
	if language() == "zh-Hans" {
		return "同时连接家里、公司等多个网络，两种类型可以一起使用。"
	}
	return "Connect to several at once, such as home and work. Both kinds work together."
}

// ChoiceTailscale says "Centrally managed networks".
func ChoiceTailscale() string {
	if language() == "zh-Hans" {
		return "集中管理的组网服务"
	}
	return "Centrally managed networks"
}

// ChoiceTailscaleAccount says "Log in with Google, GitHub and others".
func ChoiceTailscaleAccount() string {
	if language() == "zh-Hans" {
		return "使用 Google、GitHub 等账号登录"
	}
	return "Log in with Google, GitHub and others"
}

// ChoiceTailscaleAdmin says "Manage all devices on a website".
func ChoiceTailscaleAdmin() string {
	if language() == "zh-Hans" {
		return "在网页后台统一管理设备"
	}
	return "Manage all devices on a website"
}

// ChoiceTailscaleHeadscale says "Works with your own Headscale".
func ChoiceTailscaleHeadscale() string {
	if language() == "zh-Hans" {
		return "也支持自建的 Headscale"
	}
	return "Works with your own Headscale"
}

// ChoiceTailscaleJoin says "Join a Tailscale Network…".
func ChoiceTailscaleJoin() string {
	if language() == "zh-Hans" {
		return "加入 Tailscale 网络…"
	}
	return "Join a Tailscale Network…"
}

// ChoiceTitle says "Which Network Do You Want to Join?".
func ChoiceTitle() string {
	if language() == "zh-Hans" {
		return "选择要加入的网络"
	}
	return "Which Network Do You Want to Join?"
}

// Collapsed says "Collapsed".
func Collapsed() string {
	if language() == "zh-Hans" {
		return "已折叠"
	}
	return "Collapsed"
}

// CommandNotCreatedMessage says "The background service works, but you cannot use polynet in Terminal.".
//
// Deprecated: it has words of the Mac (en: 'Terminal'). Add commandNotCreatedMessageWindows.
func CommandNotCreatedMessage() string {
	if language() == "zh-Hans" {
		return "后台服务运行正常，只是不能在终端中使用 polynet 命令。"
	}
	return "The background service works, but you cannot use polynet in Terminal."
}

// CommandNotCreatedTitle says "Cannot Create the polynet Command".
func CommandNotCreatedTitle() string {
	if language() == "zh-Hans" {
		return "无法创建 polynet 命令"
	}
	return "Cannot Create the polynet Command"
}

// ConditionCannotConnect says "Cannot connect, trying again".
func ConditionCannotConnect() string {
	if language() == "zh-Hans" {
		return "无法连接，正在重试"
	}
	return "Cannot connect, trying again"
}

// ConditionConnected says "Connected".
func ConditionConnected() string {
	if language() == "zh-Hans" {
		return "已连接"
	}
	return "Connected"
}

// ConditionConnecting says "Connecting".
func ConditionConnecting() string {
	if language() == "zh-Hans" {
		return "正在连接"
	}
	return "Connecting"
}

// ConditionFailed says "Failed to start".
func ConditionFailed() string {
	if language() == "zh-Hans" {
		return "无法启动"
	}
	return "Failed to start"
}

// ConditionNeedsApproval says "Waiting for approval".
func ConditionNeedsApproval() string {
	if language() == "zh-Hans" {
		return "等待管理员批准"
	}
	return "Waiting for approval"
}

// ConditionNeedsLogin says "Login needed".
func ConditionNeedsLogin() string {
	if language() == "zh-Hans" {
		return "需要登录"
	}
	return "Login needed"
}

// ConditionPaused says "Paused".
func ConditionPaused() string {
	if language() == "zh-Hans" {
		return "已暂停"
	}
	return "Paused"
}

// Copied says "Copied".
func Copied() string {
	if language() == "zh-Hans" {
		return "已复制"
	}
	return "Copied"
}

// CopyAddress says "Copy Address".
func CopyAddress() string {
	if language() == "zh-Hans" {
		return "复制地址"
	}
	return "Copy Address"
}

// CopyCommand says "Copy Command".
func CopyCommand() string {
	if language() == "zh-Hans" {
		return "复制命令"
	}
	return "Copy Command"
}

// CopyDetails says "Copy Details".
func CopyDetails() string {
	if language() == "zh-Hans" {
		return "复制详细信息"
	}
	return "Copy Details"
}

// CopyDomain says "Copy Domain".
func CopyDomain() string {
	if language() == "zh-Hans" {
		return "复制域名"
	}
	return "Copy Domain"
}

// CopyError says "Copy Error".
func CopyError() string {
	if language() == "zh-Hans" {
		return "复制错误"
	}
	return "Copy Error"
}

// CopyErrorMessage says "Copy Error Message".
func CopyErrorMessage() string {
	if language() == "zh-Hans" {
		return "复制错误信息"
	}
	return "Copy Error Message"
}

// CopyFilePath says "Copy File Path".
func CopyFilePath() string {
	if language() == "zh-Hans" {
		return "复制文件路径"
	}
	return "Copy File Path"
}

// CopyName says "Copy Name".
func CopyName() string {
	if language() == "zh-Hans" {
		return "复制名称"
	}
	return "Copy Name"
}

// DestinationDevice says "Through device".
func DestinationDevice() string {
	if language() == "zh-Hans" {
		return "经过设备"
	}
	return "Through device"
}

// DestinationDeviceOffline says "{device} is offline".
func DestinationDeviceOffline(device string) string {
	if language() == "zh-Hans" {
		return device + " 离线"
	}
	return device + " is offline"
}

// DestinationDomain says "Domain name".
func DestinationDomain() string {
	if language() == "zh-Hans" {
		return "域名"
	}
	return "Domain name"
}

// DestinationMapped says "{address} leads elsewhere".
func DestinationMapped(address string) string {
	if language() == "zh-Hans" {
		return address + " 在本机不通向此处"
	}
	return address + " leads elsewhere"
}

// DestinationNetwork says "Network".
func DestinationNetwork() string {
	if language() == "zh-Hans" {
		return "网络"
	}
	return "Network"
}

// DestinationOther says "{network}, through {device}".
type DestinationOther struct {
	Network string
	Device  string
}

func (m DestinationOther) String() string {
	if language() == "zh-Hans" {
		return m.Network + "，经 " + m.Device
	}
	return m.Network + ", through " + m.Device
}

// DestinationOthers says "Same Address in Other Networks".
func DestinationOthers() string {
	if language() == "zh-Hans" {
		return "其他网络中的相同地址"
	}
	return "Same Address in Other Networks"
}

// DestinationOutside says "Not in {network}".
func DestinationOutside(network string) string {
	if language() == "zh-Hans" {
		return "不在 " + network + " 内"
	}
	return "Not in " + network
}

// DestinationOutsideNote says "The network’s DNS gave this address, but none of its devices leads there. It is reached without Polynet.".
func DestinationOutsideNote() string {
	if language() == "zh-Hans" {
		return "此地址由该网络的 DNS 提供，但网络内没有设备通向它，访问时不经过 Polynet。"
	}
	return "The network’s DNS gave this address, but none of its devices leads there. It is reached without Polynet."
}

// DestinationPath says "Path".
func DestinationPath() string {
	if language() == "zh-Hans" {
		return "路径"
	}
	return "Path"
}

// DestinationPathDescription says "From this PC through {device} to {address}.".
type DestinationPathDescription struct {
	Device  string
	Address string
}

func (m DestinationPathDescription) String() string {
	if language() == "zh-Hans" {
		return "从本机经 " + m.Device + " 到达 " + m.Address + "。"
	}
	return "From this PC through " + m.Device + " to " + m.Address + "."
}

// DestinationRange says "LAN".
func DestinationRange() string {
	if language() == "zh-Hans" {
		return "所属局域网"
	}
	return "LAN"
}

// DestinationThrough says "through {device}".
func DestinationThrough(device string) string {
	if language() == "zh-Hans" {
		return "经 " + device + " 访问"
	}
	return "through " + device
}

// DestinationVia says "via {device}".
func DestinationVia(device string) string {
	if language() == "zh-Hans" {
		return "经 " + device
	}
	return "via " + device
}

// DeviceAddress says "Address".
func DeviceAddress() string {
	if language() == "zh-Hans" {
		return "地址"
	}
	return "Address"
}

// DeviceAddressInNetwork says "Address in {network}".
func DeviceAddressInNetwork(network string) string {
	if language() == "zh-Hans" {
		return "在 " + network + " 中的地址"
	}
	return "Address in " + network
}

// DeviceAddressLeadsElsewhere says "Does not lead to this device from this PC".
func DeviceAddressLeadsElsewhere() string {
	if language() == "zh-Hans" {
		return "在本机不通向此设备"
	}
	return "Does not lead to this device from this PC"
}

// DeviceDetails says "Connection Details".
func DeviceDetails() string {
	if language() == "zh-Hans" {
		return "连接详情"
	}
	return "Connection Details"
}

// DeviceDirect says "Direct".
func DeviceDirect() string {
	if language() == "zh-Hans" {
		return "直连"
	}
	return "Direct"
}

// DeviceDownload says "Download".
func DeviceDownload() string {
	if language() == "zh-Hans" {
		return "下载"
	}
	return "Download"
}

// DeviceEndpoint says "Current endpoint".
func DeviceEndpoint() string {
	if language() == "zh-Hans" {
		return "对方当前地址"
	}
	return "Current endpoint"
}

// DeviceGone says "The device may be offline, or it was removed from {network}.".
func DeviceGone(network string) string {
	if language() == "zh-Hans" {
		return "设备可能已离线，或已从 " + network + " 中移除。"
	}
	return "The device may be offline, or it was removed from " + network + "."
}

// DeviceLatencyFailed says "Cannot measure".
func DeviceLatencyFailed() string {
	if language() == "zh-Hans" {
		return "无法测量"
	}
	return "Cannot measure"
}

// DeviceLatencyLastMinute says "Latency, last minute".
func DeviceLatencyLastMinute() string {
	if language() == "zh-Hans" {
		return "最近一分钟的延迟"
	}
	return "Latency, last minute"
}

// DeviceLatencyMeasuring says "Measuring".
func DeviceLatencyMeasuring() string {
	if language() == "zh-Hans" {
		return "正在测量"
	}
	return "Measuring"
}

// DeviceLatencyNoAnswer says "No answer".
func DeviceLatencyNoAnswer() string {
	if language() == "zh-Hans" {
		return "没有回应"
	}
	return "No answer"
}

// DeviceName says "Name".
func DeviceName() string {
	if language() == "zh-Hans" {
		return "名称"
	}
	return "Name"
}

// DeviceNotConnected says "{network} is not connected. The device is shown again as soon as it is.".
func DeviceNotConnected(network string) string {
	if language() == "zh-Hans" {
		return network + " 未连接。恢复连接后，将继续显示此设备。"
	}
	return network + " is not connected. The device is shown again as soon as it is."
}

// DeviceOffline says "Offline".
func DeviceOffline() string {
	if language() == "zh-Hans" {
		return "离线"
	}
	return "Offline"
}

// DevicePathConnecting says "Connecting to {device}.".
func DevicePathConnecting(device string) string {
	if language() == "zh-Hans" {
		return "正在连接 " + device + "。"
	}
	return "Connecting to " + device + "."
}

// DevicePathDirect says "This PC is connected directly to {device}.".
func DevicePathDirect(device string) string {
	if language() == "zh-Hans" {
		return "本机与 " + device + " 直连。"
	}
	return "This PC is connected directly to " + device + "."
}

// DevicePathRelayed says "This PC is connected to {device} through a relay.".
func DevicePathRelayed(device string) string {
	if language() == "zh-Hans" {
		return "本机通过中转连接 " + device + "。"
	}
	return "This PC is connected to " + device + " through a relay."
}

// DevicePathRelayedVia says "This PC is connected to {device} through the relay {relay}.".
type DevicePathRelayedVia struct {
	Device string
	Relay  string
}

func (m DevicePathRelayedVia) String() string {
	if language() == "zh-Hans" {
		return "本机通过中转 " + m.Relay + " 连接 " + m.Device + "。"
	}
	return "This PC is connected to " + m.Device + " through the relay " + m.Relay + "."
}

// DeviceReceived says "Received".
func DeviceReceived() string {
	if language() == "zh-Hans" {
		return "已收"
	}
	return "Received"
}

// DeviceRelayed says "Relayed".
func DeviceRelayed() string {
	if language() == "zh-Hans" {
		return "中转"
	}
	return "Relayed"
}

// DeviceRelayedVia says "Relay: {relay}".
func DeviceRelayedVia(relay string) string {
	if language() == "zh-Hans" {
		return "中转：" + relay
	}
	return "Relay: " + relay
}

// DeviceRouteMapped says "{range} on this PC".
func DeviceRouteMapped(rangeText string) string {
	if language() == "zh-Hans" {
		return "本机映射为 " + rangeText
	}
	return rangeText + " on this PC"
}

// DeviceRoutes says "Shared LANs".
func DeviceRoutes() string {
	if language() == "zh-Hans" {
		return "共享的局域网"
	}
	return "Shared LANs"
}

// DeviceSearchPrompt says "Name or address".
func DeviceSearchPrompt() string {
	if language() == "zh-Hans" {
		return "搜索设备名称或地址"
	}
	return "Name or address"
}

// DeviceSent says "Sent".
func DeviceSent() string {
	if language() == "zh-Hans" {
		return "已发"
	}
	return "Sent"
}

// DeviceShortNameElsewhere says "{name} alone leads to {device}".
type DeviceShortNameElsewhere struct {
	Name   string
	Device string
}

func (m DeviceShortNameElsewhere) String() string {
	if language() == "zh-Hans" {
		return "短名称 " + m.Name + " 指向 " + m.Device
	}
	return m.Name + " alone leads to " + m.Device
}

// DeviceShortNameHere says "{name} alone works too".
func DeviceShortNameHere(name string) string {
	if language() == "zh-Hans" {
		return "也可使用短名称 " + name
	}
	return name + " alone works too"
}

// DeviceShortNameNowhere says "{name} alone does not lead to it".
func DeviceShortNameNowhere(name string) string {
	if language() == "zh-Hans" {
		return "短名称 " + name + " 不指向此设备"
	}
	return name + " alone does not lead to it"
}

// DevicesInUse says "In Use".
func DevicesInUse() string {
	if language() == "zh-Hans" {
		return "正在使用"
	}
	return "In Use"
}

// DevicesNoneMessage says "Devices show up here as soon as they join your networks.".
func DevicesNoneMessage() string {
	if language() == "zh-Hans" {
		return "其他设备加入网络后，将显示在此处。"
	}
	return "Devices show up here as soon as they join your networks."
}

// DevicesNoneTitle says "No Other Devices".
func DevicesNoneTitle() string {
	if language() == "zh-Hans" {
		return "没有其他设备"
	}
	return "No Other Devices"
}

// DevicesNotConnectedMessage says "Devices show up here as soon as a network is connected.".
func DevicesNotConnectedMessage() string {
	if language() == "zh-Hans" {
		return "连接后，设备将显示在此处。"
	}
	return "Devices show up here as soon as a network is connected."
}

// DevicesNotConnectedTitle says "No Network Connected".
func DevicesNotConnectedTitle() string {
	if language() == "zh-Hans" {
		return "没有已连接的网络"
	}
	return "No Network Connected"
}

// DevicesOffline says "{count, plural, one {# offline} other {# offline}}".
func DevicesOffline(count int) string {
	if language() == "zh-Hans" {
		return number(count) + " 台离线"
	}
	return plural(count, number(count)+" offline", number(count)+" offline")
}

// DevicesOnline says "{online, plural, one {# device online} other {# devices online}}".
func DevicesOnline(online int) string {
	if language() == "zh-Hans" {
		return number(online) + " 台在线"
	}
	return plural(online, number(online)+" device online", number(online)+" devices online")
}

// DevicesOnlineOffline says "{online, plural, one {# online} other {# online}}, {offline, plural, one {# offline} other {# offline}}".
type DevicesOnlineOffline struct {
	Online  int
	Offline int
}

func (m DevicesOnlineOffline) String() string {
	if language() == "zh-Hans" {
		return number(m.Online) + " 台在线" + "，" + number(m.Offline) + " 台离线"
	}
	return plural(m.Online, number(m.Online)+" online", number(m.Online)+" online") + ", " + plural(m.Offline, number(m.Offline)+" offline", number(m.Offline)+" offline")
}

// DevicesPausedMessage says "Turn a network on to see its devices here.".
func DevicesPausedMessage() string {
	if language() == "zh-Hans" {
		return "开启网络后，设备将显示在此处。"
	}
	return "Turn a network on to see its devices here."
}

// DevicesPausedTitle says "All Networks Are Paused".
func DevicesPausedTitle() string {
	if language() == "zh-Hans" {
		return "所有网络均已暂停"
	}
	return "All Networks Are Paused"
}

// DeviceUpload says "Upload".
func DeviceUpload() string {
	if language() == "zh-Hans" {
		return "上传"
	}
	return "Upload"
}

// ErrorNotAllowed says "This account may not use Polynet on this PC.".
func ErrorNotAllowed() string {
	if language() == "zh-Hans" {
		return "此账户无法使用这台电脑上的 Polynet。"
	}
	return "This account may not use Polynet on this PC."
}

// ErrorOutdated says "The background service is too old for this version of the app.".
func ErrorOutdated() string {
	if language() == "zh-Hans" {
		return "后台服务版本过旧。"
	}
	return "The background service is too old for this version of the app."
}

// ErrorUnknown says "Something went wrong: {detail}".
func ErrorUnknown(detail string) string {
	if language() == "zh-Hans" {
		return "出现问题：" + detail
	}
	return "Something went wrong: " + detail
}

// ErrorUnreachable says "The background service is not running.".
func ErrorUnreachable() string {
	if language() == "zh-Hans" {
		return "后台服务未运行。"
	}
	return "The background service is not running."
}

// Expanded says "Expanded".
func Expanded() string {
	if language() == "zh-Hans" {
		return "已展开"
	}
	return "Expanded"
}

// FailureTitle says "That Did Not Work".
func FailureTitle() string {
	if language() == "zh-Hans" {
		return "操作未完成"
	}
	return "That Did Not Work"
}

// FieldAcceptsRoutes says "Reach the LANs that devices share".
func FieldAcceptsRoutes() string {
	if language() == "zh-Hans" {
		return "访问设备共享的局域网"
	}
	return "Reach the LANs that devices share"
}

// FieldAddress says "This PC’s IP".
func FieldAddress() string {
	if language() == "zh-Hans" {
		return "本机地址"
	}
	return "This PC’s IP"
}

// FieldControlServer says "Control server".
func FieldControlServer() string {
	if language() == "zh-Hans" {
		return "控制服务器"
	}
	return "Control server"
}

// FieldControlServerChange says "If you change this, you have to log in again.".
func FieldControlServerChange() string {
	if language() == "zh-Hans" {
		return "更改后需要重新登录。"
	}
	return "If you change this, you have to log in again."
}

// FieldControlServerNote says "For your own Headscale, enter its address.".
func FieldControlServerNote() string {
	if language() == "zh-Hans" {
		return "使用自建 Headscale 时，请填写其地址。"
	}
	return "For your own Headscale, enter its address."
}

// FieldControlServerOfficial says "Tailscale’s own".
func FieldControlServerOfficial() string {
	if language() == "zh-Hans" {
		return "Tailscale 官方"
	}
	return "Tailscale’s own"
}

// FieldHostName says "This PC’s name".
func FieldHostName() string {
	if language() == "zh-Hans" {
		return "本机名称"
	}
	return "This PC’s name"
}

// FieldName says "Local name".
func FieldName() string {
	if language() == "zh-Hans" {
		return "本地名称"
	}
	return "Local name"
}

// FieldNameNote says "Only used on this PC, for names like {device}.".
func FieldNameNote(device string) string {
	if language() == "zh-Hans" {
		return "仅在本机使用，设备名称如 " + device + "。"
	}
	return "Only used on this PC, for names like " + device + "."
}

// FieldNetworkName says "Network name".
func FieldNetworkName() string {
	if language() == "zh-Hans" {
		return "网络名称"
	}
	return "Network name"
}

// FieldNode says "Node".
func FieldNode() string {
	if language() == "zh-Hans" {
		return "节点"
	}
	return "Node"
}

// FieldNodeAdd says "Add Node…".
func FieldNodeAdd() string {
	if language() == "zh-Hans" {
		return "添加节点…"
	}
	return "Add Node…"
}

// FieldNodeNote says "Ask its creator, or use your own.".
func FieldNodeNote() string {
	if language() == "zh-Hans" {
		return "向网络创建者索取，或填写自建节点的地址。"
	}
	return "Ask its creator, or use your own."
}

// FieldNodeRemove says "Remove This Node".
func FieldNodeRemove() string {
	if language() == "zh-Hans" {
		return "移除此节点"
	}
	return "Remove This Node"
}

// FieldPassword says "Password".
func FieldPassword() string {
	if language() == "zh-Hans" {
		return "密码"
	}
	return "Password"
}

// FieldPasswordKeep says "Leave empty to keep it".
func FieldPasswordKeep() string {
	if language() == "zh-Hans" {
		return "留空则不修改"
	}
	return "Leave empty to keep it"
}

// InstallFailedNothing says "The background service did not start. Nothing was installed.".
func InstallFailedNothing() string {
	if language() == "zh-Hans" {
		return "后台服务未能启动，未安装任何内容。"
	}
	return "The background service did not start. Nothing was installed."
}

// Join says "Join".
func Join() string {
	if language() == "zh-Hans" {
		return "加入"
	}
	return "Join"
}

// JoinAndLogIn says "Continue to Login".
func JoinAndLogIn() string {
	if language() == "zh-Hans" {
		return "继续登录"
	}
	return "Continue to Login"
}

// JoinEasyTier says "Use the same network name and password as its other devices.".
func JoinEasyTier() string {
	if language() == "zh-Hans" {
		return "网络名称和密码须与网络内其他设备一致。"
	}
	return "Use the same network name and password as its other devices."
}

// JoinKind says "Kind of network".
func JoinKind() string {
	if language() == "zh-Hans" {
		return "网络类型"
	}
	return "Kind of network"
}

// JoinNetwork says "Join Network…".
func JoinNetwork() string {
	if language() == "zh-Hans" {
		return "加入网络…"
	}
	return "Join Network…"
}

// JoinTailscale says "Log in with an account. Your own Headscale works too.".
func JoinTailscale() string {
	if language() == "zh-Hans" {
		return "使用账号登录，也支持自建的 Headscale。"
	}
	return "Log in with an account. Your own Headscale works too."
}

// JoinTitle says "Join a Network".
func JoinTitle() string {
	if language() == "zh-Hans" {
		return "加入网络"
	}
	return "Join a Network"
}

// LanDeviceOffline says "{device} is offline".
func LanDeviceOffline(device string) string {
	if language() == "zh-Hans" {
		return device + " 离线"
	}
	return device + " is offline"
}

// LanDuplicate says "{network} has the same LAN range. On this PC it is {range}; access by name is not affected.".
type LanDuplicate struct {
	Network string
	Range   string
}

func (m LanDuplicate) String() string {
	if language() == "zh-Hans" {
		return "与 " + m.Network + " 的局域网地址重复，本机映射为 " + m.Range + "，通过名称访问不受影响"
	}
	return m.Network + " has the same LAN range. On this PC it is " + m.Range + "; access by name is not affected."
}

// LanDuplicateUnreachable says "{network} has the same LAN range, and there is no room to map this one. It is out of reach.".
func LanDuplicateUnreachable(network string) string {
	if language() == "zh-Hans" {
		return "与 " + network + " 的局域网地址重复，且没有可用的映射地址，无法访问"
	}
	return network + " has the same LAN range, and there is no room to map this one. It is out of reach."
}

// LanOfThisMac says "This PC's LAN has the same range. On this PC it is {range}; access by name is not affected.".
func LanOfThisMac(rangeText string) string {
	if language() == "zh-Hans" {
		return "与本机所在的局域网重复，本机映射为 " + rangeText + "，通过名称访问不受影响"
	}
	return "This PC's LAN has the same range. On this PC it is " + rangeText + "; access by name is not affected."
}

// LanOfThisMacUnreachable says "This PC's LAN has the same range, and there is no room to map this one. It is out of reach.".
func LanOfThisMacUnreachable() string {
	if language() == "zh-Hans" {
		return "与本机所在的局域网重复，且没有可用的映射地址，无法访问"
	}
	return "This PC's LAN has the same range, and there is no room to map this one. It is out of reach."
}

// LanPartDuplicate says "{part} is also in the LAN of {network}. On this PC it is {range}.".
type LanPartDuplicate struct {
	Part    string
	Network string
	Range   string
}

func (m LanPartDuplicate) String() string {
	if language() == "zh-Hans" {
		return "其中 " + m.Part + " 与 " + m.Network + " 的局域网地址重复，本机映射为 " + m.Range
	}
	return m.Part + " is also in the LAN of " + m.Network + ". On this PC it is " + m.Range + "."
}

// LanPartDuplicateUnreachable says "{part} is also in the LAN of {network}, and there is no room to map it. It is out of reach.".
type LanPartDuplicateUnreachable struct {
	Part    string
	Network string
}

func (m LanPartDuplicateUnreachable) String() string {
	if language() == "zh-Hans" {
		return "其中 " + m.Part + " 与 " + m.Network + " 的局域网地址重复，且没有可用的映射地址，无法访问"
	}
	return m.Part + " is also in the LAN of " + m.Network + ", and there is no room to map it. It is out of reach."
}

// LanPartOfThisMac says "{part} is also this PC's LAN. On this PC it is {range}.".
type LanPartOfThisMac struct {
	Part  string
	Range string
}

func (m LanPartOfThisMac) String() string {
	if language() == "zh-Hans" {
		return "其中 " + m.Part + " 与本机所在的局域网重复，本机映射为 " + m.Range
	}
	return m.Part + " is also this PC's LAN. On this PC it is " + m.Range + "."
}

// LanPartOfThisMacUnreachable says "{part} is also this PC's LAN, and there is no room to map it. It is out of reach.".
func LanPartOfThisMacUnreachable(part string) string {
	if language() == "zh-Hans" {
		return "其中 " + part + " 与本机所在的局域网重复，且没有可用的映射地址，无法访问"
	}
	return part + " is also this PC's LAN, and there is no room to map it. It is out of reach."
}

// LanThrough says "Through {device}".
func LanThrough(device string) string {
	if language() == "zh-Hans" {
		return "经 " + device
	}
	return "Through " + device
}

// LanThroughSeveral says "Through {device} and {others, plural, one {# other} other {# others}}".
func LanThroughSeveral(device string, others int) string {
	if language() == "zh-Hans" {
		return "经 " + device + " 和另外 " + number(others) + " 台设备"
	}
	return "Through " + device + " and " + plural(others, number(others)+" other", number(others)+" others")
}

// LoginConnectedTitle says "Connected to {network}".
func LoginConnectedTitle(network string) string {
	if language() == "zh-Hans" {
		return "已连接 " + network
	}
	return "Connected to " + network
}

// LoginConnecting says "You are logged in.".
func LoginConnecting() string {
	if language() == "zh-Hans" {
		return "已完成登录。"
	}
	return "You are logged in."
}

// LoginCopyLink says "Copy Link".
func LoginCopyLink() string {
	if language() == "zh-Hans" {
		return "复制链接"
	}
	return "Copy Link"
}

// LoginExpired says "Login no longer valid".
func LoginExpired() string {
	if language() == "zh-Hans" {
		return "登录已失效"
	}
	return "Login no longer valid"
}

// LoginInterrupted says "Waiting for the background service to answer again.".
func LoginInterrupted() string {
	if language() == "zh-Hans" {
		return "后台服务未响应，恢复后将自动继续。"
	}
	return "Waiting for the background service to answer again."
}

// LoginNotOpened says "The browser did not open. Copy the link and open it yourself.".
func LoginNotOpened() string {
	if language() == "zh-Hans" {
		return "无法打开浏览器，请复制链接后手动打开。"
	}
	return "The browser did not open. Copy the link and open it yourself."
}

// LoginOffline says "This PC is offline. Login continues once it is online.".
func LoginOffline() string {
	if language() == "zh-Hans" {
		return "这台电脑未联网，联网后将自动继续。"
	}
	return "This PC is offline. Login continues once it is online."
}

// LoginOpened says "Log in on the page that has opened. The rest is automatic.".
func LoginOpened() string {
	if language() == "zh-Hans" {
		return "登录页面已打开，完成登录后将自动继续。"
	}
	return "Log in on the page that has opened. The rest is automatic."
}

// LoginPreparing says "The login page is about to open.".
func LoginPreparing() string {
	if language() == "zh-Hans" {
		return "即将打开登录页面。"
	}
	return "The login page is about to open."
}

// LoginReopen says "Open Page Again".
func LoginReopen() string {
	if language() == "zh-Hans" {
		return "重新打开页面"
	}
	return "Open Page Again"
}

// LoginReplaced says "The earlier page has expired. Open the new one to log in.".
func LoginReplaced() string {
	if language() == "zh-Hans" {
		return "原登录页面已失效，请重新打开页面。"
	}
	return "The earlier page has expired. Open the new one to log in."
}

// LoginSlow says "The control server has not answered yet. Check the network connection and the address of the server.".
func LoginSlow() string {
	if language() == "zh-Hans" {
		return "控制服务器尚未响应。请检查网络连接和控制服务器的地址。"
	}
	return "The control server has not answered yet. Check the network connection and the address of the server."
}

// LoginTitle says "Log In in Your Browser".
func LoginTitle() string {
	if language() == "zh-Hans" {
		return "在浏览器中完成登录"
	}
	return "Log In in Your Browser"
}

// LoginUnsafeLink says "The control server’s login link does not use https, so it was not opened.".
func LoginUnsafeLink() string {
	if language() == "zh-Hans" {
		return "控制服务器提供的登录链接未使用 https，因此没有打开。"
	}
	return "The control server’s login link does not use https, so it was not opened."
}

// LogOut says "Log Out".
func LogOut() string {
	if language() == "zh-Hans" {
		return "退出登录"
	}
	return "Log Out"
}

// LogOutMessage says "{network} will disconnect, and its settings are kept. Log in again to reconnect.".
func LogOutMessage(network string) string {
	if language() == "zh-Hans" {
		return network + " 将断开连接，设置会保留。重新登录后即可恢复连接。"
	}
	return network + " will disconnect, and its settings are kept. Log in again to reconnect."
}

// LogOutTitle says "Log out of {network}?".
func LogOutTitle(network string) string {
	if language() == "zh-Hans" {
		return "退出 " + network + " 的登录？"
	}
	return "Log out of " + network + "?"
}

// MenuBarConnected says "{count, plural, one {# network connected} other {# networks connected}}".
func MenuBarConnected(count int) string {
	if language() == "zh-Hans" {
		return "已连接 " + number(count) + " 个网络"
	}
	return plural(count, number(count)+" network connected", number(count)+" networks connected")
}

// MenuBarConnectedAttention says "{count, plural, one {# network connected} other {# networks connected}}, {attention, plural, one {# needs attention} other {# need attention}}".
type MenuBarConnectedAttention struct {
	Count     int
	Attention int
}

func (m MenuBarConnectedAttention) String() string {
	if language() == "zh-Hans" {
		return "已连接 " + number(m.Count) + " 个网络" + "，" + number(m.Attention) + " 个需要处理"
	}
	return plural(m.Count, number(m.Count)+" network connected", number(m.Count)+" networks connected") + ", " + plural(m.Attention, number(m.Attention)+" needs attention", number(m.Attention)+" need attention")
}

// MenuCheckAutomatically says "Check for Updates Automatically".
func MenuCheckAutomatically() string {
	if language() == "zh-Hans" {
		return "自动检查更新"
	}
	return "Check for Updates Automatically"
}

// MenuCheckForUpdates says "Check for Updates…".
func MenuCheckForUpdates() string {
	if language() == "zh-Hans" {
		return "检查更新…"
	}
	return "Check for Updates…"
}

// MistakeAddress says "It has to look like 10.200.0.5/24.".
func MistakeAddress() string {
	if language() == "zh-Hans" {
		return "格式应为 10.200.0.5/24。"
	}
	return "It has to look like 10.200.0.5/24."
}

// MistakeAddressPrefix says "The number after the slash has to be from 8 to 31.".
func MistakeAddressPrefix() string {
	if language() == "zh-Hans" {
		return "斜杠后的数字应为 8 到 31。"
	}
	return "The number after the slash has to be from 8 to 31."
}

// MistakeAddressTaken says "Polynet uses this range itself. Choose another one.".
func MistakeAddressTaken() string {
	if language() == "zh-Hans" {
		return "此地址段由 Polynet 占用，请更换。"
	}
	return "Polynet uses this range itself. Choose another one."
}

// MistakeAddressUnusable says "No device can have this address. Choose another one.".
func MistakeAddressUnusable() string {
	if language() == "zh-Hans" {
		return "此地址不能用于设备，请更换。"
	}
	return "No device can have this address. Choose another one."
}

// MistakeControlServer says "It has to look like https://hs.example.com.".
func MistakeControlServer() string {
	if language() == "zh-Hans" {
		return "格式应为 https://hs.example.com。"
	}
	return "It has to look like https://hs.example.com."
}

// MistakeHostNameCharacters says "Use only letters, digits and hyphens.".
func MistakeHostNameCharacters() string {
	if language() == "zh-Hans" {
		return "只能包含字母、数字和连字符。"
	}
	return "Use only letters, digits and hyphens."
}

// MistakeHyphen says "It cannot start or end with a hyphen.".
func MistakeHyphen() string {
	if language() == "zh-Hans" {
		return "不能以连字符开头或结尾。"
	}
	return "It cannot start or end with a hyphen."
}

// MistakeMissing says "Fill this in.".
func MistakeMissing() string {
	if language() == "zh-Hans" {
		return "请填写此项。"
	}
	return "Fill this in."
}

// MistakeName says "This name cannot be used.".
func MistakeName() string {
	if language() == "zh-Hans" {
		return "此名称无法使用。"
	}
	return "This name cannot be used."
}

// MistakeNameCharacters says "Use only small letters, digits and hyphens.".
func MistakeNameCharacters() string {
	if language() == "zh-Hans" {
		return "只能包含小写字母、数字和连字符。"
	}
	return "Use only small letters, digits and hyphens."
}

// MistakeNameHidesServer says "A control server or node has a domain that ends in .{name}. Choose another name.".
func MistakeNameHidesServer(name string) string {
	if language() == "zh-Hans" {
		return "有控制服务器或节点的域名以 ." + name + " 结尾，请更换名称。"
	}
	return "A control server or node has a domain that ends in ." + name + ". Choose another name."
}

// MistakeNameReserved says "{name} is a public domain or has a special meaning. Choose another name, such as my-{name}.".
func MistakeNameReserved(name string) string {
	if language() == "zh-Hans" {
		return name + " 是公共域名后缀或保留名称，请更换，例如 my-" + name + "。"
	}
	return name + " is a public domain or has a special meaning. Choose another name, such as my-" + name + "."
}

// MistakeNode says "It has to look like tcp://node.example.com:11010.".
func MistakeNode() string {
	if language() == "zh-Hans" {
		return "格式应为 tcp://node.example.com:11010。"
	}
	return "It has to look like tcp://node.example.com:11010."
}

// MistakeNodeDuplicate says "This node is already there.".
func MistakeNodeDuplicate() string {
	if language() == "zh-Hans" {
		return "此节点已填写。"
	}
	return "This node is already there."
}

// MistakeServerInNetwork says "Names that end in .{network} lead to the devices in {network}, so this server could not be found.".
func MistakeServerInNetwork(network string) string {
	if language() == "zh-Hans" {
		return "以 ." + network + " 结尾的名称指向网络 " + network + " 内的设备，因此无法连接此服务器。"
	}
	return "Names that end in ." + network + " lead to the devices in " + network + ", so this server could not be found."
}

// MistakeTooLong says "{count, plural, one {It can have at most # character.} other {It can have at most # characters.}}".
func MistakeTooLong(count int) string {
	if language() == "zh-Hans" {
		return "最多 " + number(count) + " 个字符。"
	}
	return plural(count, "It can have at most "+number(count)+" character.", "It can have at most "+number(count)+" characters.")
}

// MoreActions says "More".
func MoreActions() string {
	if language() == "zh-Hans" {
		return "更多操作"
	}
	return "More"
}

// NetworkCannotConnectEasyTier says "Check the node addresses, the network name and the password.".
func NetworkCannotConnectEasyTier() string {
	if language() == "zh-Hans" {
		return "请检查节点地址、网络名称和密码。"
	}
	return "Check the node addresses, the network name and the password."
}

// NetworkCannotConnectTailscale says "Check the internet connection and the address of the control server.".
func NetworkCannotConnectTailscale() string {
	if language() == "zh-Hans" {
		return "请检查网络连接和控制服务器地址。"
	}
	return "Check the internet connection and the address of the control server."
}

// NetworkCannotConnectTitle says "Cannot Connect to {network}".
func NetworkCannotConnectTitle(network string) string {
	if language() == "zh-Hans" {
		return "无法连接 " + network
	}
	return "Cannot Connect to " + network
}

// NetworkConnectingMessage says "Its devices appear here once it is connected.".
func NetworkConnectingMessage() string {
	if language() == "zh-Hans" {
		return "连接后，设备将显示在此处。"
	}
	return "Its devices appear here once it is connected."
}

// NetworkConnectingTitle says "Connecting to {network}".
func NetworkConnectingTitle(network string) string {
	if language() == "zh-Hans" {
		return "正在连接 " + network
	}
	return "Connecting to " + network
}

// NetworkDevices says "Devices".
func NetworkDevices() string {
	if language() == "zh-Hans" {
		return "设备"
	}
	return "Devices"
}

// NetworkEnabled says "Connect to {network}".
func NetworkEnabled(network string) string {
	if language() == "zh-Hans" {
		return "连接 " + network
	}
	return "Connect to " + network
}

// NetworkFakeIPMessage says "A proxy on this PC or on the router gives {host} the made-up address {address}. Exclude this domain from its fake IPs.".
type NetworkFakeIPMessage struct {
	Host    string
	Address string
}

func (m NetworkFakeIPMessage) String() string {
	if language() == "zh-Hans" {
		return "本机或路由器上的代理软件为 " + m.Host + " 返回了虚假 IP 地址 " + m.Address + "。请在代理软件的设置中排除此域名。"
	}
	return "A proxy on this PC or on the router gives " + m.Host + " the made-up address " + m.Address + ". Exclude this domain from its fake IPs."
}

// NetworkInbound says "Let devices in the network reach this PC".
func NetworkInbound() string {
	if language() == "zh-Hans" {
		return "允许网络内的设备访问本机"
	}
	return "Let devices in the network reach this PC"
}

// NetworkInboundEasyTierOff says "No access control: if this is on, every device in the network can reach this PC".
func NetworkInboundEasyTierOff() string {
	if language() == "zh-Hans" {
		return "EasyTier 无访问控制，开启后网络内所有设备均可访问本机"
	}
	return "No access control: if this is on, every device in the network can reach this PC"
}

// NetworkInboundEasyTierOn says "EasyTier has no access control: every device in the network can reach this PC".
func NetworkInboundEasyTierOn() string {
	if language() == "zh-Hans" {
		return "EasyTier 无访问控制，网络内所有设备均可访问本机"
	}
	return "EasyTier has no access control: every device in the network can reach this PC"
}

// NetworkInboundTailscale says "The tailnet's access rules still apply".
func NetworkInboundTailscale() string {
	if language() == "zh-Hans" {
		return "仍受 tailnet 访问控制规则限制"
	}
	return "The tailnet's access rules still apply"
}

// NetworkLANs says "Reachable LANs".
func NetworkLANs() string {
	if language() == "zh-Hans" {
		return "可访问的局域网"
	}
	return "Reachable LANs"
}

// NetworkLogIn says "Log In in Browser".
func NetworkLogIn() string {
	if language() == "zh-Hans" {
		return "在浏览器中登录"
	}
	return "Log In in Browser"
}

// NetworkLoginExpiredMessage says "Log in again in the browser, and it connects by itself. Your other networks are not affected.".
func NetworkLoginExpiredMessage() string {
	if language() == "zh-Hans" {
		return "在浏览器中重新登录后将自动连接。其他网络不受影响。"
	}
	return "Log in again in the browser, and it connects by itself. Your other networks are not affected."
}

// NetworkLoginExpiredTitle says "Login No Longer Valid".
func NetworkLoginExpiredTitle() string {
	if language() == "zh-Hans" {
		return "登录已失效"
	}
	return "Login No Longer Valid"
}

// NetworkLoginFailedMessage says "The control server did not accept the login. Try again; your other networks are not affected.".
func NetworkLoginFailedMessage() string {
	if language() == "zh-Hans" {
		return "控制服务器拒绝了此次登录，请重试。其他网络不受影响。"
	}
	return "The control server did not accept the login. Try again; your other networks are not affected."
}

// NetworkLoginFailedTitle says "Login Failed".
func NetworkLoginFailedTitle() string {
	if language() == "zh-Hans" {
		return "登录失败"
	}
	return "Login Failed"
}

// NetworkMagicDNSOff says "Off".
func NetworkMagicDNSOff() string {
	if language() == "zh-Hans" {
		return "未启用"
	}
	return "Off"
}

// NetworkNeedsApprovalMessage says "You are logged in. It connects as soon as an admin approves this PC.".
func NetworkNeedsApprovalMessage() string {
	if language() == "zh-Hans" {
		return "已登录。管理员批准本机后将自动连接。"
	}
	return "You are logged in. It connects as soon as an admin approves this PC."
}

// NetworkNeedsApprovalTitle says "Waiting for Approval".
func NetworkNeedsApprovalTitle() string {
	if language() == "zh-Hans" {
		return "等待管理员批准"
	}
	return "Waiting for Approval"
}

// NetworkNeedsLoginMessage says "It connects by itself after you log in. Your other networks are not affected.".
func NetworkNeedsLoginMessage() string {
	if language() == "zh-Hans" {
		return "登录后将自动连接。其他网络不受影响。"
	}
	return "It connects by itself after you log in. Your other networks are not affected."
}

// NetworkNeedsLoginTitle says "Login Needed".
func NetworkNeedsLoginTitle() string {
	if language() == "zh-Hans" {
		return "需要登录"
	}
	return "Login Needed"
}

// NetworkNoDevices says "No other devices in this network".
func NetworkNoDevices() string {
	if language() == "zh-Hans" {
		return "此网络内没有其他设备"
	}
	return "No other devices in this network"
}

// NetworkPausedMessage says "Its settings are kept. Turn on the switch at the top right to connect again.".
func NetworkPausedMessage() string {
	if language() == "zh-Hans" {
		return "设置已保留，开启右上角的开关即可重新连接。"
	}
	return "Its settings are kept. Turn on the switch at the top right to connect again."
}

// NetworkPausedTitle says "{network} Is Paused".
func NetworkPausedTitle(network string) string {
	if language() == "zh-Hans" {
		return network + " 已暂停"
	}
	return network + " Is Paused"
}

// NetworkServersLost says "Direct connections to devices may still work. Others may be interrupted.".
func NetworkServersLost() string {
	if language() == "zh-Hans" {
		return "已建立的直连可能仍可用，其他连接可能中断。"
	}
	return "Direct connections to devices may still work. Others may be interrupted."
}

// NetworkStartFailedMessage says "Check the settings of this network.".
func NetworkStartFailedMessage() string {
	if language() == "zh-Hans" {
		return "请检查此网络的设置。"
	}
	return "Check the settings of this network."
}

// NetworkStartFailedTitle says "{network} Failed to Start".
func NetworkStartFailedTitle(network string) string {
	if language() == "zh-Hans" {
		return "无法启动 " + network
	}
	return network + " Failed to Start"
}

// NetworkThisMac says "This PC {address}".
func NetworkThisMac(address string) string {
	if language() == "zh-Hans" {
		return "本机 " + address
	}
	return "This PC " + address
}

// OfflineMessage says "Your networks reconnect as soon as it is back online.".
func OfflineMessage() string {
	if language() == "zh-Hans" {
		return "联网后，各网络将自动恢复连接。"
	}
	return "Your networks reconnect as soon as it is back online."
}

// OfflineTitle says "This PC Is Offline".
func OfflineTitle() string {
	if language() == "zh-Hans" {
		return "这台电脑未联网"
	}
	return "This PC Is Offline"
}

// Ok says "OK".
func Ok() string {
	if language() == "zh-Hans" {
		return "好"
	}
	return "OK"
}

// OpenSystemSettings says "Open System Settings…".
//
// Deprecated: it has words of the Mac (en: 'System Settings'). Add openSystemSettingsWindows.
func OpenSystemSettings() string {
	if language() == "zh-Hans" {
		return "打开系统设置…"
	}
	return "Open System Settings…"
}

// OverviewAllPaused says "All Networks Are Paused".
func OverviewAllPaused() string {
	if language() == "zh-Hans" {
		return "所有网络均已暂停"
	}
	return "All Networks Are Paused"
}

// OverviewAllPausedMessage says "Their settings are kept. Turn one on to connect again.".
func OverviewAllPausedMessage() string {
	if language() == "zh-Hans" {
		return "设置已保留，开启网络后即可重新连接。"
	}
	return "Their settings are kept. Turn one on to connect again."
}

// OverviewCannotConnect says "{network} cannot connect".
func OverviewCannotConnect(network string) string {
	if language() == "zh-Hans" {
		return network + " 无法连接"
	}
	return network + " cannot connect"
}

// OverviewConnected says "{count, plural, one {# Network Connected} other {# Networks Connected}}".
func OverviewConnected(count int) string {
	if language() == "zh-Hans" {
		return "已连接 " + number(count) + " 个网络"
	}
	return plural(count, number(count)+" Network Connected", number(count)+" Networks Connected")
}

// OverviewConnecting says "Connecting".
func OverviewConnecting() string {
	if language() == "zh-Hans" {
		return "正在连接"
	}
	return "Connecting"
}

// OverviewDevices says "{online, plural, one {# device online} other {# devices online}}".
func OverviewDevices(online int) string {
	if language() == "zh-Hans" {
		return number(online) + " 台设备在线"
	}
	return plural(online, number(online)+" device online", number(online)+" devices online")
}

// OverviewDevicesOffline says "{online, plural, one {# device online} other {# devices online}}, {offline, plural, one {# offline} other {# offline}}".
type OverviewDevicesOffline struct {
	Online  int
	Offline int
}

func (m OverviewDevicesOffline) String() string {
	if language() == "zh-Hans" {
		return number(m.Online) + " 台设备在线" + "，" + number(m.Offline) + " 台离线"
	}
	return plural(m.Online, number(m.Online)+" device online", number(m.Online)+" devices online") + ", " + plural(m.Offline, number(m.Offline)+" offline", number(m.Offline)+" offline")
}

// OverviewDevicesPaused says "{online, plural, one {# device online} other {# devices online}}, {network} is paused".
func OverviewDevicesPaused(online int, network string) string {
	if language() == "zh-Hans" {
		return number(online) + " 台设备在线" + "，" + network + " 已暂停"
	}
	return plural(online, number(online)+" device online", number(online)+" devices online") + ", " + network + " is paused"
}

// OverviewDevicesSeveralPaused says "{online, plural, one {# device online} other {# devices online}}, {count, plural, one {# network} other {# networks}} paused".
type OverviewDevicesSeveralPaused struct {
	Online int
	Count  int
}

func (m OverviewDevicesSeveralPaused) String() string {
	if language() == "zh-Hans" {
		return number(m.Online) + " 台设备在线" + "，" + number(m.Count) + " 个网络" + "已暂停"
	}
	return plural(m.Online, number(m.Online)+" device online", number(m.Online)+" devices online") + ", " + plural(m.Count, number(m.Count)+" network", number(m.Count)+" networks") + " paused"
}

// OverviewFailed says "{network} failed to start".
func OverviewFailed(network string) string {
	if language() == "zh-Hans" {
		return network + " 无法启动"
	}
	return network + " failed to start"
}

// OverviewLoginExpired says "{network} needs a new login".
func OverviewLoginExpired(network string) string {
	if language() == "zh-Hans" {
		return network + " 需要重新登录"
	}
	return network + " needs a new login"
}

// OverviewNeedsApproval says "{network} is waiting for approval".
func OverviewNeedsApproval(network string) string {
	if language() == "zh-Hans" {
		return network + " 等待管理员批准"
	}
	return network + " is waiting for approval"
}

// OverviewNeedsLogin says "{network} needs a login".
func OverviewNeedsLogin(network string) string {
	if language() == "zh-Hans" {
		return network + " 需要登录"
	}
	return network + " needs a login"
}

// OverviewNoneConnected says "No Networks Connected".
func OverviewNoneConnected() string {
	if language() == "zh-Hans" {
		return "没有已连接的网络"
	}
	return "No Networks Connected"
}

// OverviewSeveralTroubles says "{count, plural, one {# network needs} other {# networks need}} attention".
func OverviewSeveralTroubles(count int) string {
	if language() == "zh-Hans" {
		return number(count) + " 个网络" + "需要处理"
	}
	return plural(count, number(count)+" network needs", number(count)+" networks need") + " attention"
}

// OverviewUpdating says "Reconnecting".
func OverviewUpdating() string {
	if language() == "zh-Hans" {
		return "正在重新连接"
	}
	return "Reconnecting"
}

// OverviewUpdatingMessage says "Your networks are back as soon as the background service is updated".
func OverviewUpdatingMessage() string {
	if language() == "zh-Hans" {
		return "后台服务更新完成后自动恢复"
	}
	return "Your networks are back as soon as the background service is updated"
}

// PanelLogIn says "Log In".
func PanelLogIn() string {
	if language() == "zh-Hans" {
		return "登录"
	}
	return "Log In"
}

// PanelLogInTo says "Log in to {network}".
func PanelLogInTo(network string) string {
	if language() == "zh-Hans" {
		return "登录 " + network
	}
	return "Log in to " + network
}

// PanelNetworkConnected says "{kind} · {online, plural, one {# device online} other {# devices online}}".
func PanelNetworkConnected(kind string, online int) string {
	if language() == "zh-Hans" {
		return kind + " · " + number(online) + " 台在线"
	}
	return kind + " · " + plural(online, number(online)+" device online", number(online)+" devices online")
}

// PanelNetworkPaused says "Paused, settings are kept".
func PanelNetworkPaused() string {
	if language() == "zh-Hans" {
		return "已暂停，设置已保留"
	}
	return "Paused, settings are kept"
}

// PanelOpenWindow says "Open Main Window".
func PanelOpenWindow() string {
	if language() == "zh-Hans" {
		return "打开主窗口"
	}
	return "Open Main Window"
}

// PanelSearch says "Search devices by name or address".
func PanelSearch() string {
	if language() == "zh-Hans" {
		return "搜索设备名称或地址"
	}
	return "Search devices by name or address"
}

// ProblemAppChanged says "Polynet is damaged or was changed, so it did not run.".
func ProblemAppChanged() string {
	if language() == "zh-Hans" {
		return "Polynet 已损坏或被修改，因此没有运行。"
	}
	return "Polynet is damaged or was changed, so it did not run."
}

// ProblemAppChangedAdvice says "Download Polynet again.".
func ProblemAppChangedAdvice() string {
	if language() == "zh-Hans" {
		return "请重新下载 Polynet。"
	}
	return "Download Polynet again."
}

// ProblemConfigDuplicate says "The configuration file has the same value twice: {field}.".
func ProblemConfigDuplicate(field string) string {
	if language() == "zh-Hans" {
		return "配置文件中有重复的值：" + field + "。"
	}
	return "The configuration file has the same value twice: " + field + "."
}

// ProblemConfigInvalid says "The configuration file has a value that is not valid: {field}.".
func ProblemConfigInvalid(field string) string {
	if language() == "zh-Hans" {
		return "配置文件中的值无效：" + field + "。"
	}
	return "The configuration file has a value that is not valid: " + field + "."
}

// ProblemConfigKind says "The configuration file has to say either Tailscale or EasyTier for {field}. To change it, remove the network and join it again.".
func ProblemConfigKind(field string) string {
	if language() == "zh-Hans" {
		return "配置文件中 " + field + " 的网络类型有误。如需更换类型，请移除该网络后重新加入。"
	}
	return "The configuration file has to say either Tailscale or EasyTier for " + field + ". To change it, remove the network and join it again."
}

// ProblemConfigMissing says "The configuration file lacks a value: {field}.".
func ProblemConfigMissing(field string) string {
	if language() == "zh-Hans" {
		return "配置文件中缺少一项：" + field + "。"
	}
	return "The configuration file lacks a value: " + field + "."
}

// ProblemConfigName says "The configuration file has a network name that cannot be used: {field}.".
func ProblemConfigName(field string) string {
	if language() == "zh-Hans" {
		return "配置文件中的网络名称无法使用：" + field + "。"
	}
	return "The configuration file has a network name that cannot be used: " + field + "."
}

// ProblemConfigSyntax says "The configuration file cannot be read: {detail}".
func ProblemConfigSyntax(detail string) string {
	if language() == "zh-Hans" {
		return "配置文件无法读取：" + detail
	}
	return "The configuration file cannot be read: " + detail
}

// ProblemConfigUnknownField says "The configuration file has a setting that does not exist: {field}.".
func ProblemConfigUnknownField(field string) string {
	if language() == "zh-Hans" {
		return "配置文件中有无法识别的设置：" + field + "。"
	}
	return "The configuration file has a setting that does not exist: " + field + "."
}

// ProblemDataNotDeleted says "Could not delete {path}. You can delete it yourself.".
func ProblemDataNotDeleted(path string) string {
	if language() == "zh-Hans" {
		return "无法删除 " + path + "，你可以手动删除它。"
	}
	return "Could not delete " + path + ". You can delete it yourself."
}

// ProblemDetails says "Details".
func ProblemDetails() string {
	if language() == "zh-Hans" {
		return "详细信息"
	}
	return "Details"
}

// ProblemDeviceNotRemoved says "This PC is still in the device list of {networks}. Remove it in the admin console: login.tailscale.com for Tailscale, or your own server for Headscale.".
func ProblemDeviceNotRemoved(networks string) string {
	if language() == "zh-Hans" {
		return networks + " 的设备列表中仍有这台电脑。请在管理后台中删除它：Tailscale 在 login.tailscale.com，Headscale 在它自己的服务器上。"
	}
	return "This PC is still in the device list of " + networks + ". Remove it in the admin console: login.tailscale.com for Tailscale, or your own server for Headscale."
}

// ProblemDeviceNotRemovedUnknown says "This PC may still be in the device lists of your tailnets. Remove it in the admin console: login.tailscale.com for Tailscale, or your own server for Headscale.".
func ProblemDeviceNotRemovedUnknown() string {
	if language() == "zh-Hans" {
		return "Tailscale 网络的设备列表中可能仍有这台电脑。请在管理后台中删除它：Tailscale 在 login.tailscale.com，Headscale 在它自己的服务器上。"
	}
	return "This PC may still be in the device lists of your tailnets. Remove it in the admin console: login.tailscale.com for Tailscale, or your own server for Headscale."
}

// ProblemInstallFailed says "Something went wrong during the installation.".
func ProblemInstallFailed() string {
	if language() == "zh-Hans" {
		return "安装时出现问题。"
	}
	return "Something went wrong during the installation."
}

// ProblemLoginFailed says "The control server refused the login.".
func ProblemLoginFailed() string {
	if language() == "zh-Hans" {
		return "控制服务器拒绝了此次登录。"
	}
	return "The control server refused the login."
}

// ProblemLoginNotSupported says "{network} is an EasyTier network, which has no login.".
func ProblemLoginNotSupported(network string) string {
	if language() == "zh-Hans" {
		return network + " 是 EasyTier 网络，无需登录。"
	}
	return network + " is an EasyTier network, which has no login."
}

// ProblemNeedsRoot says "Polynet did not get an administrator’s permission.".
func ProblemNeedsRoot() string {
	if language() == "zh-Hans" {
		return "没有取得管理员权限。"
	}
	return "Polynet did not get an administrator’s permission."
}

// ProblemNetworkExists says "The name {network} is already in use.".
func ProblemNetworkExists(network string) string {
	if language() == "zh-Hans" {
		return "名称 " + network + " 已被使用，请更换。"
	}
	return "The name " + network + " is already in use."
}

// ProblemNetworkNotConnected says "{network} is not connected.".
func ProblemNetworkNotConnected(network string) string {
	if language() == "zh-Hans" {
		return network + " 未连接。"
	}
	return network + " is not connected."
}

// ProblemNetworkNotFound says "{network} is not there any more. It may have been removed.".
func ProblemNetworkNotFound(network string) string {
	if language() == "zh-Hans" {
		return "网络 " + network + " 不存在，可能已被移除。"
	}
	return network + " is not there any more. It may have been removed."
}

// ProblemNetworkPaused says "{network} is paused. Turn it on first.".
func ProblemNetworkPaused(network string) string {
	if language() == "zh-Hans" {
		return network + " 已暂停，请先开启。"
	}
	return network + " is paused. Turn it on first."
}

// ProblemNewVersionNotStarted says "The new version did not start.".
func ProblemNewVersionNotStarted() string {
	if language() == "zh-Hans" {
		return "新版本未能启动。"
	}
	return "The new version did not start."
}

// ProblemNoResult says "The operation ended unexpectedly.".
func ProblemNoResult() string {
	if language() == "zh-Hans" {
		return "操作意外中断。"
	}
	return "The operation ended unexpectedly."
}

// ProblemOperatorNotAdded says "The background service is installed, but the account {user} could not be allowed to use it. Try again.".
func ProblemOperatorNotAdded(user string) string {
	if language() == "zh-Hans" {
		return "后台服务已安装，但未能允许账户 " + user + " 使用 Polynet。请重试。"
	}
	return "The background service is installed, but the account " + user + " could not be allowed to use it. Try again."
}

// ProblemOtherDaemon says "Another Polynet daemon is running that the system did not start. Quit it first.".
func ProblemOtherDaemon() string {
	if language() == "zh-Hans" {
		return "另一个不是由系统启动的 Polynet 后台程序正在运行。请先退出它。"
	}
	return "Another Polynet daemon is running that the system did not start. Quit it first."
}

// ProblemServiceBusy says "Another program is installing, updating or uninstalling Polynet. Try again later.".
func ProblemServiceBusy() string {
	if language() == "zh-Hans" {
		return "另一个程序正在安装、更新或卸载 Polynet，请稍后重试。"
	}
	return "Another program is installing, updating or uninstalling Polynet. Try again later."
}

// ProblemServiceNotInstalled says "Background Service Not Installed".
func ProblemServiceNotInstalled() string {
	if language() == "zh-Hans" {
		return "未安装后台服务"
	}
	return "Background Service Not Installed"
}

// ProblemServiceNotStarted says "It was started but did not answer.".
func ProblemServiceNotStarted() string {
	if language() == "zh-Hans" {
		return "后台服务启动后没有响应。"
	}
	return "It was started but did not answer."
}

// ProblemServiceRefused says "The system did not accept the background service. It may be turned off.".
func ProblemServiceRefused() string {
	if language() == "zh-Hans" {
		return "系统没有接受后台服务，Polynet 可能已被关闭。"
	}
	return "The system did not accept the background service. It may be turned off."
}

// ProblemServiceRefusedAdvice says "Look for Polynet in System Settings > General > Login Items & Extensions.".
//
// Deprecated: it has words of the Mac (en: 'System Settings'). Add problemServiceRefusedAdviceWindows.
func ProblemServiceRefusedAdvice() string {
	if language() == "zh-Hans" {
		return "请查看系统设置 > 通用 > 登录项与扩展。"
	}
	return "Look for Polynet in System Settings > General > Login Items & Extensions."
}

// ProblemServiceStartFailed says "Something went wrong while starting it.".
func ProblemServiceStartFailed() string {
	if language() == "zh-Hans" {
		return "启动时出现问题。"
	}
	return "Something went wrong while starting it."
}

// ProblemStartFailed says "{network} could not start: {detail}".
type ProblemStartFailed struct {
	Network string
	Detail  string
}

func (m ProblemStartFailed) String() string {
	if language() == "zh-Hans" {
		return m.Network + " 无法启动：" + m.Detail
	}
	return m.Network + " could not start: " + m.Detail
}

// ProblemUninstallFailed says "Something went wrong while uninstalling.".
func ProblemUninstallFailed() string {
	if language() == "zh-Hans" {
		return "卸载时出现问题。"
	}
	return "Something went wrong while uninstalling."
}

// ProblemUpdateFailed says "Something went wrong during the update.".
func ProblemUpdateFailed() string {
	if language() == "zh-Hans" {
		return "更新时出现问题。"
	}
	return "Something went wrong during the update."
}

// ProblemUpdateInterrupted says "The update was interrupted, perhaps because the PC was turned off.".
func ProblemUpdateInterrupted() string {
	if language() == "zh-Hans" {
		return "更新中断了，可能是因为电脑关机或断电。"
	}
	return "The update was interrupted, perhaps because the PC was turned off."
}

// ProblemUserNotFound says "There is no account {user} on this PC.".
func ProblemUserNotFound(user string) string {
	if language() == "zh-Hans" {
		return "这台电脑上没有账户 " + user + "。"
	}
	return "There is no account " + user + " on this PC."
}

// Quit says "Quit".
func Quit() string {
	if language() == "zh-Hans" {
		return "退出"
	}
	return "Quit"
}

// RegionAmsterdam says "Amsterdam".
func RegionAmsterdam() string {
	if language() == "zh-Hans" {
		return "阿姆斯特丹"
	}
	return "Amsterdam"
}

// RegionAshburn says "Ashburn".
func RegionAshburn() string {
	if language() == "zh-Hans" {
		return "阿什本"
	}
	return "Ashburn"
}

// RegionChicago says "Chicago".
func RegionChicago() string {
	if language() == "zh-Hans" {
		return "芝加哥"
	}
	return "Chicago"
}

// RegionDallas says "Dallas".
func RegionDallas() string {
	if language() == "zh-Hans" {
		return "达拉斯"
	}
	return "Dallas"
}

// RegionDenver says "Denver".
func RegionDenver() string {
	if language() == "zh-Hans" {
		return "丹佛"
	}
	return "Denver"
}

// RegionDubai says "Dubai".
func RegionDubai() string {
	if language() == "zh-Hans" {
		return "迪拜"
	}
	return "Dubai"
}

// RegionFrankfurt says "Frankfurt".
func RegionFrankfurt() string {
	if language() == "zh-Hans" {
		return "法兰克福"
	}
	return "Frankfurt"
}

// RegionHelsinki says "Helsinki".
func RegionHelsinki() string {
	if language() == "zh-Hans" {
		return "赫尔辛基"
	}
	return "Helsinki"
}

// RegionHongKong says "Hong Kong".
func RegionHongKong() string {
	if language() == "zh-Hans" {
		return "香港"
	}
	return "Hong Kong"
}

// RegionJohannesburg says "Johannesburg".
func RegionJohannesburg() string {
	if language() == "zh-Hans" {
		return "约翰内斯堡"
	}
	return "Johannesburg"
}

// RegionLondon says "London".
func RegionLondon() string {
	if language() == "zh-Hans" {
		return "伦敦"
	}
	return "London"
}

// RegionLosAngeles says "Los Angeles".
func RegionLosAngeles() string {
	if language() == "zh-Hans" {
		return "洛杉矶"
	}
	return "Los Angeles"
}

// RegionMadrid says "Madrid".
func RegionMadrid() string {
	if language() == "zh-Hans" {
		return "马德里"
	}
	return "Madrid"
}

// RegionMiami says "Miami".
func RegionMiami() string {
	if language() == "zh-Hans" {
		return "迈阿密"
	}
	return "Miami"
}

// RegionMumbai says "Mumbai".
func RegionMumbai() string {
	if language() == "zh-Hans" {
		return "孟买"
	}
	return "Mumbai"
}

// RegionNairobi says "Nairobi".
func RegionNairobi() string {
	if language() == "zh-Hans" {
		return "内罗毕"
	}
	return "Nairobi"
}

// RegionNewYorkCity says "New York City".
func RegionNewYorkCity() string {
	if language() == "zh-Hans" {
		return "纽约"
	}
	return "New York City"
}

// RegionNuremberg says "Nuremberg".
func RegionNuremberg() string {
	if language() == "zh-Hans" {
		return "纽伦堡"
	}
	return "Nuremberg"
}

// RegionParis says "Paris".
func RegionParis() string {
	if language() == "zh-Hans" {
		return "巴黎"
	}
	return "Paris"
}

// RegionSanFrancisco says "San Francisco".
func RegionSanFrancisco() string {
	if language() == "zh-Hans" {
		return "旧金山"
	}
	return "San Francisco"
}

// RegionSaoPaulo says "São Paulo".
func RegionSaoPaulo() string {
	if language() == "zh-Hans" {
		return "圣保罗"
	}
	return "São Paulo"
}

// RegionSeattle says "Seattle".
func RegionSeattle() string {
	if language() == "zh-Hans" {
		return "西雅图"
	}
	return "Seattle"
}

// RegionSingapore says "Singapore".
func RegionSingapore() string {
	if language() == "zh-Hans" {
		return "新加坡"
	}
	return "Singapore"
}

// RegionSydney says "Sydney".
func RegionSydney() string {
	if language() == "zh-Hans" {
		return "悉尼"
	}
	return "Sydney"
}

// RegionTokyo says "Tokyo".
func RegionTokyo() string {
	if language() == "zh-Hans" {
		return "东京"
	}
	return "Tokyo"
}

// RegionToronto says "Toronto".
func RegionToronto() string {
	if language() == "zh-Hans" {
		return "多伦多"
	}
	return "Toronto"
}

// RegionWarsaw says "Warsaw".
func RegionWarsaw() string {
	if language() == "zh-Hans" {
		return "华沙"
	}
	return "Warsaw"
}

// RelayNoteAnother says "There is no direct path, so data goes through another device in the network and latency may be higher. A direct connection is used as soon as possible.".
func RelayNoteAnother() string {
	if language() == "zh-Hans" {
		return "无法直连，数据由网络内的其他设备转发，延迟可能较高。可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through another device in the network and latency may be higher. A direct connection is used as soon as possible."
}

// RelayNoteAnotherEncrypted says "There is no direct path, so data goes through another device in the network and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.".
func RelayNoteAnotherEncrypted() string {
	if language() == "zh-Hans" {
		return "无法直连，数据由网络内的其他设备转发，延迟可能较高。内容全程加密，可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through another device in the network and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible."
}

// RelayNoteDevice says "There is no direct path, so data goes through {device} in the same network and latency may be higher. A direct connection is used as soon as possible.".
func RelayNoteDevice(device string) string {
	if language() == "zh-Hans" {
		return "无法直连，数据由网络内的 " + device + " 转发，延迟可能较高。可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through " + device + " in the same network and latency may be higher. A direct connection is used as soon as possible."
}

// RelayNoteDeviceEncrypted says "There is no direct path, so data goes through {device} in the same network and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.".
func RelayNoteDeviceEncrypted(device string) string {
	if language() == "zh-Hans" {
		return "无法直连，数据由网络内的 " + device + " 转发，延迟可能较高。内容全程加密，可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through " + device + " in the same network and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible."
}

// RelayNoteServer says "There is no direct path, so data goes through a relay server and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.".
func RelayNoteServer() string {
	if language() == "zh-Hans" {
		return "无法直连，数据经中转服务器转发，延迟可能较高。内容全程加密，可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through a relay server and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible."
}

// RelayNoteUnknown says "There is no direct path, so data goes through a relay and latency may be higher. A direct connection is used as soon as possible.".
func RelayNoteUnknown() string {
	if language() == "zh-Hans" {
		return "无法直连，数据经中转转发，延迟可能较高。可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through a relay and latency may be higher. A direct connection is used as soon as possible."
}

// RelayNoteUnknownEncrypted says "There is no direct path, so data goes through a relay and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible.".
func RelayNoteUnknownEncrypted() string {
	if language() == "zh-Hans" {
		return "无法直连，数据经中转转发，延迟可能较高。内容全程加密，可直连时将自动切换。"
	}
	return "There is no direct path, so data goes through a relay and latency may be higher. It stays encrypted all the way. A direct connection is used as soon as possible."
}

// Remove says "Remove".
func Remove() string {
	if language() == "zh-Hans" {
		return "移除"
	}
	return "Remove"
}

// RemoveEasyTierMessage says "This deletes the settings of this network. To join again, you need its name and password.".
func RemoveEasyTierMessage() string {
	if language() == "zh-Hans" {
		return "将断开连接，并删除此网络的设置。重新加入时需要再次填写网络名称和密码。"
	}
	return "This deletes the settings of this network. To join again, you need its name and password."
}

// RemoveNetwork says "Remove Network…".
func RemoveNetwork() string {
	if language() == "zh-Hans" {
		return "移除网络…"
	}
	return "Remove Network…"
}

// RemovePausedMessage says "This deletes the settings and the login of this network. To join again, you have to log in.".
func RemovePausedMessage() string {
	if language() == "zh-Hans" {
		return "将删除此网络的设置和登录信息。重新加入时需要再次登录。"
	}
	return "This deletes the settings and the login of this network. To join again, you have to log in."
}

// RemoveTailscaleMessage says "This logs out and deletes the settings of this network. To join again, you have to log in.".
func RemoveTailscaleMessage() string {
	if language() == "zh-Hans" {
		return "将退出登录，并删除此网络的设置。重新加入时需要再次登录。"
	}
	return "This logs out and deletes the settings of this network. To join again, you have to log in."
}

// RemoveTitle says "Remove {network}?".
func RemoveTitle(network string) string {
	if language() == "zh-Hans" {
		return "移除 " + network + "？"
	}
	return "Remove " + network + "?"
}

// Retry says "Try Again".
func Retry() string {
	if language() == "zh-Hans" {
		return "重试"
	}
	return "Try Again"
}

// Save says "Save".
func Save() string {
	if language() == "zh-Hans" {
		return "保存"
	}
	return "Save"
}

// SearchFailedMessage says "Try again in a moment.".
func SearchFailedMessage() string {
	if language() == "zh-Hans" {
		return "请稍后重试。"
	}
	return "Try again in a moment."
}

// SearchFailedTitle says "Could Not Look This Up".
func SearchFailedTitle() string {
	if language() == "zh-Hans" {
		return "无法查询"
	}
	return "Could Not Look This Up"
}

// SearchNothingMessage says "Check the name or the address.".
func SearchNothingMessage() string {
	if language() == "zh-Hans" {
		return "请检查名称或地址。"
	}
	return "Check the name or the address."
}

// SearchNothingTitle says "No Device Found".
func SearchNothingTitle() string {
	if language() == "zh-Hans" {
		return "没有找到设备"
	}
	return "No Device Found"
}

// ServiceFailedTitle says "Cannot Read the Network Status".
func ServiceFailedTitle() string {
	if language() == "zh-Hans" {
		return "无法读取网络状态"
	}
	return "Cannot Read the Network Status"
}

// ServiceInstallFailedTitle says "Cannot Install the Background Service".
func ServiceInstallFailedTitle() string {
	if language() == "zh-Hans" {
		return "无法安装后台服务"
	}
	return "Cannot Install the Background Service"
}

// ServiceInstallingMessage says "Polynet joins your network when it is done.".
func ServiceInstallingMessage() string {
	if language() == "zh-Hans" {
		return "完成后将继续加入网络。"
	}
	return "Polynet joins your network when it is done."
}

// ServiceInstallingTitle says "Installing the Background Service".
func ServiceInstallingTitle() string {
	if language() == "zh-Hans" {
		return "正在安装后台服务"
	}
	return "Installing the Background Service"
}

// ServiceMisconfiguredAdvice says "Polynet continues by itself once the file is fixed.".
func ServiceMisconfiguredAdvice() string {
	if language() == "zh-Hans" {
		return "修正后将自动恢复连接。"
	}
	return "Polynet continues by itself once the file is fixed."
}

// ServiceMisconfiguredMore says "{count, plural, one {There is # more error.} other {There are # more errors.}}".
func ServiceMisconfiguredMore(count int) string {
	if language() == "zh-Hans" {
		return "另有 " + number(count) + " 项错误。"
	}
	return plural(count, "There is "+number(count)+" more error.", "There are "+number(count)+" more errors.")
}

// ServiceMisconfiguredTitle says "Configuration File Has Errors".
func ServiceMisconfiguredTitle() string {
	if language() == "zh-Hans" {
		return "配置文件有错误"
	}
	return "Configuration File Has Errors"
}

// ServiceNotAllowedAdvice says "Ask an administrator to run this command in a terminal opened as administrator:".
func ServiceNotAllowedAdvice() string {
	if language() == "zh-Hans" {
		return "请管理员以管理员身份打开终端，运行以下命令："
	}
	return "Ask an administrator to run this command in a terminal opened as administrator:"
}

// ServiceNotAllowedMessage says "Your account is not an administrator of this PC.".
func ServiceNotAllowedMessage() string {
	if language() == "zh-Hans" {
		return "你的账户不是这台电脑的管理员。"
	}
	return "Your account is not an administrator of this PC."
}

// ServiceNotAllowedOperators says "Ask an administrator to add it to the operators in the configuration file.".
func ServiceNotAllowedOperators() string {
	if language() == "zh-Hans" {
		return "请管理员将此账户加入配置文件的 operators。"
	}
	return "Ask an administrator to add it to the operators in the configuration file."
}

// ServiceNotAllowedTitle says "Administrator Approval Needed".
func ServiceNotAllowedTitle() string {
	if language() == "zh-Hans" {
		return "需要管理员允许"
	}
	return "Administrator Approval Needed"
}

// ServiceOutdatedMessage says "Run the Polynet installer again.".
func ServiceOutdatedMessage() string {
	if language() == "zh-Hans" {
		return "请重新运行 Polynet 的安装包。"
	}
	return "Run the Polynet installer again."
}

// ServiceOutdatedNetworks says "Connected networks keep working. They disconnect briefly during the update.".
func ServiceOutdatedNetworks() string {
	if language() == "zh-Hans" {
		return "已连接的网络不受影响，更新时会短暂断开。"
	}
	return "Connected networks keep working. They disconnect briefly during the update."
}

// ServiceOutdatedTitle says "Background Service Too Old".
func ServiceOutdatedTitle() string {
	if language() == "zh-Hans" {
		return "后台服务版本过旧"
	}
	return "Background Service Too Old"
}

// ServiceRetry says "Retry…".
func ServiceRetry() string {
	if language() == "zh-Hans" {
		return "重试…"
	}
	return "Retry…"
}

// ServiceStart says "Start".
func ServiceStart() string {
	if language() == "zh-Hans" {
		return "启动"
	}
	return "Start"
}

// ServiceStartFailedTitle says "Cannot Start the Background Service".
func ServiceStartFailedTitle() string {
	if language() == "zh-Hans" {
		return "无法启动后台服务"
	}
	return "Cannot Start the Background Service"
}

// ServiceStartingMessage says "Your networks reconnect when it is done.".
func ServiceStartingMessage() string {
	if language() == "zh-Hans" {
		return "启动后自动恢复连接。"
	}
	return "Your networks reconnect when it is done."
}

// ServiceStartingTitle says "Starting the Background Service".
func ServiceStartingTitle() string {
	if language() == "zh-Hans" {
		return "正在启动后台服务"
	}
	return "Starting the Background Service"
}

// ServiceStoppedMessage says "It starts again by itself.\nIf it does not come back, restart your PC.".
func ServiceStoppedMessage() string {
	if language() == "zh-Hans" {
		return "它会自动重新启动。\n如果一直没有恢复，请重新启动电脑。"
	}
	return "It starts again by itself.\nIf it does not come back, restart your PC."
}

// ServiceStoppedTitle says "Background Service Not Running".
func ServiceStoppedTitle() string {
	if language() == "zh-Hans" {
		return "后台服务未运行"
	}
	return "Background Service Not Running"
}

// ServiceTurnedOffDetail says "It is turned off in System Settings".
//
// Deprecated: it has words of the Mac (en: 'System Settings'). Add serviceTurnedOffDetailWindows.
func ServiceTurnedOffDetail() string {
	if language() == "zh-Hans" {
		return "已在系统设置中被关闭"
	}
	return "It is turned off in System Settings"
}

// ServiceTurnedOffMessage says "Polynet is turned off in System Settings, under Login Items & Extensions. Once you turn it on, the service starts by itself.".
//
// Deprecated: it has words of the Mac (en: 'System Settings'). Add serviceTurnedOffMessageWindows.
func ServiceTurnedOffMessage() string {
	if language() == "zh-Hans" {
		return "Polynet 已在系统设置的“登录项与扩展”中被关闭。重新打开后，后台服务会自动启动。"
	}
	return "Polynet is turned off in System Settings, under Login Items & Extensions. Once you turn it on, the service starts by itself."
}

// ServiceTurnedOffOpen says "Open Settings…".
//
// Deprecated: it has words of the Mac (zh-Hans: '系统设置'). Add serviceTurnedOffOpenWindows.
func ServiceTurnedOffOpen() string {
	if language() == "zh-Hans" {
		return "打开系统设置…"
	}
	return "Open Settings…"
}

// ServiceTurnedOffTitle says "Won't Start After a Restart".
func ServiceTurnedOffTitle() string {
	if language() == "zh-Hans" {
		return "重启后不会自动启动"
	}
	return "Won't Start After a Restart"
}

// ServiceUpdate says "Update…".
func ServiceUpdate() string {
	if language() == "zh-Hans" {
		return "更新…"
	}
	return "Update…"
}

// ServiceUpdateDetail says "Networks disconnect briefly during the update".
func ServiceUpdateDetail() string {
	if language() == "zh-Hans" {
		return "更新时网络会短暂断开"
	}
	return "Networks disconnect briefly during the update"
}

// ServiceUpdateFailedBefore says "The last update did not work".
func ServiceUpdateFailedBefore() string {
	if language() == "zh-Hans" {
		return "上次更新没有成功"
	}
	return "The last update did not work"
}

// ServiceUpdateFailedDetail says "The previous version is still running".
func ServiceUpdateFailedDetail() string {
	if language() == "zh-Hans" {
		return "原来的版本仍在运行"
	}
	return "The previous version is still running"
}

// ServiceUpdateFailedTitle says "Service Update Failed".
func ServiceUpdateFailedTitle() string {
	if language() == "zh-Hans" {
		return "后台服务更新失败"
	}
	return "Service Update Failed"
}

// ServiceUpdateTitle says "Service Update Available".
func ServiceUpdateTitle() string {
	if language() == "zh-Hans" {
		return "后台服务有新版本"
	}
	return "Service Update Available"
}

// ServiceUpdatingDetail says "Networks reconnect when it is done".
func ServiceUpdatingDetail() string {
	if language() == "zh-Hans" {
		return "完成后自动恢复连接"
	}
	return "Networks reconnect when it is done"
}

// ServiceUpdatingMessage says "Your networks reconnect when it is done.".
func ServiceUpdatingMessage() string {
	if language() == "zh-Hans" {
		return "完成后自动恢复连接。"
	}
	return "Your networks reconnect when it is done."
}

// ServiceUpdatingTitle says "Updating the Service".
func ServiceUpdatingTitle() string {
	if language() == "zh-Hans" {
		return "正在更新后台服务"
	}
	return "Updating the Service"
}

// SettingsNote says "Saving reconnects this network. The others are not affected.".
func SettingsNote() string {
	if language() == "zh-Hans" {
		return "保存后该网络将重新连接，其他网络不受影响。"
	}
	return "Saving reconnects this network. The others are not affected."
}

// SettingsTitle says "Settings of {network}".
func SettingsTitle(network string) string {
	if language() == "zh-Hans" {
		return network + " 设置"
	}
	return "Settings of " + network
}

// ShowInFinder says "Show in Finder".
//
// Deprecated: it has words of the Mac (en: 'Finder'). Add showInFinderWindows.
func ShowInFinder() string {
	if language() == "zh-Hans" {
		return "在访达中显示"
	}
	return "Show in Finder"
}

// SidebarDevices says "Devices".
func SidebarDevices() string {
	if language() == "zh-Hans" {
		return "设备"
	}
	return "Devices"
}

// SidebarNetworks says "Networks".
func SidebarNetworks() string {
	if language() == "zh-Hans" {
		return "网络"
	}
	return "Networks"
}

// SidebarOverview says "Overview".
func SidebarOverview() string {
	if language() == "zh-Hans" {
		return "概览"
	}
	return "Overview"
}

// Speeds says "↓ {download} ↑ {upload}".
type Speeds struct {
	Download string
	Upload   string
}

func (m Speeds) String() string {
	if language() == "zh-Hans" {
		return "下载 " + m.Download + "，上传 " + m.Upload
	}
	return "↓ " + m.Download + " ↑ " + m.Upload
}

// StateFailing says "The background service does not work now.".
func StateFailing() string {
	if language() == "zh-Hans" {
		return "后台服务目前无法正常运行。"
	}
	return "The background service does not work now."
}

// StateNothingInstalled says "Nothing was installed.".
func StateNothingInstalled() string {
	if language() == "zh-Hans" {
		return "未安装任何内容。"
	}
	return "Nothing was installed."
}

// StateNotInstalled says "The background service is not installed now.".
func StateNotInstalled() string {
	if language() == "zh-Hans" {
		return "后台服务目前没有安装。"
	}
	return "The background service is not installed now."
}

// StatePreviousRuns says "The previous version is still running.".
func StatePreviousRuns() string {
	if language() == "zh-Hans" {
		return "原来的版本仍在运行。"
	}
	return "The previous version is still running."
}

// StateRunning says "The background service is still running.".
func StateRunning() string {
	if language() == "zh-Hans" {
		return "后台服务仍在运行。"
	}
	return "The background service is still running."
}

// StateStopped says "The background service is not running now.".
func StateStopped() string {
	if language() == "zh-Hans" {
		return "后台服务目前没有运行。"
	}
	return "The background service is not running now."
}

// StateUnknown says "It is not known whether the background service runs now.".
func StateUnknown() string {
	if language() == "zh-Hans" {
		return "无法确定后台服务目前的状态。"
	}
	return "It is not known whether the background service runs now."
}

// ThisMac says "This PC".
func ThisMac() string {
	if language() == "zh-Hans" {
		return "本机"
	}
	return "This PC"
}

// TrafficDownload says "Download {amount}".
func TrafficDownload(amount string) string {
	if language() == "zh-Hans" {
		return "下载 " + amount
	}
	return "Download " + amount
}

// TrafficHourAgo says "1 hour ago".
func TrafficHourAgo() string {
	if language() == "zh-Hans" {
		return "一小时前"
	}
	return "1 hour ago"
}

// TrafficNone says "No traffic in the last hour".
func TrafficNone() string {
	if language() == "zh-Hans" {
		return "最近一小时没有流量"
	}
	return "No traffic in the last hour"
}

// TrafficNow says "Now".
func TrafficNow() string {
	if language() == "zh-Hans" {
		return "现在"
	}
	return "Now"
}

// TrafficSummary says "In the last hour {download} came in and {upload} went out, at most {highest} in one minute.".
type TrafficSummary struct {
	Download string
	Upload   string
	Highest  string
}

func (m TrafficSummary) String() string {
	if language() == "zh-Hans" {
		return "最近一小时下载 " + m.Download + "，上传 " + m.Upload + "，流量最多的一分钟共 " + m.Highest + "。"
	}
	return "In the last hour " + m.Download + " came in and " + m.Upload + " went out, at most " + m.Highest + " in one minute."
}

// TrafficTitle says "Traffic in the Last Hour".
func TrafficTitle() string {
	if language() == "zh-Hans" {
		return "最近一小时流量"
	}
	return "Traffic in the Last Hour"
}

// TrafficUpload says "Upload {amount}".
func TrafficUpload(amount string) string {
	if language() == "zh-Hans" {
		return "上传 " + amount
	}
	return "Upload " + amount
}

// Uninstall says "Uninstall".
func Uninstall() string {
	if language() == "zh-Hans" {
		return "卸载"
	}
	return "Uninstall"
}

// UninstallData says "Also delete network settings and logins".
func UninstallData() string {
	if language() == "zh-Hans" {
		return "同时删除网络设置和登录信息"
	}
	return "Also delete network settings and logins"
}

// UninstalledDataDeleted says "Your network settings and logins are deleted.".
func UninstalledDataDeleted() string {
	if language() == "zh-Hans" {
		return "网络设置和登录信息已删除。"
	}
	return "Your network settings and logins are deleted."
}

// UninstalledDataKept says "Your network settings and logins are kept.".
func UninstalledDataKept() string {
	if language() == "zh-Hans" {
		return "网络设置和登录信息已保留。"
	}
	return "Your network settings and logins are kept."
}

// UninstalledTitle says "Polynet Is Uninstalled".
func UninstalledTitle() string {
	if language() == "zh-Hans" {
		return "已卸载"
	}
	return "Polynet Is Uninstalled"
}

// UninstalledTrash says "You can move Polynet to the Trash now.".
//
// Deprecated: it has words of the Mac (en: 'Trash'). Add uninstalledTrashWindows.
func UninstalledTrash() string {
	if language() == "zh-Hans" {
		return "现在可以将 Polynet 移到废纸篓。"
	}
	return "You can move Polynet to the Trash now."
}

// UninstallingMessage says "The background service is being stopped.".
func UninstallingMessage() string {
	if language() == "zh-Hans" {
		return "正在停止后台服务，请稍候。"
	}
	return "The background service is being stopped."
}

// UninstallingTitle says "Uninstalling".
func UninstallingTitle() string {
	if language() == "zh-Hans" {
		return "正在卸载"
	}
	return "Uninstalling"
}

// UninstallMessage says "All networks disconnect, and the background service and the command line tool are removed.".
func UninstallMessage() string {
	if language() == "zh-Hans" {
		return "所有网络将断开，后台服务和命令行工具将被移除。"
	}
	return "All networks disconnect, and the background service and the command line tool are removed."
}

// UninstallPassword says "This takes an administrator’s password.".
func UninstallPassword() string {
	if language() == "zh-Hans" {
		return "需要管理员密码。"
	}
	return "This takes an administrator’s password."
}

// UninstallTitle says "Uninstall Polynet?".
func UninstallTitle() string {
	if language() == "zh-Hans" {
		return "卸载 Polynet？"
	}
	return "Uninstall Polynet?"
}

// UnreachableFromThisMac says "Cannot be reached from this PC".
func UnreachableFromThisMac() string {
	if language() == "zh-Hans" {
		return "无法从本机访问"
	}
	return "Cannot be reached from this PC"
}

// UpdateAskDetail says "Once a day, on GitHub".
func UpdateAskDetail() string {
	if language() == "zh-Hans" {
		return "每天从 GitHub 查询"
	}
	return "Once a day, on GitHub"
}

// UpdateAskNo says "Don't Check".
func UpdateAskNo() string {
	if language() == "zh-Hans" {
		return "不检查"
	}
	return "Don't Check"
}

// UpdateAskTitle says "Check for New Versions?".
func UpdateAskTitle() string {
	if language() == "zh-Hans" {
		return "自动检查新版本？"
	}
	return "Check for New Versions?"
}

// UpdateAskYes says "Check".
func UpdateAskYes() string {
	if language() == "zh-Hans" {
		return "自动检查"
	}
	return "Check"
}

// UpdateAvailableDetail says "Download the installer and run it".
func UpdateAvailableDetail() string {
	if language() == "zh-Hans" {
		return "下载安装包并运行"
	}
	return "Download the installer and run it"
}

// UpdateAvailableTitle says "Version {version} Available".
func UpdateAvailableTitle(version string) string {
	if language() == "zh-Hans" {
		return "新版本 " + version
	}
	return "Version " + version + " Available"
}

// UpdateCheckFailedMessage says "Check your internet connection and try again.".
func UpdateCheckFailedMessage() string {
	if language() == "zh-Hans" {
		return "请检查网络连接后重试。"
	}
	return "Check your internet connection and try again."
}

// UpdateCheckFailedTitle says "Could Not Check for Updates".
func UpdateCheckFailedTitle() string {
	if language() == "zh-Hans" {
		return "无法检查更新"
	}
	return "Could Not Check for Updates"
}

// UpdateDownload says "Download…".
func UpdateDownload() string {
	if language() == "zh-Hans" {
		return "下载…"
	}
	return "Download…"
}

// UpdateDownloadingTitle says "Downloading Update".
func UpdateDownloadingTitle() string {
	if language() == "zh-Hans" {
		return "正在下载新版本"
	}
	return "Downloading Update"
}

// UpdateFailedDetail says "Nothing was changed".
func UpdateFailedDetail() string {
	if language() == "zh-Hans" {
		return "未做任何更改"
	}
	return "Nothing was changed"
}

// UpdateFailedTitle says "Update Failed".
func UpdateFailedTitle() string {
	if language() == "zh-Hans" {
		return "更新失败"
	}
	return "Update Failed"
}

// UpdateInstall says "Update".
func UpdateInstall() string {
	if language() == "zh-Hans" {
		return "更新"
	}
	return "Update"
}

// UpdateInstallingDetail says "Polynet reopens when it is done".
func UpdateInstallingDetail() string {
	if language() == "zh-Hans" {
		return "完成后自动重新打开"
	}
	return "Polynet reopens when it is done"
}

// UpdateInstallingTitle says "Installing Update".
func UpdateInstallingTitle() string {
	if language() == "zh-Hans" {
		return "正在安装新版本"
	}
	return "Installing Update"
}

// UpdateLater says "Later".
func UpdateLater() string {
	if language() == "zh-Hans" {
		return "以后再说"
	}
	return "Later"
}

// UpdateMoveDetail says "Move Polynet to the Applications folder first".
func UpdateMoveDetail() string {
	if language() == "zh-Hans" {
		return "请先将 Polynet 移到“应用程序”文件夹"
	}
	return "Move Polynet to the Applications folder first"
}

// UpdateNoneMessage says "Version {version} is the newest.".
func UpdateNoneMessage(version string) string {
	if language() == "zh-Hans" {
		return version + " 已是最新版本。"
	}
	return "Version " + version + " is the newest."
}

// UpdateNoneTitle says "Polynet Is Up to Date".
func UpdateNoneTitle() string {
	if language() == "zh-Hans" {
		return "没有新版本"
	}
	return "Polynet Is Up to Date"
}

// UpdateNotes says "What's New".
func UpdateNotes() string {
	if language() == "zh-Hans" {
		return "更新内容"
	}
	return "What's New"
}

// UpdateRetry says "Retry".
func UpdateRetry() string {
	if language() == "zh-Hans" {
		return "重试"
	}
	return "Retry"
}

// WelcomeMessage says "Join one to reach its devices by name, such as nas.home.".
func WelcomeMessage() string {
	if language() == "zh-Hans" {
		return "加入后，可通过名称访问网络内的设备，例如 nas.home。"
	}
	return "Join one to reach its devices by name, such as nas.home."
}

// WelcomeTitle says "No Networks Yet".
func WelcomeTitle() string {
	if language() == "zh-Hans" {
		return "尚未加入网络"
	}
	return "No Networks Yet"
}
