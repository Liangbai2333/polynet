// Package problem defines machine-readable problems: a code and its
// parameters. Clients choose the words. Every package reports user-facing
// failures this way, and ipc passes them to clients as they are.
//
// Parameters never contain secrets: no network secrets, auth keys or node
// keys.
package problem

import (
	"maps"
	"slices"
	"strings"
)

// Code identifies a kind of problem. Codes are stable strings shared with
// clients; once released, a code keeps its meaning.
type Code string

// Codes, with the parameters each one carries.
const (
	// PermissionDenied: the caller is not root, an admin or an operator.
	// Params: user.
	PermissionDenied Code = "permission_denied"

	// NetworkNotFound: no network has this name. Params: network.
	NetworkNotFound Code = "network_not_found"

	// NetworkExists: a network with this name already exists. Params: network.
	NetworkExists Code = "network_exists"

	// LoginNotSupported: the network has no login (EasyTier). Params: network.
	LoginNotSupported Code = "login_not_supported"

	// NetworkPaused: the network is paused, so it cannot log in or out, and the
	// names in it do not resolve. Params: network.
	NetworkPaused Code = "network_paused"

	// NetworkNotConnected: the network is not connected now, although it is not
	// paused, so the names in it do not resolve. Its status says why. Params:
	// network.
	NetworkNotConnected Code = "network_not_connected"

	// InvalidConfig: a setting failed validation. Params: field, reason, and
	// detail when reason is ReasonSyntax.
	//
	// It can be a setting in a call, or in the configuration file that a call
	// reads. While the daemon waits until that file is valid, every call returns
	// the problems of the file. These have another Connect code, FailedPrecondition
	// instead of InvalidArgument.
	InvalidConfig Code = "invalid_config"

	// NetworkStartFailed: a network could not start. It appears in the
	// network's status. Params: network, detail.
	NetworkStartFailed Code = "network_start_failed"

	// NeedsApproval: the device is logged in, but the tailnet's admin has to
	// approve it before it can connect. It appears in the network's status.
	// Params: network.
	NeedsApproval Code = "needs_approval"

	// LoginFailed: the control server rejected a login, for example an
	// invalid or expired auth key. It appears in the network's status until
	// the next Login. Params: network, detail.
	LoginFailed Code = "login_failed"

	// LoginExpired: this device was logged in, and the tailnet no longer
	// accepts that: the node key has expired, or an admin has removed the
	// device. The user has not logged out. It appears in the network's status
	// until a login succeeds, or fails with LoginFailed. Params: network.
	LoginExpired Code = "login_expired"

	// FakeIP: the network has not connected for a while, and this device's DNS
	// gives a server that it needs a fake IP: an address in 198.18.0.0/15 that
	// a proxy, here or on the router, made up for the name. It appears in the
	// network's status until the network connects or the server has another
	// address. Params: network, host, address.
	FakeIP Code = "fake_ip"

	// CannotConnect: the network has not connected for 30 seconds, or a tailnet
	// has lost its servers for as long, and there is no better explanation in
	// the status, like needs_approval or fake_ip. Polynet goes on trying. It
	// appears in the network's status until the network connects, but not while
	// this device has no network connection at all. A tailnet's state can be
	// Connected all the same. Params: network.
	CannotConnect Code = "cannot_connect"

	// FakeipRangeFull: these addresses of a network are also in an earlier
	// network or the LAN, and the fake IP range has no room to stand in for
	// them, so they cannot be reached. It appears in the forwarding status.
	// Params: network, route, range.
	FakeipRangeFull Code = "fakeip_range_full"

	// DNSConflict: names in this domain do not go to network, because the
	// domain is one of an earlier network's, winner, or in one of those, or
	// because another program has its own DNS server for it, and there is no
	// winner. It appears in the forwarding status. Params: domain, network,
	// winner.
	DNSConflict Code = "dns_conflict"

	// DNSServerInDomain: names in this domain do not go to network, because
	// another network, winner, needs a server in it to connect. The order of
	// the networks makes no difference. It appears in the forwarding status.
	// Params: domain, network, winner, server.
	DNSServerInDomain Code = "dns_server_in_domain"

	// DNSTooManyDomains: a network has more DNS domains than Polynet takes on
	// for one, so names in the rest go to the system's own DNS servers, or
	// get an error if they are in a later network's larger domain. It appears
	// in the forwarding status. Params: network, count, limit.
	DNSTooManyDomains Code = "dns_too_many_domains"

	// DNSUpdateFailed: the system could not be told which domains to ask
	// Polynet for. Polynet tries again every 30 seconds. It appears in the
	// forwarding status. Params: detail.
	DNSUpdateFailed Code = "dns_update_failed"

	// RouteConflict: another program already routes this destination, so
	// Polynet left it alone. It appears in the forwarding status. Params:
	// route, interface.
	RouteConflict Code = "route_conflict"

	// RouteUpdateFailed: some routes could not be added or removed. Polynet
	// tries again every 30 seconds. It appears in the forwarding status.
	// Params: detail.
	RouteUpdateFailed Code = "route_update_failed"

	// FirewallUpdateFailed: the system's firewall could not be told to let
	// connections from the networks in, or to keep them out again. Polynet tries
	// again every 30 seconds. It appears in the forwarding status. Params: detail.
	FirewallUpdateFailed Code = "firewall_update_failed"

	// FakeipRangeInUse: the fake IP range is already routed or assigned on
	// this machine, so the daemon does not start. Params: range, interface.
	FakeipRangeInUse Code = "fakeip_range_in_use"

	// RestartRequired: a setting in the configuration file changed that
	// takes effect only when the daemon starts. It appears in the forwarding
	// status. Params: field.
	RestartRequired Code = "restart_required"

	// UpdateUntrusted: the program that should replace the daemon has no
	// signature from a key that the daemon knows, or it is not the program that
	// was signed, or not one for this computer. An administrator can still
	// install it. Params: detail.
	UpdateUntrusted Code = "update_untrusted"

	// UpdateNotNewer: the program that should replace the daemon is not a later
	// version. Params: version, the daemon's.
	UpdateNotNewer Code = "update_not_newer"
)

