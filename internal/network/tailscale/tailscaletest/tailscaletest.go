// Package tailscaletest runs a Tailscale control server, DERP server and
// STUN server inside the test process, and ordinary tsnet nodes to act as
// peers. Nothing leaves the machine: every server listens on 127.0.0.1 and
// no Tailscale account is needed.
package tailscaletest

// Start is adapted from startControl in tailscale.com/tsnet/tsnet_test.go.
// Copyright (c) Tailscale Inc & contributors. BSD-3-Clause.

import (
	"cmp"
	"context"
	"crypto/rand"
	"net/http/httptest"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/ipn/store/mem"
	"tailscale.com/net/netns"
	"tailscale.com/net/packet"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/tstest/integration"
	"tailscale.com/tstest/integration/testcontrol"
	"tailscale.com/types/dnstype"
	"tailscale.com/types/ipproto"
	"tailscale.com/types/key"
	"tailscale.com/types/logger"
	"tailscale.com/util/mak"

	"github.com/liangbai2333/polynet/internal/network/networktest"
)

// MagicDNSSuffix is the tailnet's MagicDNS suffix unless Options sets
// another: a node called db is db.MagicDNSSuffix.
const MagicDNSSuffix = "tailnet.test"

// The region of the DERP server.
const (
	DERPCode = "test"
	DERPName = "Test Region"
)

// LoginMode is how the control server lets nodes log in.
type LoginMode int

const (
	// LoginAuto logs every node in as soon as it asks, with no URL or key.
	LoginAuto LoginMode = iota

	// LoginInteractive gives each node a login URL. The node waits until
	// the test calls Control.CompleteLogin with it, which stands in for the
	// user visiting it.
	//
	// Unlike Tailscale's server, the test server adds a node to the tailnet
	// as soon as it asks to log in. A login that is never completed leaves
	// a peer behind: tsnet starts one when it starts, and the tailscale
	// package's Login replaces it, so other nodes see an extra peer with
	// the same hostname.
	LoginInteractive

	// LoginAuthKey refuses nodes that do not present Control.AuthKey.
	LoginAuthKey
)

// Options configures the control server.
type Options struct {
	Login LoginMode

	// RequireApproval makes logged-in nodes wait for an admin's approval
	// (Tailscale's device approval) until the test calls Control.Approve.
	RequireApproval bool

	// MagicDNSSuffix is the tailnet's MagicDNS suffix. Empty means the
	// constant MagicDNSSuffix.
	MagicDNSSuffix string

	// DERPDelay is how long packets take to the DERP server, and from it.
	DERPDelay time.Duration
}

// Control is a running control server, with its DERP and STUN servers.
type Control struct {
	// URL is the control server's base URL, for a node's control URL.
	URL string

	// AuthKey is the key nodes must log in with in LoginAuthKey mode, and
	// empty otherwise. It is random per Control.
	AuthKey string

	// Server is the underlying test control server, for what this package
	// does not wrap.
	Server *testcontrol.Server

	opts Options
}

// Start runs a control server, DERP server and STUN server until the test
// ends.
func Start(t testing.TB, opts Options) *Control {
	t.Helper()
	disableNetns(t)

	c := &Control{opts: opts}
	if opts.Login == LoginAuthKey {
		c.AuthKey = "tskey-auth-test-" + rand.Text()
	}
	derp := integration.RunDERPAndSTUN(t, logger.Discard, "127.0.0.1")
	derp.Regions[1].RegionCode, derp.Regions[1].RegionName = DERPCode, DERPName
	if opts.DERPDelay > 0 {
		node := derp.Regions[1].Nodes[0]
		proxy := networktest.StartProxy(t, netip.AddrPortFrom(netip.MustParseAddr(node.IPv4), uint16(node.DERPPort)).String(), opts.DERPDelay)
		node.DERPPort = int(netip.MustParseAddrPort(proxy.Addr).Port())
	}
	c.Server = &testcontrol.Server{
		DERPMap:            derp,
		DNSConfig:          DNS{MagicDNS: true}.config(),
		MagicDNSDomain:     cmp.Or(opts.MagicDNSSuffix, MagicDNSSuffix),
		Logf:               logger.Discard,
		AllOnline:          true,
		RequireAuth:        opts.Login == LoginInteractive,
		RequireAuthKey:     c.AuthKey,
		RequireMachineAuth: opts.RequireApproval,
	}
	c.Server.HTTPTestServer = httptest.NewUnstartedServer(c.Server)
	c.Server.HTTPTestServer.Start()
	t.Cleanup(c.Server.HTTPTestServer.Close)
	c.URL = c.Server.HTTPTestServer.URL
	return c
}

