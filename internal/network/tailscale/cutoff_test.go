package tailscale

import (
	"context"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tailscale.com/health"
	"tailscale.com/net/netcheck"
	"tailscale.com/net/netmon"
	"tailscale.com/tailcfg"
	"tailscale.com/util/eventbus"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// TestCutOffUpdate checks the decision second by second, without tsnet.
func TestCutOffUpdate(t *testing.T) {
	const s, hold = time.Second, 5 * time.Second
	start := time.Now()
	const (
		both      = iota // the control server and the relays are there
		noControl        // only the relays
		noRelays         // only the control server
		nothing          // neither
		down             // no interface has an address
	)
	type report struct {
		at     time.Duration
		relays bool // some relay, or its computer, has answered
	}
	for _, tt := range []struct {
		name    string
		conns   map[time.Duration]int // from then on
		reports []report              // when tsnet has checked the network
		asleep  time.Duration         // when the device falls asleep, for an hour
		pings   bool                  // the relays' computers have answered pings, and nothing has come over UDP
		want    []string
	}{
		{name: "all is well", reports: []report{{0, true}}},
		{name: "never checked", conns: map[time.Duration]int{0: noControl}, want: []string{"ask 0s", "ask 31s", "ask 1m2s"}},
		{
			name:  "both are gone",
			conns: map[time.Duration]int{10 * s: nothing, 40 * s: both}, reports: []report{{0, true}, {12 * s, false}, {25 * s, false}},
			want: []string{"ask 10s", "17s cut off", "40s back"},
		},
		{
			name:  "for a moment, twice",
			conns: map[time.Duration]int{10 * s: nothing, 15 * s: both, 16 * s: nothing, 21 * s: both}, reports: []report{{11 * s, false}, {17 * s, false}},
			want: []string{"ask 10s"},
		},
		{
			name:  "only the control server is gone",
			conns: map[time.Duration]int{10 * s: noControl}, reports: []report{{0, true}, {11 * s, true}, {30 * s, true}},
			want: []string{"ask 10s", "ask 1m1s"},
		},
		{name: "only the relays are gone", conns: map[time.Duration]int{10 * s: noRelays}, reports: []report{{0, true}, {12 * s, false}}},
		{
			// The report from the time without relays says nothing any more.
			name:  "the relays are back, then the control server goes",
			conns: map[time.Duration]int{10 * s: noRelays, 12 * s: both, 20 * s: noControl}, reports: []report{{11 * s, false}, {40 * s, true}},
			want: []string{"ask 20s", "ask 1m11s"},
		},
		{
			name:  "the relays are back first",
			conns: map[time.Duration]int{10 * s: nothing}, reports: []report{{10 * s, false}, {30 * s, true}, {55 * s, true}},
			want: []string{"15s cut off", "30s back", "ask 1m26s"},
		},
		{
			// The report from before still has the relays.
			name:  "no interface",
			conns: map[time.Duration]int{10 * s: down, 20 * s: both}, reports: []report{{8 * s, true}},
			want: []string{"15s cut off", "20s back"},
		},
		{
			name:  "no interface, then no answer",
			conns: map[time.Duration]int{10 * s: down, 20 * s: nothing}, reports: []report{{8 * s, true}, {25 * s, false}},
			want: []string{"15s cut off", "ask 20s", "ask 56s", "ask 1m27s"},
		},
		{
			name:  "no interface for a moment, while the control server is gone",
			conns: map[time.Duration]int{10 * s: noControl, 30 * s: down, 34 * s: noControl}, reports: []report{{11 * s, true}, {36 * s, true}, {60 * s, true}},
			want: []string{"ask 10s"},
		},
		{
			name:  "it stays cut off while the reports get old",
			conns: map[time.Duration]int{10 * s: nothing}, reports: []report{{11 * s, false}},
			want: []string{"ask 10s", "16s cut off", "ask 42s", "ask 1m13s"},
		},
		{
			// The relay last said something after 5 seconds.
			name:  "both are gone, but the relay's computer answers pings",
			conns: map[time.Duration]int{10 * s: nothing, 86 * s: both}, reports: []report{{0, true}, {12 * s, true}, {40 * s, true}, {65 * s, true}}, pings: true,
			want: []string{"ask 10s", "1m21s cut off", "1m26s back"},
		},
		{
			name:  "only the control server is gone, and UDP is blocked",
			conns: map[time.Duration]int{10 * s: noControl}, reports: []report{{0, true}, {11 * s, true}, {30 * s, true}}, pings: true,
			want: []string{"ask 10s", "ask 1m1s"},
		},
		{
			// The interface goes right before that, and is not back at once.
			name:  "asleep",
			conns: map[time.Duration]int{10 * s: down, 16 * s: both}, reports: []report{{0, true}}, asleep: 12 * s,
		},
		{
			name:  "asleep while it is cut off",
			conns: map[time.Duration]int{10 * s: down, 60 * s: both}, reports: []report{{0, true}}, asleep: 20 * s,
			want: []string{"15s cut off", "1m0s back"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var c cutOff
			conns, was := both, false
			var got []string
			var heard time.Time
			for d := time.Duration(0); d <= 90*s; d += s {
				now := start.Add(d)
				if tt.asleep != 0 && d >= tt.asleep {
					now = now.Add(time.Hour)
				}
				if next, ok := tt.conns[d]; ok {
					conns = next
				}
				if (conns == both || conns == noControl) && d%(65*s) == 5*s {
					heard = now
				}
				var last *netcheck.Report
				for _, r := range tt.reports {
					if r.at <= d {
						last = &netcheck.Report{Now: start.Add(r.at), ICMPv4: tt.pings}
						if r.relays {
							last.RegionLatency = map[tailcfg.DERPRegionID]time.Duration{1: 1}
						}
					}
				}
				gone, ask := c.update(now, hold, connections{
					control: conns == both || conns == noRelays,
					up:      conns != down,
					report:  last,
					heard:   heard,
				})
				if gone != was {
					got = append(got, d.String()+map[bool]string{true: " cut off", false: " back"}[gone])
					was = gone
				}
				if ask {
					got = append(got, "ask "+d.String())
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLastHeard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bus := eventbus.New()
		defer bus.Close()
		h := health.NewTracker(bus)
		r := &netcheck.Report{RegionLatency: netcheck.RegionLatency{1: 1, 2: 1, 3: 1}}
		if got := lastHeard(h, r); !got.IsZero() {
			t.Errorf("nothing came: %v", got)
		}
		h.NoteDERPRegionReceivedFrame(1)
		time.Sleep(time.Second)
		h.NoteDERPRegionReceivedFrame(2)
		want := time.Now()
		time.Sleep(time.Second)
		h.NoteDERPRegionReceivedFrame(4) // not in the report
		for range 20 {                   // the regions come in any order
			if got := lastHeard(h, r); !got.Equal(want) {
				t.Fatalf("%v, want %v", got, want)
			}
		}
		if got := lastHeard(h, nil); !got.IsZero() {
			t.Errorf("before the first check: %v", got)
		}
	})
}

// A tailnet that is not connected is not cut off, and nothing is left of the
// time before.
func TestCutOffNotConnected(t *testing.T) {
	now := time.Now()
	c := cutOff{gone: true, lost: now, since: now, asked: now, last: now}
	if new(Network).isCutOff(&c, false) || c != (cutOff{asked: now}) {
		t.Errorf("cut off, or left %+v", c)
	}
}

// gate is a TCP server that passes connections on to target, until it is shut.
type gate struct {
	target string
	port   int

	mu    sync.Mutex
	shut  bool
	conns map[net.Conn]bool
}

func newGate(t *testing.T, target string) *gate {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{target: target, port: l.Addr().(*net.TCPAddr).Port, conns: make(map[net.Conn]bool)}
	var wg sync.WaitGroup
	t.Cleanup(func() { l.Close(); g.set(true); wg.Wait() })
	wg.Go(func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			wg.Go(func() { g.pass(c) })
		}
	})
	return g
}

func (g *gate) pass(in net.Conn) {
	defer in.Close()
	out, err := net.Dial("tcp", g.target)
	if err != nil {
		return
	}
	defer out.Close()
	g.mu.Lock()
	if g.shut {
		g.mu.Unlock()
		return
	}
	g.conns[in], g.conns[out] = true, true
	g.mu.Unlock()
	go func() { io.Copy(out, in); out.Close() }()
	io.Copy(in, out)
	g.mu.Lock()
	delete(g.conns, in)
	delete(g.conns, out)
	g.mu.Unlock()
}

// set shuts the gate, which ends all connections, or opens it.
func (g *gate) set(shut bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.shut = shut
	if shut {
		for c := range g.conns {
			c.Close()
		}
	}
}

// TestCutOff cuts a tailnet off from its control server and from its relay,
// and checks that only both together count.
func TestCutOff(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	control := newGate(t, strings.TrimPrefix(c.URL, "http://"))
	derp := c.Server.DERPMap.Regions[1].Nodes[0]
	relay := newGate(t, netip.AddrPortFrom(netip.MustParseAddr(derp.IPv4), uint16(derp.DERPPort)).String())
	derp.DERPPort = relay.port
	derp.STUNPort = -1 // it would answer without the relay
	c.URL = "http://" + netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(control.port)).String()

	var noInterface atomic.Bool
	t.Cleanup(func() { netmon.RegisterInterfaceGetter(nil) }) // it is process-wide
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		if noInterface.Load() {
			return nil, nil
		}
		// Whatever this computer is connected to.
		return []netmon.Interface{{
			Interface: &net.Interface{Index: 1000, Name: "test0", Flags: net.FlagUp},
			AltAddrs:  []net.Addr{&net.IPNet{IP: net.IPv4(192, 0, 2, 5), Mask: net.CIDRMask(24, 32)}},
		}}, nil
	})

	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected)
	conn, health := n.srv.Sys().MagicSock.Get(), n.srv.Sys().HealthTracker.Get()

	// Look at every status from here on.
	var mu sync.Mutex
	var changes []bool
	done := make(chan struct{})
	ctx, stop := context.WithCancel(t.Context())
	defer func() { stop(); <-done }()
	go func() {
		defer close(done)
		last := false
		for {
			st := n.Status()
			mu.Lock()
			if st.CutOff != last {
				last = st.CutOff
				changes = append(changes, last)
			}
			mu.Unlock()
			if st.State != network.Connected {
				t.Errorf("state %v", st.State)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-n.Changed():
			}
		}
	}()
	check := func(what string, want ...bool) {
		t.Helper()
		time.Sleep(5 * n.pollInterval) // enough for it to show
		mu.Lock()
		defer mu.Unlock()
		if !slices.Equal(changes, want) {
			t.Fatalf("%s: cut off changed to %v, want %v", what, changes, want)
		}
	}
	waitFor := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(30 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting: %s", what)
			}
		}
	}
	// checked waits until tsnet has checked the network from now on, and found
	// relays or none.
	checked := func(relays bool) {
		t.Helper()
		now := time.Now()
		waitFor("a check of the network", func() bool {
			r := conn.GetLastNetcheckReport(ctx)
			if r != nil && r.Now.After(now) && len(r.RegionLatency) > 0 == relays {
				return true
			}
			conn.ReSTUN("test") // does nothing while one runs
			return false
		})
	}
	hears := func(want bool) func() bool {
		return func() bool { return health.GetInPollNetMap() == want }
	}
	checked(true)
	check("both are there")
	if d := time.Since(lastHeard(health, conn.GetLastNetcheckReport(ctx))); d > relayMaxSilence {
		t.Errorf("tsnet has heard nothing from the relay for %v", d)
	}

	relay.set(true)
	checked(false)
	check("only the relay is gone")

	relay.set(false)
	control.set(true)
	waitFor("the control server is gone", hears(false))
	check("the last check is from the time without the relay")
	checked(true)
	check("only the control server is gone")

	relay.set(true)
	checked(false)
	check("both are gone", true)

	relay.set(false)
	control.set(false)
	waitFor("the control server is back", hears(true))
	check("both are back", true, false)

	// Without an address, tsnet does not check the network, and still has the
	// report with the relay. In a test it does so all the same, and it also goes
	// on to connect, so the control server has to go.
	control.set(true)
	waitFor("the control server is gone again", hears(false))
	checked(true)
	noInterface.Store(true)
	n.SystemChanged(true)
	check("no interface", true, false, true)
	if r := conn.GetLastNetcheckReport(ctx); len(r.RegionLatency) == 0 {
		t.Error("the relay is gone, too")
	}
	noInterface.Store(false)
	n.SystemChanged(true)
	control.set(false)
	waitFor("the control server is back again", hears(true))
	check("the interface is back", true, false, true, false)
}