// Codes of the commands that change the service. They are in the ServiceResult
// that these print with --json. In the API, a FailedUpdate has them, and
// UpdateDaemon returns ServiceBusy and OtherDaemon.
const (
	// NeedsRoot: the command was not run as root.
	NeedsRoot Code = "needs_root"

	// UserNotFound: there is no such account on this computer. Nothing has
	// changed. Params: user.
	UserNotFound Code = "user_not_found"

	// ServiceBusy: another command is changing the service. Nothing has
	// changed.
	ServiceBusy Code = "service_busy"

	// OlderVersion: a later version is installed than the one to install, and
	// --allow-older is not given. Nothing has changed. Params: version, the
	// installed one.
	OlderVersion Code = "older_version"

	// ServiceNotInstalled: there is no service to start or stop.
	ServiceNotInstalled Code = "service_not_installed"

	// OtherDaemon: a daemon runs that the system did not start, so the service
	// cannot, or its files cannot be deleted.
	OtherDaemon Code = "other_daemon"

	// ServiceRefused: the system did not take on the service. Most often the
	// user has turned Polynet off in System Settings > General > Login Items &
	// Extensions. Params: detail.
	ServiceRefused Code = "service_refused"

	// ServiceStartFailed: the system started the daemon, but it did not answer
	// in time, or not for long. Params: detail, and version if it is about the
	// one to install. If the daemon waits until its configuration file is valid,
	// there are the InvalidConfig problems of that instead.
	ServiceStartFailed Code = "service_start_failed"

	// ServiceFailed: anything else. Params: detail.
	ServiceFailed Code = "service_failed"

	// OperatorNotAdded: the service is installed and runs, but the account
	// could not be allowed to use it. Installing again tries that again.
	// Params: user, detail.
	OperatorNotAdded Code = "operator_not_added"

	// DataNotDeleted: the service is removed, but this folder with the
	// configuration, the logins or the logs is still there. Params: path,
	// detail.
	DataNotDeleted Code = "data_not_deleted"

	// DeviceNotRemoved is a warning: this device is still in a tailnet's list,
	// because Polynet could not log out. The user can remove it in the admin
	// console. Params: network, or none if it is not known which tailnets there
	// are.
	DeviceNotRemoved Code = "device_not_removed"

	// CommandNotCreated is a warning: there is no polynet command for the
	// terminal. Params: detail.
	CommandNotCreated Code = "command_not_created"
)

