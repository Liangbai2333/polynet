// Package easytiertest runs EasyTier nodes on the loopback interface for
// tests: a node for the network under test to connect to, and more members
// when a test needs them. They send and receive packets like any member. Every
// node runs in an easytier-go Host of its own, with ordinary sockets, unless
// the test gives it one; easytier-go compiles its core only once per process.
// The nodes use no STUN servers and send nothing to the internet.
package easytiertest

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
)

// AnyPort is a listener URL for Config.Listen: TCP on 127.0.0.1, on a port
// the system picks.
const AnyPort = "tcp://127.0.0.1:0"

// Config describes a node.
type Config struct {
	NetworkName   string
	NetworkSecret string
	Hostname      string

	// IPv4 is the node's address in the network. Leave it zero for a node
	// without an address, like a relay.
	IPv4 netip.Prefix

	// ProxyCIDRs are subnets the node advertises.
	ProxyCIDRs []netip.Prefix

	// Listen is a listener URL like AnyPort or one from FreeURL. Empty means
	// the node does not listen.
	Listen string

	// Direct is a URL at which the node says that others can reach its
	// listener, though it knows nothing about how. Members to which it is not
	// connected then try to connect to it there; see Node.
	Direct string

	// Peers are nodes to connect to.
	Peers []string

	// ExitNodes are members that get the packets for addresses that no member
	// has.
	ExitNodes []netip.Addr

	// Echo makes the node answer like a device with programs on it, at its
	// own address and at every one in ProxyCIDRs: to pings, and to TCP and
	// UDP on EchoPort with Reply. Echo is the name in there, to tell devices
	// with the same address apart.
	Echo string

	// Host is the Host to run the node in, instead of one of its own. A node
	// can connect to any other instance in the same Host without a socket,
	// with that instance's ring:// listener as one of its Peers.
	Host *corehost.Host
}

// Node is a running EasyTier instance. Unless Config.Direct is set, it never
// connects directly to members it was not configured to connect to, and they
// do not connect to it, so traffic between two nodes that both connect to a
// third goes through the third.
type Node struct {
	host    *corehost.Host // nil if it is not the node's own
	inst    *corehost.Instance
	url     string
	peerID  string
	addr    netip.Addr // in the network
	echo    string
	pings   atomic.Uint64
	pongs   chan uint16 // sequence numbers of answers to Ping
	packets chan []byte
	once    sync.Once

	sequence uint16 // of the last Ping
}

// maxWaiting is how many received packets wait to be read from a node.
const maxWaiting = 4096

// Start starts a node and closes it when the test ends. It returns once the
// node is listening.
func Start(t testing.TB, cfg Config) *Node {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	n := &Node{addr: cfg.IPv4.Addr(), echo: cfg.Echo, pongs: make(chan uint16, 16), packets: make(chan []byte, maxWaiting)}
	t.Cleanup(n.Close)
	host := cfg.Host
	if host == nil {
		var err error
		var opts corehost.Options
		if cfg.Direct != "" {
			opts.Platform.Snapshot.MappedListeners = []string{cfg.Direct}
		}
		if host, err = corehost.New(ctx, opts); err != nil {
			t.Fatalf("easytiertest: %v", err)
		}
		n.host = host
	}
	inst, err := host.CreateInstanceTOML(ctx, cfg.Hostname, "", nodeTOML(cfg))
	if err != nil {
		t.Fatalf("easytiertest: create %s: %v", cfg.Hostname, err)
	}
	n.inst = inst
	go n.receive()
	if err := inst.Start(ctx); err != nil {
		t.Fatalf("easytiertest: start %s: %v", cfg.Hostname, err)
	}
	info, err := inst.ShowNodeInfo(ctx)
	if err != nil {
		t.Fatalf("easytiertest: %s: %v", cfg.Hostname, err)
	}
	n.peerID = strconv.FormatUint(uint64(info.GetPeerId()), 10)
	if cfg.Listen != "" {
		for _, l := range info.GetListeners() {
			if strings.HasPrefix(l, "tcp://") || strings.HasPrefix(l, "udp://") {
				n.url = l
			}
		}
		if n.url == "" {
			t.Fatalf("easytiertest: %s is not listening: %v", cfg.Hostname, info.GetListeners())
		}
	}
	return n
}

