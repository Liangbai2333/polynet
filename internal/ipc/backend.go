// Package ipc is the local API (docs/decisions.md ADR-024, ADR-025): the
// Connect server on the Unix socket, the check of who is connecting, the
// conversion between Go types and the generated protobuf types, and the
// client used by the CLI and tests.
//
// ipc does not depend on core. Backend lists what ipc needs from the daemon;
// core implements it, and ipc's tests use a fake.
package ipc

import (
	"context"
	"io"
	"log/slog"
	"net/netip"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Backend is what the API server needs from the daemon. Core has all of it
// except UpdateDaemon. Errors that clients
// should understand are *problem.Error; anything else is an internal error.
type Backend interface {
	// Status returns a snapshot of the whole daemon. Callers must not modify
	// it.
	Status() Status

	// SubscribeStatus returns a channel that receives a value after Status
	// may have changed. Each subscriber has its own channel holding at most
	// one pending signal, so a slow subscriber skips intermediate states and
	// never delays the daemon or other subscribers. cancel ends the
	// subscription; the channel is not closed.
	SubscribeStatus() (changed <-chan struct{}, cancel func())

	// Operators returns the operators in the current configuration. It
	// changes after AddNetwork, RemoveNetwork and Reload only if the file's
	// operators changed.
	Operators() []string

	// Traffic returns the bytes that each network has carried so far, with all
	// networks in configuration order. It has no networks if packets are not
	// forwarded.
	Traffic() Traffic

	// PingPeer measures how long a packet to a peer and back takes; see
	// network.Network.Ping. It reports false if there was no answer, for
	// example because there is no such peer. Problems: network_not_found.
	PingPeer(ctx context.Context, name, peerID string) (latency time.Duration, ok bool, err error)

	// AddNetwork validates n, appends it to the configuration file and
	// starts it. Problems: network_exists, invalid_config.
	AddNetwork(ctx context.Context, n config.Network) error

	// RemoveNetwork stops the network and removes it from the configuration
	// file. Problems: network_not_found.
	RemoveNetwork(ctx context.Context, name string) error

	// NetworkConfig returns the network's settings in the configuration file,
	// without EasyTier's secret, and the name that this device has in the
	// network if they have no hostname. Problems: network_not_found,
	// invalid_config.
	NetworkConfig(name string) (n config.Network, defaultHostname string, err error)

	// UpdateNetwork replaces the settings of the network called n.Name, except
	// Inbound and Paused, which it does not look at. An empty EasyTier secret
	// means that it stays; see the UpdateNetwork call in the .proto file.
	// Problems: network_not_found, invalid_config.
	UpdateNetwork(ctx context.Context, n config.Network) error

	// Login starts a login; see network.Authenticator. authKey is empty for
	// an interactive login. Problems: network_not_found, login_not_supported,
	// network_paused.
	Login(ctx context.Context, name, authKey string) error

	// Logout logs a tailnet out. Problems: network_not_found,
	// login_not_supported, network_paused.
	Logout(ctx context.Context, name string) error

	// SetInbound lets the network's devices connect to this one, or refuses
	// that; see the SetInbound call in the .proto file. Problems:
	// network_not_found, invalid_config.
	SetInbound(ctx context.Context, name string, inbound bool) error

	// SetPaused pauses the network or resumes it; see the SetPaused call in the
	// .proto file. Problems: network_not_found, invalid_config.
	SetPaused(ctx context.Context, name string, paused bool) error

	// Reload rereads the configuration file and restarts only the networks
	// whose settings changed. If the file is invalid, nothing changes.
	// Problems: invalid_config.
	Reload(ctx context.Context) error

	// Resolve says what a name or an address leads to; see the Resolve call
	// in the .proto file. A query that has nothing to do with Polynet gives
	// no destinations and no error. Problems: network_paused,
	// network_not_connected.
	Resolve(ctx context.Context, query string) ([]Destination, error)

	// Logs returns up to n of the most recent log entries, oldest first. If
	// follow is set, next receives the entries written after those, with no
	// gap or overlap, until cancel is called; the channel is not closed. A
	// reader that falls behind loses entries rather than slowing logging.
	// If follow is not set, next is nil and cancel does nothing.
	Logs(n int, follow bool) (recent []LogEntry, next <-chan LogEntry, cancel func())

	// UpdateDaemon replaces the installed service with program if signature,
	// the contents of its signature file, allows that; see the UpdateDaemon
	// call in the .proto file. It reads nothing from program before it has
	// checked the signature. It returns when the installation has begun.
	// Problems: update_untrusted, update_not_newer, service_busy,
	// other_daemon.
	UpdateDaemon(ctx context.Context, signature []byte, program io.Reader) error
}

// Status is the whole daemon's state.
type Status struct {
	Version    string
	StartedAt  time.Time
	Forwarding Forwarding
	Networks   []NetworkStatus // in configuration order

	// Offline says that this device has no network connection at all. It is
	// always false if the daemon runs without root.
	Offline bool

	// FailedUpdate is the last UpdateDaemon that began if it did not work, and
	// nil otherwise.
	FailedUpdate *FailedUpdate
}

// FailedUpdate is an installation of another version that did not work.
type FailedUpdate struct {
	Version string // the one that should have been installed

	// What the installation said, both empty if it was interrupted.
	Problems []problem.Problem
	Detail   string // in English, for a bug report
}

// Forwarding is the state of the local TUN and the routes to it. Everything
// but Enabled and Problems is empty if Enabled is false.
type Forwarding struct {
	// Enabled is false if the daemon runs without root: it joins networks
	// but forwards no packets.
	Enabled   bool
	Interface string     // the local TUN, like "utun7"
	Address   netip.Addr // this device's address on it

	// Dropped counts packets from this device that belong to no network, by
	// reason. See router.DropReason.
	Dropped map[string]uint64

	Problems []problem.Problem

	// DNSDomains are the domains that the system asks Polynet about, sorted.
	DNSDomains []string

	// DNSServer is where Polynet answers DNS queries for names in those, the
	// zero AddrPort if it does not.
	DNSServer netip.AddrPort
}

// NetworkStatus is one network's state.
type NetworkStatus struct {
	Name string
	Kind network.Kind
	network.Status

	// Inbound says whether the network's devices may connect to this one.
	Inbound bool

	// Paused says whether the network is paused. Its State is Stopped then.
	Paused bool

	// Packets is nil if packets are not forwarded to and from the network.
	Packets *Packets

	// Mappings are the ranges whose addresses are different on this device.
	Mappings []Mapping

	// LocalAddrs are the addresses to use for each peer on this device, by
	// Peer.ID. Peers that cannot be reached are left out.
	LocalAddrs map[string][]netip.Addr

	// ShortNames has the names of devices in this network, this one included,
	// that lead to it without the network's name (ADR-036). They are written
	// as in Self and Peers.
	ShortNames map[string]bool
}

// Mapping is a range of a network's addresses and what stands for it on this
// device, because the LAN or earlier networks have some of the same addresses.
type Mapping struct {
	Remote   netip.Prefix
	Local    netip.Prefix // the zero Prefix if the range cannot be reached
	LAN      bool
	Networks []string // in configuration order
}

// Destination is what a name or an address leads to.
type Destination struct {
	Network string
	Peer    string // the peer's name, "" if no peer has the address
	Address netip.Addr
	Local   netip.Addr // on this device; the zero Addr if it cannot be reached
}

// Packets counts a network's packets since it started. New counts do not
// signal SubscribeStatus.
type Packets struct {
	Sent     uint64
	Received uint64
	Dropped  map[string]uint64 // by reason; see router.DropReason
}

// Bytes are bytes in IP packets that this device sent and received.
type Bytes struct {
	Sent     uint64
	Received uint64
}

// TrafficMinutes is how many minutes of its traffic each network has.
const TrafficMinutes = 60

// Traffic is what the networks have carried at one moment.
type Traffic struct {
	// Elapsed is how long the daemon has run, without the time that the device
	// slept.
	Elapsed time.Duration

	// Minute is when the last of NetworkTraffic.Minutes began.
	Minute time.Time

	Networks []NetworkTraffic // in configuration order
}

// NetworkTraffic is what one network has carried since the daemon started, or
// since it was logged out or removed. It goes on when the network is paused,
// restarts or gets other settings.
type NetworkTraffic struct {
	Name  string
	Total Bytes

	// Peers has the peers in the network's status that have any, by Peer.ID.
	// What goes to a subnet counts for the peer that Resolve names for it.
	Peers map[string]Bytes

	// Minutes are the last ones, oldest first. The last is not over yet.
	Minutes [TrafficMinutes]Bytes
}

// LogEntry is one log record.
type LogEntry struct {
	Time    time.Time
	Level   slog.Level
	Message string
	// Attrs are the record's attributes, with group names joined by dots.
	// They include "network" where it applies.
	Attrs map[string]string
}
