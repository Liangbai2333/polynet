package tailscale

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/envknob"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
	"tailscale.com/types/key"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// setUDP turns UDP off or on for the nodes, and so sends everything between
// them through the test DERP server, or directly. Nodes that start later do as
// the last call said.
func setUDP(on bool, nodes ...*tsnet.Server) {
	value := "true"
	if on {
		value = ""
	}
	envknob.Setenv("TS_DEBUG_ALWAYS_USE_DERP", value)
	for _, s := range nodes {
		s.Sys().MagicSock.Get().Rebind()
	}
}

// stopUDP turns UDP off for n while it runs. magicsock leaves its old sockets
// open then, and Close waits for the goroutines that read from them, which
// notice only when a packet comes.
func (n *testNetwork) stopUDP() {
	port := strconv.Itoa(int(n.srv.Sys().MagicSock.Get().LocalPort()))
	setUDP(false, n.srv)
	for _, host := range []string{"127.0.0.1", "::1"} {
		if c, err := net.Dial("udp", net.JoinHostPort(host, port)); err == nil {
			c.Write([]byte{0})
			c.Close()
		}
	}
}

// waitPeer waits for a snapshot in which the only peer is as ok wants it.
func (n *testNetwork) waitPeer(t *testing.T, what string, ok func(network.Peer) bool) network.Peer {
	t.Helper()
	return n.wait(t, what, func(st network.Status) bool { return len(st.Peers) == 1 && ok(st.Peers[0]) }, nil).Peers[0]
}

// pingOnline is Ping as the daemon calls it, for a peer that is online. A packet
// can get lost, most of all when the peer has only just connected, so it asks
// again if there is no answer.
func (n *testNetwork) pingOnline(t *testing.T, id string) (latency time.Duration, ok bool) {
	for all := testCtx(t); !ok && all.Err() == nil; {
		ctx, cancel := context.WithTimeout(all, 3*time.Second)
		latency, ok = n.Ping(ctx, id)
		cancel()
	}
	return latency, ok
}

// TestPathAndPing goes from DERP to a direct path and back, and pings the peer
// each time.
func TestPathAndPing(t *testing.T) {
	setUDP(false)
	t.Cleanup(func() { setUDP(true) }) // after the nodes close

	const delay = 25 * time.Millisecond
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, DERPDelay: delay})
	n := newTestNetwork(t, c, "mac", "")
	var fetches atomic.Int64
	n.derpMap = func(ctx context.Context) (*tailcfg.DERPMap, error) {
		fetches.Add(1)
		return n.lc.CurrentDERPMap(ctx)
	}
	n.start(t)
	n.waitState(t, network.Connected)
	p := c.StartPeer(t, "peer")
	c.SetAccess(t, "peer", tailscaletest.AllowTCP(1)) // UDP and nearly all TCP would not get through
	idle := n.waitPeer(t, "the peer", func(p network.Peer) bool { return p.Online })
	if idle.Path != network.PathUnknown || idle.Relay != (network.Relay{}) {
		t.Errorf("before any packet: %v, Relay %+v", idle.Path, idle.Relay)
	}

	// DERP is on the way there and on the way back.
	const relayed = 4 * delay
	for i := range 2 {
		if d, ok := n.pingOnline(t, idle.ID); !ok || d < relayed || d > relayed+200*time.Millisecond {
			t.Errorf("Ping %d over DERP = %v, %t; want a little more than %v", i, d, ok, relayed)
		}
	}
	overDERP := func(p network.Peer) bool {
		return p.Path == network.PathRelayed && p.Endpoint == "" &&
			p.Relay == network.Relay{Kind: network.RelayServer, Code: tailscaletest.DERPCode, Name: tailscaletest.DERPName}
	}
	n.waitPeer(t, "the peer over DERP", overDERP)

	probe := func(p network.Peer) { // makes tsnet look for a path
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		n.Ping(ctx, p.ID)
	}
	setUDP(true, n.srv, p.Server)
	direct := func(p network.Peer) bool {
		probe(p)
		return p.Path == network.PathDirect && p.Relay == network.Relay{}
	}
	endpoint := n.waitPeer(t, "the peer directly", direct).Endpoint
	ends := c.Server.Node(p.NodeKey).Endpoints // where the peer says that it is
	if at, err := netip.ParseAddrPort(endpoint); err != nil || !slices.Contains(ends, at) {
		t.Errorf("Endpoint is none of the peer's: %v", err)
	}
	if d, ok := n.pingOnline(t, idle.ID); !ok || d <= 0 || d >= relayed {
		t.Errorf("Ping over a direct path = %v, %t; want less than %v", d, ok, relayed)
	}

	n.stopUDP()
	n.waitPeer(t, "the peer over DERP again", func(p network.Peer) bool {
		probe(p)
		return overDERP(p)
	})
	if got := fetches.Load(); got != 1 {
		t.Errorf("fetched the DERP map %d times, want once", got)
	}

	// tsnet's own debug logs have addresses in them.
	for line := range strings.Lines(n.logs.String()) {
		if !strings.Contains(line, "level=DEBUG") || strings.Contains(line, `msg="tailscale: `) {
			if slices.ContainsFunc(ends, func(at netip.AddrPort) bool { return strings.Contains(line, at.String()) }) {
				t.Error("the peer's address is in the logs")
			}
		}
	}
}