// URL is where the node listens, like tcp://127.0.0.1:49152, or empty.
func (n *Node) URL() string { return n.url }

// PeerID is the node's EasyTier peer ID in decimal, as in network.Peer.ID.
func (n *Node) PeerID() string { return n.peerID }

// Send sends pkt, an IP packet, into the network, whatever its source is. An
// error means that the node is closed or ctx is done, not that pkt got lost.
func (n *Node) Send(ctx context.Context, pkt []byte) error {
	return n.inst.SendPacket(ctx, pkt)
}

// Packets has the IP packets that reach the node, for its own address or for a
// subnet that it advertises, without those that it answers, see Config.Echo,
// and the answers to Ping.
// If 4096 of them wait, further ones are dropped. It is closed after the node.
func (n *Node) Packets() <-chan []byte { return n.packets }

// receive always takes the packets: an instance that cannot deliver them
// stops doing anything else.
func (n *Node) receive() {
	defer close(n.packets)
	for {
		pkt, err := n.inst.ReceivePacket(context.Background())
		if err != nil {
			return
		}
		if n.pong(pkt) {
			continue
		}
		if n.echo != "" {
			if answer, ok := n.answer(pkt); ok {
				if answer != nil {
					_ = n.inst.SendPacket(context.Background(), answer)
				}
				continue
			}
		}
		select {
		case n.packets <- pkt:
		default:
		}
	}
}

// Routes returns the other members as the node knows them.
func (n *Node) Routes(ctx context.Context) ([]*corehost.Route, error) {
	return n.inst.ListRoute(ctx)
}

// Close stops the node. Safe to call twice.
func (n *Node) Close() {
	n.once.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if n.inst != nil {
			_ = n.inst.Close(ctx)
		}
		if n.host != nil {
			_ = n.host.Close(ctx)
		}
	})
}

// FreeURL returns a TCP URL on 127.0.0.1 that nothing listens on, for a node
// that cannot be reached, or one that starts later with this URL as
// Config.Listen. Until then, no other test gets its port by chance: neither
// macOS nor Linux gives out ports of this range by itself.
func FreeURL(t testing.TB) string {
	t.Helper()
	var err error
	for range 20 {
		addr := fmt.Sprintf("127.0.0.1:%d", 20000+rand.IntN(10000))
		var l net.Listener
		if l, err = net.Listen("tcp", addr); err == nil {
			l.Close()
			return "tcp://" + addr
		}
	}
	t.Fatal(err)
	return ""
}

func nodeTOML(cfg Config) string {
	var b strings.Builder
	field := func(k string, v any) {
		j, err := json.Marshal(v) // JSON strings and arrays of strings are valid TOML
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&b, "%s = %s\n", k, j)
	}
	field("hostname", cfg.Hostname)
	if cfg.IPv4.IsValid() {
		field("ipv4", cfg.IPv4.String())
	}
	listeners := []string{}
	if cfg.Listen != "" {
		listeners = append(listeners, cfg.Listen)
	}
	field("listeners", listeners)
	if len(cfg.ExitNodes) > 0 {
		field("exit_nodes", cfg.ExitNodes)
	}
	field("stun_servers", []string{})
	field("stun_servers_v6", []string{})

	b.WriteString("\n[network_identity]\n")
	field("network_name", cfg.NetworkName)
	field("network_secret", cfg.NetworkSecret)
	for _, p := range cfg.Peers {
		b.WriteString("\n[[peer]]\n")
		field("uri", p)
	}
	for _, c := range cfg.ProxyCIDRs {
		b.WriteString("\n[[proxy_network]]\n")
		field("cidr", c.String())
	}
	b.WriteString("\n[flags]\n")
	field("disable_p2p", cfg.Direct == "")
	// Otherwise the core connects to the addresses in ProxyCIDRs itself.
	field("proxy_forward_by_system", true)
	return b.String()
}