// netns binds sockets to the default interface, which breaks connections
// to 127.0.0.1 on macOS. tsnet's own tests turn it off the same way. It is
// process-wide, so it is counted across Controls.
var netnsUsers struct {
	sync.Mutex
	n int
}

func disableNetns(t testing.TB) {
	netnsUsers.Lock()
	defer netnsUsers.Unlock()
	if netnsUsers.n == 0 {
		netns.SetEnabled(false)
	}
	netnsUsers.n++
	t.Cleanup(func() {
		netnsUsers.Lock()
		defer netnsUsers.Unlock()
		netnsUsers.n--
		if netnsUsers.n == 0 {
			netns.SetEnabled(true)
		}
	})
}

// CompleteLogin finishes an interactive login, as if the user had visited
// loginURL. It fails the test if the server does not know the URL.
func (c *Control) CompleteLogin(t testing.TB, loginURL string) {
	t.Helper()
	if !c.Server.CompleteAuth(loginURL) {
		t.Fatalf("tailscaletest: unknown login URL %q", loginURL)
	}
}

// Node returns the newest node registered with hostname, or nil.
func (c *Control) Node(hostname string) *tailcfg.Node {
	var newest *tailcfg.Node
	for _, n := range c.Server.AllNodes() {
		if n.Hostinfo.Hostname() == hostname && (newest == nil || n.ID > newest.ID) {
			newest = n
		}
	}
	return newest
}

// WaitNode waits up to 30 seconds for a node with hostname to register and
// returns the newest one.
func (c *Control) WaitNode(t testing.TB, hostname string) *tailcfg.Node {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if n := c.Node(hostname); n != nil {
			return n
		}
		if time.Now().After(deadline) {
			t.Fatalf("tailscaletest: no node %q registered", hostname)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Approve approves the newest node with hostname, as a tailnet admin would
// with device approval on.
func (c *Control) Approve(t testing.TB, hostname string) {
	t.Helper()
	c.approve(t, c.WaitNode(t, hostname).Key)
}

func (c *Control) approve(t testing.TB, k key.NodePublic) {
	t.Helper()
	if !c.Server.CompleteDeviceApproval(c.URL, c.URL+"/admin", &k) {
		t.Fatalf("tailscaletest: approving node %v failed", k.ShortString())
	}
}

// SetKeyExpiry sets when the node key of the newest node with hostname expires.
// The zero Time means never. If the node gets a new key, that has the same
// expiry here. A real control server would renew it.
func (c *Control) SetKeyExpiry(t testing.TB, hostname string, at time.Time) {
	t.Helper()
	id := c.WaitNode(t, hostname).ID
	// While a login waits for the user, the server has the node twice: with the
	// old key and with the new one.
	for _, n := range c.Server.AllNodes() {
		if n.ID == id {
			n.KeyExpiry = at
			c.Server.UpdateNode(n)
		}
	}
}

// SetRoutes makes routes the approved subnet routes of the newest node with
// hostname, and tells every node. Pass none to remove them.
func (c *Control) SetRoutes(t testing.TB, hostname string, routes ...netip.Prefix) {
	t.Helper()
	c.Server.SetSubnetRoutes(c.WaitNode(t, hostname).Key, slices.Clone(routes))
}

// SetAccess makes rules, at least one, the only ones that let other nodes
// connect to the newest node with hostname, as the access rules of a tailnet's
// admin do. Without a call, every node may connect to every other one. The node
// has the rules a moment after SetAccess returns.
//
// The node learns of no other change in the tailnet afterwards, also not after
// a restart: the test server then sends it only what it is told to. So call
// SetAccess last, once the node knows its peers. It can be called again.
func (c *Control) SetAccess(t testing.TB, hostname string, rules ...tailcfg.FilterRule) {
	t.Helper()
	if len(rules) == 0 {
		t.Fatal("tailscaletest: no access rules") // would leave the rules as they are
	}
	c.send(t, hostname, &tailcfg.MapResponse{PacketFilter: rules})
}

// send sends m to the newest node with hostname, and stops all else that the
// test server would send to it.
func (c *Control) send(t testing.TB, hostname string, m *tailcfg.MapResponse) {
	t.Helper()
	k := c.WaitNode(t, hostname).Key
	for deadline := time.Now().Add(30 * time.Second); !c.Server.AddRawMapResponse(k, m); {
		if time.Now().After(deadline) {
			t.Fatalf("tailscaletest: node %q is not connected", hostname)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// SetOffline tells the newest node with hostname that p is offline. As with
// SetAccess, the node learns of no other change in the tailnet afterwards.
func (c *Control) SetOffline(t testing.TB, hostname string, p *Peer) {
	t.Helper()
	online := false
	c.send(t, hostname, &tailcfg.MapResponse{PeersChangedPatch: []*tailcfg.PeerChange{{
		NodeID: c.Server.Node(p.NodeKey).ID, Online: &online,
	}}})
}

// AllowTCP is a rule for SetAccess that lets every node connect to the TCP
// port and, as any rule for an address does, ping it.
func AllowTCP(port uint16) tailcfg.FilterRule {
	return tailcfg.FilterRule{
		SrcIPs:   []string{"*"},
		DstPorts: []tailcfg.NetPortRange{{IP: "*", Ports: tailcfg.PortRange{First: port, Last: port}}},
		IPProto:  []int{int(ipproto.TCP)},
	}
}

// DNS is a tailnet's DNS configuration, as its admin sets it. A Control
// starts with only MagicDNS on.
type DNS struct {
	MagicDNS bool

	// Split maps domains to the addresses of the DNS servers that answer
	// for them: "10.0.0.53", or "10.0.0.53:5353" with a port. Without any
	// address, the nodes answer for the domain themselves, from Records.
	Split map[string][]string

	// Records maps names to addresses that the nodes answer with. A name
	// need not be in the tailnet's own domain or one from Split.
	Records map[string]netip.Addr
}

func (d DNS) config() *tailcfg.DNSConfig {
	c := &tailcfg.DNSConfig{Proxied: d.MagicDNS}
	for domain, servers := range d.Split {
		rs := make([]*dnstype.Resolver, 0, len(servers))
		for _, s := range servers {
			rs = append(rs, &dnstype.Resolver{Addr: s})
		}
		mak.Set(&c.Routes, domain, rs)
	}
	for name, addr := range d.Records {
		c.ExtraRecords = append(c.ExtraRecords, tailcfg.DNSRecord{Name: name, Value: addr.String()})
	}
	return c
}

// SetDNS replaces the tailnet's DNS configuration and tells every node.
func (c *Control) SetDNS(d DNS) { c.Server.SetDNSConfig(d.config()) }

// Peer is an ordinary tsnet node (with gVisor's network stack, not a TUN)
// in the tailnet, standing in for another device.
type Peer struct {
	Server  *tsnet.Server
	ID      tailcfg.StableNodeID
	NodeKey key.NodePublic
	Addrs   []netip.Addr // its Tailscale addresses

	control *Control
}

// AdvertiseRoutes makes p the subnet router for routes, approved by the
// admin, and tells every node. Pass none to stop.
//
// The subnets exist only inside p, which gets the packets for all their
// addresses. To play a device in one, listen on its address with
// Server.Listen, for TCP or UDP, and send packets from it with Send.
// (Server.ListenPacket can receive on such an address, but not answer.)
func (p *Peer) AdvertiseRoutes(t testing.TB, routes ...netip.Prefix) {
	t.Helper()
	lc, err := p.Server.LocalClient()
	if err != nil {
		t.Fatalf("tailscaletest: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Without this pref, p's packet filter drops packets to the subnets.
	if _, err := lc.EditPrefs(ctx, &ipn.MaskedPrefs{
		Prefs:              ipn.Prefs{AdvertiseRoutes: slices.Clone(routes)},
		AdvertiseRoutesSet: true,
	}); err != nil {
		t.Fatalf("tailscaletest: advertising routes: %v", err)
	}
	p.control.Server.SetSubnetRoutes(p.NodeKey, slices.Clone(routes))
}

// Send sends an IP packet to the tailnet as it is, the way a subnet router
// passes on packets from its subnets. It takes ownership of pkt. The other
// nodes drop packets whose source is not an address of p or in a subnet that
// it advertises.
func (p *Peer) Send(pkt []byte) error { return p.Server.Sys().Tun.Get().InjectOutbound(pkt) }

// SendTo makes p send packets for routes to the newest node with hostname,
// which need not advertise them, as a peer does that puts anything into its
// tunnel. It returns once p does so.
func (p *Peer) SendTo(t testing.TB, hostname string, routes ...netip.Prefix) {
	t.Helper()
	lc, err := p.Server.LocalClient()
	if err != nil {
		t.Fatalf("tailscaletest: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := lc.EditPrefs(ctx, &ipn.MaskedPrefs{Prefs: ipn.Prefs{RouteAll: true}, RouteAllSet: true}); err != nil {
		t.Fatalf("tailscaletest: accepting routes: %v", err)
	}
	node := p.control.WaitNode(t, hostname)
	p.control.SetRoutes(t, hostname, routes...)
	sent := func() int64 {
		st, err := lc.Status(ctx)
		if err != nil {
			t.Fatalf("tailscaletest: %v", err)
		}
		if ps := st.Peer[node.Key]; ps != nil {
			return ps.TxBytes
		}
		return 0
	}
	const size = 1000 // more than what the tunnel itself sends
	for _, r := range routes {
		pkt := packet.Generate(packet.UDP4Header{
			IP4Header: packet.IP4Header{IPProto: ipproto.UDP, Src: p.Addrs[0], Dst: r.Addr()},
			SrcPort:   9, DstPort: 9,
		}, make([]byte, size))
		for before := sent(); sent() < before+size; time.Sleep(20 * time.Millisecond) {
			if err := p.Send(slices.Clone(pkt)); err != nil {
				t.Fatalf("tailscaletest: %v", err)
			}
		}
	}
}

// StartPeer starts an ephemeral peer called hostname and logs it in with
// whatever the login mode needs, approving it if approval is required. It
// waits up to 30 seconds for the peer to be running and stops it when the
// test ends.
func (c *Control) StartPeer(t testing.TB, hostname string) *Peer {
	t.Helper()
	s := &tsnet.Server{
		Dir:        t.TempDir(),
		ControlURL: c.URL,
		Hostname:   hostname,
		Store:      new(mem.Store),
		Ephemeral:  true,
		Logf:       logger.Discard,
		UserLogf:   logger.Discard,
	}
	if c.opts.Login == LoginAuthKey {
		s.AuthKey = c.AuthKey
	}
	t.Cleanup(func() { s.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lc, err := s.LocalClient() // starts s
	if err != nil {
		t.Fatalf("tailscaletest: peer %s: %v", hostname, err)
	}
	upDone := make(chan struct{})
	defer close(upDone)
	go func() { // play the user and the admin while Up waits
		for {
			if st, err := lc.StatusWithoutPeers(ctx); err == nil {
				if st.AuthURL != "" {
					c.Server.CompleteAuth(st.AuthURL)
				}
				if st.BackendState == ipn.NeedsMachineAuth.String() && st.Self != nil {
					c.Server.CompleteDeviceApproval(c.URL, c.URL+"/admin", &st.Self.PublicKey)
				}
			}
			select {
			case <-upDone:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}()
	st, err := s.Up(ctx)
	if err != nil {
		t.Fatalf("tailscaletest: peer %s: %v", hostname, err)
	}
	return &Peer{
		Server:  s,
		ID:      st.Self.ID,
		NodeKey: st.Self.PublicKey,
		Addrs:   slices.Clone(st.TailscaleIPs),
		control: c,
	}
}