// Whoever shows the peer that it pings does not have to wait for the next poll
// to see the path that this led to.
func TestPathRightAfterPing(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.pollInterval = time.Hour
	n.start(t)
	n.waitState(t, network.Connected)
	c.StartPeer(t, "peer")
	idle := n.waitPeer(t, "the peer", func(p network.Peer) bool { return p.Online })
	if idle.Path != network.PathUnknown {
		t.Fatalf("before any packet: %v", idle.Path)
	}
	for deadline := time.Now().Add(10 * time.Second); n.Status().Peers[0].Path != network.PathDirect; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after pings for 10 seconds: %v", n.Status().Peers[0].Path)
		}
		n.pingOnline(t, idle.ID)
	}
}

func TestPing(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	n := newTestNetwork(t, c, "mac", "")
	p := c.StartPeer(t, "peer")
	id := string(p.ID)
	// noAnswer checks that Ping gives up after about as long as it should.
	noAnswer := func(when string, ctx context.Context, id string, after time.Duration) {
		t.Helper()
		began := time.Now()
		d, ok := n.Ping(ctx, id)
		if ok || d != 0 {
			t.Errorf("%s: Ping = %v, %t", when, d, ok)
		}
		if took := time.Since(began); took < after || took > after+3*time.Second {
			t.Errorf("%s: Ping took %v, want %v", when, took, after)
		}
	}

	noAnswer("before Start", testCtx(t), id, 0)
	n.start(t)
	n.waitState(t, network.NeedsLogin)
	noAnswer("before the login", testCtx(t), id, 0)
	n.login(t, c)
	n.wait(t, "the peer", func(st network.Status) bool { return len(st.Peers) > 0 }, nil)
	noAnswer("a peer that does not exist", testCtx(t), "nobody", 0)
	done, cancel := context.WithCancel(context.Background())
	cancel()
	noAnswer("with ctx canceled", done, id, 0)

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if d, ok := n.pingOnline(t, id); !ok || d <= 0 {
				t.Errorf("one of several at once: Ping = %v, %t", d, ok)
			}
		})
	}
	wg.Wait()

	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	noAnswer("after logging out", testCtx(t), id, 0)
	n.login(t, c)
	n.wait(t, "the peer again", func(st network.Status) bool { return len(st.Peers) > 0 }, nil)

	// The peer is gone, but the control server still says that it is online.
	p.Server.Close()
	short, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	noAnswer("a peer that is gone", short, id, 500*time.Millisecond)

	const waiting = 8
	answers := make(chan bool, waiting)
	started := make(chan struct{}, waiting)
	ping := n.sendPing
	n.sendPing = func(ctx context.Context, addr netip.Addr, typ tailcfg.PingType) (*ipnstate.PingResult, error) {
		started <- struct{}{}
		return ping(ctx, addr, typ)
	}
	for range waiting {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, ok := n.Ping(ctx, id)
			answers <- ok
		}()
	}
	for range waiting {
		<-started
	}
	began := time.Now()
	n.Close() // ends the pings, and waits for that
	// If a ping is canceled right after it has connected to tsnet's local API,
	// tsnet waits 5 seconds for a request there before it closes.
	if took := time.Since(began); took > 8*time.Second {
		t.Errorf("Close took %v", took)
	}
	for range waiting {
		if <-answers {
			t.Error("a ping during Close got an answer from a peer that is gone")
		}
	}
	noAnswer("after Close", testCtx(t), id, 0)
}

// The control server says that the peer, which is still running, is offline.
func TestPingOffline(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected)
	p := c.StartPeer(t, "peer")
	n.waitPeer(t, "the peer", func(p network.Peer) bool { return p.Online })
	if _, ok := n.pingOnline(t, string(p.ID)); !ok {
		t.Error("no answer from the peer while it is online")
	}
	c.SetOffline(t, "mac", p)
	n.waitPeer(t, "the peer, offline", func(p network.Peer) bool { return !p.Online })
	began := time.Now()
	if d, ok := n.Ping(testCtx(t), string(p.ID)); ok {
		t.Errorf("Ping of an offline peer = %v", d)
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("Ping of an offline peer took %v", took)
	}
}

// Start holds the lock until tsnet is up. Ping does not wait for that.
func TestPingDuringStart(t *testing.T) {
	n, _ := newUnstartedNetwork(t)
	n.mu.Lock()
	defer n.mu.Unlock()
	done := make(chan bool, 1)
	go func() {
		_, ok := n.Ping(context.Background(), "n1")
		done <- ok
	}()
	select {
	case ok := <-done:
		if ok {
			t.Error("Ping got an answer during Start")
		}
	case <-time.After(5 * time.Second):
		t.Error("Ping blocked during Start")
	}
}

// newNetworkWith returns a network without tsnet that has the state and peer.
func newNetworkWith(t *testing.T, state network.State, peer network.Peer) *Network {
	n, _ := newUnstartedNetwork(t)
	n.phase, n.ctx, n.lc = phaseStarted, t.Context(), new(local.Client)
	n.status.Store(&network.Status{State: state, Peers: []network.Peer{peer}})
	return n
}

func TestPingNeedsConnection(t *testing.T) {
	addrs := []netip.Addr{netip.MustParseAddr("100.64.0.2")}
	for _, tt := range []struct {
		name  string
		state network.State
		peer  network.Peer
	}{
		{"not connected", network.Connecting, network.Peer{ID: "n1", Online: true, Addrs: addrs}},
		{"offline", network.Connected, network.Peer{ID: "n1", Addrs: addrs}},
		{"another peer", network.Connected, network.Peer{ID: "n2", Online: true, Addrs: addrs}},
		{"without an address", network.Connected, network.Peer{ID: "n1", Online: true}},
	} {
		n := newNetworkWith(t, tt.state, tt.peer)
		n.sendPing = func(context.Context, netip.Addr, tailcfg.PingType) (*ipnstate.PingResult, error) {
			t.Errorf("%s: sent a ping", tt.name)
			return nil, errors.New("not reached")
		}
		if d, ok := n.Ping(context.Background(), "n1"); ok {
			t.Errorf("%s: Ping = %v", tt.name, d)
		}
	}
}

// The first ping over DERP can take longer, as tsnet connects to the region
// first, so there is a second one.
func TestPingTwiceOverDERP(t *testing.T) {
	type answer struct {
		r   *ipnstate.PingResult
		err error
	}
	direct := func(ms float64) answer {
		return answer{r: &ipnstate.PingResult{LatencySeconds: ms / 1000, Endpoint: "192.0.2.1:41641"}}
	}
	derp := func(ms float64) answer {
		return answer{r: &ipnstate.PingResult{LatencySeconds: ms / 1000, DERPRegionID: 2}}
	}
	none := answer{err: errors.New("no answer")}
	addr := netip.MustParseAddr("100.64.0.2")
	for _, tt := range []struct {
		name    string
		answers []answer
		want    time.Duration
		ok      bool
	}{
		{"direct", []answer{direct(10)}, 10 * time.Millisecond, true},
		{"DERP", []answer{derp(900), derp(100)}, 100 * time.Millisecond, true},
		{"DERP, then a direct path", []answer{derp(900), direct(10)}, 10 * time.Millisecond, true},
		{"DERP, then no answer", []answer{derp(900), none}, 900 * time.Millisecond, true},
		{"peer relay", []answer{{r: &ipnstate.PingResult{LatencySeconds: 0.05, PeerRelay: "192.0.2.9:7777:vni:5"}}}, 50 * time.Millisecond, true},
		{"no answer", []answer{none}, 0, false},
		{"an error in the answer", []answer{{r: &ipnstate.PingResult{Err: "no matching peer"}}}, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := newNetworkWith(t, network.Connected, network.Peer{ID: "n1", Online: true, Addrs: []netip.Addr{addr}})
			pings := 0
			n.sendPing = func(_ context.Context, to netip.Addr, typ tailcfg.PingType) (*ipnstate.PingResult, error) {
				if to != addr || typ != tailcfg.PingDisco {
					t.Errorf("ping of %v with %v", to, typ)
				}
				if pings++; pings > len(tt.answers) {
					t.Fatal("too many pings")
				}
				a := tt.answers[pings-1]
				return a.r, a.err
			}
			if d, ok := n.Ping(context.Background(), "n1"); d != tt.want || ok != tt.ok || pings != len(tt.answers) {
				t.Errorf("Ping = %v, %t after %d pings; want %v, %t after %d", d, ok, pings, tt.want, tt.ok, len(tt.answers))
			}
		})
	}
}

func TestRegionNames(t *testing.T) {
	status := func(peers ...ipnstate.PeerStatus) *ipnstate.Status {
		st := &ipnstate.Status{Peer: make(map[key.NodePublic]*ipnstate.PeerStatus)}
		for _, p := range peers {
			st.Peer[key.NewNode().Public()] = &p
		}
		return st
	}
	in := func(code string) ipnstate.PeerStatus { return ipnstate.PeerStatus{Relay: code, Active: true} }
	idle := ipnstate.PeerStatus{Relay: "new"}
	direct := ipnstate.PeerStatus{Relay: "new", Active: true, CurAddr: "192.0.2.1:41641"}
	peerRelay := ipnstate.PeerStatus{Relay: "new", Active: true, PeerRelay: "192.0.2.9:7777:vni:5"}

	fetches := 0
	regions := []*tailcfg.DERPRegion{{RegionCode: "tok", RegionName: "Tokyo"}, {RegionCode: "own"}}
	var fail error
	fetch := func(context.Context) (*tailcfg.DERPMap, error) {
		fetches++
		m := &tailcfg.DERPMap{Regions: make(map[tailcfg.DERPRegionID]*tailcfg.DERPRegion)}
		for i, r := range regions {
			m.Regions[tailcfg.DERPRegionID(i+1)] = r
		}
		return m, fail
	}
	fra := &tailcfg.DERPRegion{RegionCode: "fra", RegionName: "Frankfurt"}
	lost := errors.New("the test says no")
	start := time.Now()
	var r regionNames
	for _, step := range []struct {
		name    string
		at      time.Duration
		gen     uint64
		st      *ipnstate.Status
		add     *tailcfg.DERPRegion // to the map, before
		fail    error
		fetches int // in all
		code    string
		want    string
	}{
		{"no peer over DERP", 0, 1, status(idle, direct, peerRelay), nil, nil, 0, "tok", ""},
		{"failed", 1 * time.Second, 1, status(in("tok")), nil, lost, 1, "tok", ""},
		{"not right again", 60 * time.Second, 1, status(in("tok")), nil, nil, 1, "tok", ""},
		{"a minute later", 61 * time.Second, 1, status(in("tok")), nil, nil, 2, "tok", "Tokyo"},
		{"known", 1000 * time.Second, 1, status(in("tok"), idle), nil, nil, 2, "tok", "Tokyo"},
		{"without a name", 1001 * time.Second, 1, status(in("own")), nil, nil, 2, "own", ""},
		{"a new one", 1002 * time.Second, 1, status(in("tok"), in("fra")), fra, nil, 3, "fra", "Frankfurt"},
		{"one that is not in the map", 1003 * time.Second, 1, status(in("odd")), nil, nil, 3, "odd", ""},
		{"still not", 1062 * time.Second, 1, status(in("odd")), nil, nil, 4, "odd", ""},
		{"soon after, again", 1063 * time.Second, 1, status(in("odd")), nil, nil, 4, "tok", "Tokyo"},
		{"after a new login", 1064 * time.Second, 2, status(in("tok")), nil, nil, 5, "tok", "Tokyo"},
		{"after another, over no DERP", 1065 * time.Second, 3, status(idle), nil, nil, 5, "tok", ""},
	} {
		if step.add != nil {
			regions = append(regions, step.add)
		}
		fail = step.fail
		if err := r.update(context.Background(), step.st, step.gen, start.Add(step.at), fetch); !errors.Is(err, step.fail) {
			t.Errorf("%s: %v", step.name, err)
		}
		if fetches != step.fetches || r.byCode[step.code] != step.want {
			t.Fatalf("%s: %d fetches, %s is %q; want %d, %q", step.name, fetches, step.code, r.byCode[step.code], step.fetches, step.want)
		}
	}
}
