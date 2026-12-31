// Package network defines what Polynet needs from one joined network, a
// tailnet or an EasyTier network (docs/decisions.md ADR-009). The
// implementations live in the tailscale and easytier subpackages.
//
// Methods are added only when something uses them; see the table in
// docs/architecture.md.
package network

import (
	"context"
	"net/netip"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

// Network is one joined network: a tailnet or an EasyTier network.
type Network interface {
	// Name is the network's name from the configuration; hosts are <host>.<name>.
	Name() string

	// Start begins joining and returns without waiting to be connected.
	// Later progress and failures are reported through Status.
	Start(ctx context.Context) error

	// Close leaves the network and releases everything. Safe to call twice.
	Close() error

	// Status returns a snapshot. It never blocks on the network.
	Status() Status

	// Changed receives a value after Status may have changed. Signals are
	// coalesced and never block the network; read Status after each one.
	// There is one consumer: core.
	Changed() <-chan struct{}

	// Send queues one outbound IPv4 packet for the network. Its source is
	// this device's address in the network and its destination a peer's.
	//
	// Send copies pkt and never blocks. It reports false if it dropped the
	// packet: the queue is full, or the network is not running. Safe for
	// concurrent use. Packets of one connection sent from one goroutine keep
	// their order, except that in an EasyTier network fragments and whole
	// packets can overtake each other.
	Send(pkt []byte) bool

	// SystemChanged tells the network that this device's interfaces,
	// addresses or routes may have changed, or that the device has slept. The
	// network replaces the connections that no longer work because of that,
	// and leaves the others alone: most changes have nothing to do with it.
	// It keeps its peers meanwhile. SystemChanged does not wait for any of
	// this, may be called in any state, and does nothing after Close.
	SystemChanged(slept bool)

	// Ping measures how long a packet to the peer with this ID and back takes.
	// It reports false if there is no answer until ctx is done, or right away
	// if there cannot be one: the peer is offline or not in the network, or the
	// network is not Connected. Safe for concurrent use.
	Ping(ctx context.Context, peerID string) (latency time.Duration, ok bool)
}

// Authenticator is implemented by networks that need a login (tailnets).
type Authenticator interface {
	// Login starts a login and returns once it has begun. For an interactive
	// login the URL appears in Status.LoginURL. With an auth key no URL appears.
	Login(ctx context.Context, authKey string) error

	// Logout ends the login. When it returns without an error, Status has
	// nothing left of the account: no addresses, peers or DNS domains.
	Logout(ctx context.Context) error
}

// Receiver takes packets that a network delivers to this device. Networks get
// one when they are created and call it for each batch.
//
// Packet i is bufs[i][offset:]. offset is at least ReceiveHeadroom. Until it
// returns, the receiver may change bufs and each buffer in it, including the
// bytes before offset; it must keep neither. Several goroutines may call it
// at once.
type Receiver func(bufs [][]byte, offset int)

// ReceiveHeadroom is how many bytes a Receiver may use before each packet.
// macOS puts a 4-byte header there when a packet is written to a utun.
const ReceiveHeadroom = 4

// Resolver is implemented by networks with a DNS resolver of their own. For
// now that is tailnets.
type Resolver interface {
	// QueryDNS answers a DNS query, both as whole messages without the
	// length prefix of DNS over TCP. The network's resolver answers names in
	// Status.DNSDomains and may pass others on, so callers only ask for
	// names in those. The answer is not truncated and its addresses are the
	// network's own. Safe for concurrent use.
	//
	// It returns an error if there is no answer, for example because the
	// network is not running or ctx is done.
	QueryDNS(ctx context.Context, query []byte) ([]byte, error)
}

// Kind is a type of network.
type Kind int

const (
	KindTailscale Kind = iota + 1
	KindEasyTier
)

func (k Kind) String() string {
	switch k {
	case KindTailscale:
		return "tailscale"
	case KindEasyTier:
		return "easytier"
	}
	return "unknown"
}

// State is how far a network has got.
type State int

const (
	Stopped    State = iota // not started, or closed
	Starting                // the library is starting
	NeedsLogin              // tailnets only: never logged in, or the login expired
	Connecting              // has credentials, not working yet
	Connected               // working, as far as the library knows
	Failed                  // stopped by an error; Status.Problems says why
)

func (s State) String() string {
	switch s {
	case Stopped:
		return "stopped"
	case Starting:
		return "starting"
	case NeedsLogin:
		return "needs_login"
	case Connecting:
		return "connecting"
	case Connected:
		return "connected"
	case Failed:
		return "failed"
	}
	return "unknown"
}

// Status is a snapshot of one network. The network never modifies a
// snapshot after returning it, and callers must not modify it either, so
// snapshots can be shared without copying.
type Status struct {
	State State

	// LoginURL is set while an interactive login waits for the user.
	LoginURL string

	// Problems lists current problems in any state; Failed has at least one.
	Problems []problem.Problem

	Self Self

	// CutOff says that a tailnet has lost both its control server and its
	// relays. It stays Connected, because tsnet does: it keeps its peers, and
	// can still reach those that it has a direct path to. Always false in
	// EasyTier networks, which go back to Connecting.
	CutOff bool

	// Prefix is the range that devices in the network have their addresses
	// from. All of it belongs to the network, whether or not a device has the
	// address (ADR-030). It comes from the configuration, so it is there in
	// every state. The zero Prefix for tailnets, where only the addresses of
	// peers count.
	Prefix netip.Prefix

	// Peers is sorted by Name, then ID. EasyTier only knows the peers it can
	// reach. The others stay for 10 seconds, offline, and with them the routes
	// to their subnets. Time in which the network is not Connected does not
	// count, and the 10 seconds start again after it (ADR-030).
	Peers []Peer

	// DNSDomains are the domains that the network says its resolver answers:
	// for a tailnet, the MagicDNS suffix, the split DNS domains, and the
	// names of the admin's own records that are in none of those. They are
	// in lower case without a trailing dot and without repeats. They come
	// from the network's admin, who may claim any domain, even "com".
	//
	// The most important come first, because Polynet only takes on so many
	// from each network. The same domains are always in the same order.
	DNSDomains []string

	// DNSVersion changes whenever the network's resolver may answer
	// differently for a reason that the other fields do not show, such as
	// the admin's own records. It means nothing else.
	DNSVersion string

	// MagicDNS is nil in EasyTier networks, and as long as it is not known.
	MagicDNS *MagicDNS
}

// MagicDNS says whether the tailnet gives its devices names of its own.
type MagicDNS struct {
	Enabled bool
	Suffix  string // like "tail1234.ts.net"
}

// Self is this device in the network.
type Self struct {
	Name  string       // this device's name in the network
	Addrs []netip.Addr // this device's addresses in the network
}

// Peer is another device in the network.
type Peer struct {
	ID     string         // stable within the network
	Name   string         // the <host> in <host>.<network>; no two peers with different addresses share one
	Addrs  []netip.Addr   // the peer's own addresses in the network
	Routes []netip.Prefix // subnets the peer advertises

	// RefusedRoutes are ranges that the peer claims, as its own address or as
	// a subnet, and that are not used: any member can claim them, they are
	// outside the ranges for LANs, and the user has not allowed them
	// (ADR-031). EasyTier only: in a tailnet, the admin approves subnets. They
	// are not in Addrs or Routes.
	RefusedRoutes []netip.Prefix

	Online bool
	Path   Path

	// OS is the peer's operating system as it reports it, like "linux" or
	// "macOS". Empty if it is not known, as always in EasyTier networks.
	OS string

	// Endpoint is where the peer is outside of the network, as host and port,
	// if the path is direct and this is known. It is personal data: do not log
	// it.
	Endpoint string

	// Relay is what passes the packets on if the path is relayed. The zero
	// Relay if it is not known.
	Relay Relay
}

// Relay passes on the packets to and from a peer without a direct path.
type Relay struct {
	Kind RelayKind
	Code string // the short name of a server's region, like "tok"
	Name string // the region's name, like "Tokyo", or the Name of the peer; may be empty
}

// RelayKind is what a Relay is.
type RelayKind int

const (
	RelayServer RelayKind = iota + 1 // a DERP server
	RelayPeer                        // another device in the network
)

// Path is how traffic to a peer travels.
type Path int

const (
	PathUnknown Path = iota
	PathDirect
	PathRelayed // through a DERP server or an EasyTier relay node
)

func (p Path) String() string {
	switch p {
	case PathDirect:
		return "direct"
	case PathRelayed:
		return "relayed"
	}
	return "unknown"
}