// Parameter names.
const (
	// ParamUser is a local user name.
	ParamUser = "user"
	// ParamNetwork is a network name from the configuration.
	ParamNetwork = "network"
	// ParamField is the path of a setting, like "networks[1].easytier.ipv4".
	// Names are the configuration file's JSON names.
	ParamField = "field"
	// ParamReason is a more specific code; see the Reason constants.
	ParamReason = "reason"
	// ParamDomain is a DNS domain without a trailing dot.
	ParamDomain = "domain"
	// ParamWinner is the name of the network that got a disputed domain, or
	// keeps the others from having it.
	ParamWinner = "winner"
	// ParamServer is the DNS name of a server.
	ParamServer = "server"
	// ParamHost is the DNS name of a server that a network connects to.
	ParamHost = "host"
	// ParamAddress is an IP address.
	ParamAddress = "address"
	// ParamRoute is a destination in CIDR form, like "100.64.0.1/32".
	ParamRoute = "route"
	// ParamRange is an address range in CIDR form.
	ParamRange = "range"
	// ParamInterface is a network interface's name, like "utun4".
	ParamInterface = "interface"
	// ParamCount is how many there are.
	ParamCount = "count"
	// ParamLimit is how many there can be.
	ParamLimit = "limit"
	// ParamVersion is a version of Polynet.
	ParamVersion = "version"
	// ParamPath is the path of a file or folder.
	ParamPath = "path"
	// ParamDetail is English text from a library or parser, for debugging
	// only. Clients may show it but must not parse it.
	ParamDetail = "detail"
)

// Reasons for InvalidConfig. The field says which setting; the reason says
// what is wrong with it.
const (
	// ReasonSyntax: the file is not valid HuJSON. Field is empty; detail
	// says where.
	ReasonSyntax = "syntax"
	// ReasonUnknownField: the setting does not exist here, for example a
	// misspelling or an EasyTier setting under "tailscale".
	ReasonUnknownField = "unknown_field"
	// ReasonWrongType: the value has the wrong JSON type, for example a
	// string where a list belongs.
	ReasonWrongType = "wrong_type"
	// ReasonMissing: a required setting is absent or empty.
	ReasonMissing = "missing"
	// ReasonInvalid: the value does not have the required form. The field
	// determines the form; see the validation rules in docs/architecture.md.
	ReasonInvalid = "invalid"
	// ReasonDuplicate: an earlier entry has the same value, like another network with this name.
	ReasonDuplicate = "duplicate"
	// ReasonReservedName: the network name is a public top-level domain or
	// one of local, localhost, invalid and onion.
	ReasonReservedName = "reserved_name"
	// ReasonHasServer: the name of a server that a network needs to connect
	// ends in this network name, like "hs.home" in "home". Polynet answers
	// all queries for such names itself, so nobody could find the server.
	ReasonHasServer = "has_server"
	// ReasonKindCount: the network does not have exactly one of
	// "tailscale" and "easytier". Field is the network, like "networks[1]".
	ReasonKindCount = "kind_count"
	// ReasonOtherKind: the settings are for the other kind of network. A
	// network's kind cannot change. Field is the network.
	ReasonOtherKind = "other_kind"
)

// Problem is one problem.
type Problem struct {
	Code   Code
	Params map[string]string
}

// String formats p for logs: the code, then the parameters sorted by name.
func (p Problem) String() string {
	var b strings.Builder
	b.WriteString(string(p.Code))
	for _, k := range slices.Sorted(maps.Keys(p.Params)) {
		b.WriteByte(' ')
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(p.Params[k])
	}
	return b.String()
}

// Error is an error made of one or more problems. Find it with errors.As.
type Error struct {
	// Problems has at least one entry.
	Problems []Problem

	// Err is the underlying cause, if any. It is logged but not sent to
	// clients.
	Err error
}

// New returns an Error with one problem.
func New(code Code, params map[string]string) *Error {
	return &Error{Problems: []Problem{{Code: code, Params: params}}}
}

func (e *Error) Error() string {
	s := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		s[i] = p.String()
	}
	msg := strings.Join(s, "; ")
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }
