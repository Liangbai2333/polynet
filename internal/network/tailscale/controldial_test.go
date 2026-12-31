package tailscale

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/net/dnscache"
	"tailscale.com/tsnet"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

func TestControlHost(t *testing.T) {
	for url, want := range map[string]string{
		"":                                   "controlplane.tailscale.com",
		"https://login.tailscale.com":        "controlplane.tailscale.com", // where tsnet connects to for it
		"https://controlplane.tailscale.com": "controlplane.tailscale.com",
		"https://headscale.example:8443/x":   "headscale.example",
		"http://192.0.2.1:8080":              "192.0.2.1",
		"https://[2001:db8::1]":              "2001:db8::1",
		"https://b\u00fccher.example":        "xn--bcher-kva.example", // as net/http asks for it
		"http://%zz":                         "",
	} {
		if got := ControlHost(url); got != want {
			t.Errorf("ControlHost(%q) = %q, want %q", url, got, want)
		}
	}
}

// Only the control server's own fake IP is dialed over the system's routes,
// and nothing is dialed for one that is not the control server's.
func TestControlDialerPaths(t *testing.T) {
	const (
		bound  = "bound"
		routed = "routed"
		none   = "none"
	)
	control := []netip.Addr{netip.MustParseAddr("198.18.0.5"), netip.MustParseAddr("2001:db8::5")}
	mapped := []netip.Addr{netip.MustParseAddr("::ffff:198.18.0.5")}
	tests := []struct {
		name    string
		addr    string
		addrs   []netip.Addr // the control server's
		err     error        // of the lookup
		want    string
		lookups int
	}{
		{"an ordinary address", "192.0.2.1:443", control, nil, bound, 0},
		{"just below the fake IPs", "198.17.255.255:443", control, nil, bound, 0},
		{"just above the fake IPs", "198.20.0.0:443", control, nil, bound, 0},
		{"an IPv6 address", "[2001:db8::5]:443", control, nil, bound, 0},
		{"a name", "control.example:443", control, nil, bound, 0},
		{"the control server's fake IP", "198.18.0.5:443", control, nil, routed, 1},
		{"at the port in its URL", "198.18.0.5:8443", control, nil, routed, 1},
		{"at another port", "198.18.0.5:8080", control, nil, none, 0},
		{"with a real address too", "198.18.0.5:443", []netip.Addr{control[0], netip.MustParseAddr("192.0.2.1")}, nil, none, 1},
		{"in a network that comes during the lookup", "198.19.8.8:443", []netip.Addr{netip.MustParseAddr("198.19.8.8")}, nil, none, 1},
		{"written as IPv6", "[::ffff:198.18.0.5]:443", control, nil, routed, 1},
		{"found as IPv6", "198.18.0.5:80", mapped, nil, routed, 1},
		{"another fake IP", "198.18.0.6:443", control, nil, none, 1},
		{"the last fake IP", "198.19.255.255:443", control, nil, none, 1},
		{"the control server has a real address now", "198.18.0.5:443", []netip.Addr{netip.MustParseAddr("192.0.2.1")}, nil, none, 1},
		{"the lookup fails", "198.18.0.5:443", nil, errors.New("no answer"), none, 1},
		{"Polynet's fake IP", "198.18.64.5:443", []netip.Addr{netip.MustParseAddr("198.18.64.5")}, nil, bound, 0},
		{"in one of Polynet's networks", "198.19.7.7:443", []netip.Addr{netip.MustParseAddr("198.19.7.7")}, nil, bound, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dials, lookups := []string{}, 0
			n, err := New(Config{Name: "home", ControlURL: "https://control.example:8443", Hostname: "mac"}, Options{
				StateDir: t.TempDir(),
				FakeIPs:  netip.MustParsePrefix("198.18.64.0/18"),
				RoutedToTUN: func(a netip.Addr) bool {
					return a == netip.MustParseAddr("198.19.7.7") || lookups > 0 && a == netip.MustParseAddr("198.19.8.8")
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			dialer := func(way string) func(context.Context, string, string) (net.Conn, error) {
				return func(_ context.Context, network, addr string) (net.Conn, error) {
					if network != "tcp" || addr != tt.addr {
						t.Errorf("dialed %s %s, want tcp %s", network, addr, tt.addr)
					}
					dials = append(dials, way)
					c, _ := net.Pipe()
					return c, nil
				}
			}
			n.boundDial, n.routedDial = dialer(bound), dialer(routed)
			n.lookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
				if host != "control.example" {
					t.Errorf("looked up %q", host)
				}
				lookups++
				return tt.addrs, tt.err
			}
			c, err := n.controlDialer(nil).dial(t.Context(), "tcp", tt.addr)
			if (err != nil) != (tt.want == none) {
				t.Errorf("dial: %v", err)
			}
			if err == nil {
				c.Close()
			}
			if want := slices.DeleteFunc([]string{tt.want}, func(s string) bool { return s == none }); !slices.Equal(dials, want) {
				t.Errorf("dialed %q, want %q", dials, want)
			}
			if lookups != tt.lookups {
				t.Errorf("%d lookups, want %d", lookups, tt.lookups)
			}
		})
	}
}

func TestControlPorts(t *testing.T) {
	for url, want := range map[string][]uint16{
		"":                                 {80, 443},
		"https://headscale.example":        {80, 443},
		"http://headscale.example:8080/x":  {80, 443, 8080},
		"https://[2001:db8::1]:8443":       {80, 443, 8443},
		"https://headscale.example:123456": {80, 443},
	} {
		if got := controlPorts(url); !slices.Equal(got, want) {
			t.Errorf("controlPorts(%q) = %v, want %v", url, got, want)
		}
	}
}

// A lookup that gets no answer holds up a dial for 3 seconds, or for as long
// as the dial may take.
func TestControlDialerSlowLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &controlDialer{
			host: "control.example", ports: []uint16{443},
			ours: func(netip.Addr) bool { return false },
			log:  slog.New(slog.DiscardHandler),
			lookup: func(ctx context.Context, _ string) ([]netip.Addr, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		}
		for _, tt := range []struct{ limit, want time.Duration }{
			{time.Minute, 3 * time.Second},
			{time.Second, time.Second},
		} {
			ctx, cancel := context.WithTimeout(t.Context(), tt.limit)
			start := time.Now()
			if _, err := d.dial(ctx, "tcp", "198.18.0.5:443"); err == nil {
				t.Error("dialed without an answer")
			}
			if took := time.Since(start); took != tt.want {
				t.Errorf("a dial with %v to go took %v, want %v", tt.limit, took, tt.want)
			}
			cancel()
		}
	})
}

// closeStale closes the connections to addresses that the control server does
// not have any more, and only those.
func TestControlDialerCloseStale(t *testing.T) {
	a, b := netip.MustParseAddr("198.18.0.5"), netip.MustParseAddr("198.18.0.6")
	var (
		addrs   = []netip.Addr{a, b}
		fail    error
		lookups int
	)
	pipe := func(context.Context, string, string) (net.Conn, error) {
		c, _ := net.Pipe()
		return c, nil
	}
	d := &controlDialer{
		host: "control.example", ports: []uint16{443}, bound: pipe, routed: pipe,
		ours: func(netip.Addr) bool { return false },
		log:  slog.New(slog.DiscardHandler),
		lookup: func(context.Context, string) ([]netip.Addr, error) {
			lookups++
			return addrs, fail
		},
	}
	dial := func(addr string) net.Conn {
		t.Helper()
		c, err := d.dial(t.Context(), "tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	closed := func(c net.Conn) bool {
		c.SetReadDeadline(time.Now())
		_, err := c.Read(make([]byte, 1))
		return errors.Is(err, io.ErrClosedPipe)
	}
	check := func(what string, wantLookups int, conns map[net.Conn]bool) {
		t.Helper()
		lookups = 0
		d.closeStale(t.Context())
		if lookups != wantLookups {
			t.Errorf("%s: %d lookups, want %d", what, lookups, wantLookups)
		}
		for c, want := range conns {
			if got := closed(c); got != want {
				t.Errorf("%s: closed = %v, want %v", what, got, want)
			}
		}
	}

	real := dial("192.0.2.1:443")
	check("no connection over the system's routes", 0, map[net.Conn]bool{real: false})

	onA, onB := dial("198.18.0.5:443"), dial("198.18.0.6:443")
	check("nothing changed", 1, map[net.Conn]bool{real: false, onA: false, onB: false})

	addrs, fail = nil, errors.New("no answer")
	check("the lookup failed", 1, map[net.Conn]bool{real: false, onA: false, onB: false})

	addrs, fail = []netip.Addr{b}, nil
	check("one address is gone", 1, map[net.Conn]bool{real: false, onA: true, onB: false})

	addrs = []netip.Addr{netip.MustParseAddr("192.0.2.1")}
	check("the proxy is gone", 1, map[net.Conn]bool{real: false, onA: true, onB: true})
	check("none left", 0, map[net.Conn]bool{real: false})

	addrs = []netip.Addr{a}
	dial("198.18.0.5:443").Close()
	check("closed by tsnet", 0, nil)
}

// tsnet remembers the control server's real address. If nothing answers there,
// because only a proxy that has started since leads to the server, the same
// attempt goes on to ask DNS again and connects through the proxy.
func TestControlDialerStaleRealIP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		addrs := []netip.Addr{controlReal}
		lookup := func(context.Context, string) ([]netip.Addr, error) { return addrs, nil }
		reachable := true
		routed := 0
		d := &controlDialer{
			host: "control.test", ports: []uint16{443},
			ours: func(netip.Addr) bool { return false },
			log:  slog.New(slog.DiscardHandler),
			bound: func(ctx context.Context, _, _ string) (net.Conn, error) {
				if !reachable {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				c, _ := net.Pipe()
				return c, nil
			},
			routed: func(context.Context, string, string) (net.Conn, error) {
				routed++
				c, _ := net.Pipe()
				return c, nil
			},
			lookup: lookup,
		}
		dial := dnscache.Dialer(d.dial, &dnscache.Resolver{LookupIPForTest: lookup, Logf: t.Logf})
		connect := func() {
			t.Helper()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second) // as tsnet
			defer cancel()
			c, err := dial(ctx, "tcp", "control.test:443")
			if err != nil {
				t.Fatal(err)
			}
			c.Close()
		}
		connect()
		if routed != 0 {
			t.Fatal("the real address was dialed over the system's routes")
		}
		addrs, reachable = []netip.Addr{controlFake}, false
		connect()
		if routed != 1 {
			t.Errorf("%d dials over the system's routes, want 1", routed)
		}
	})
}

// A check that ran while a connection was being made did not see it, so there
// is another one.
func TestControlDialerCheckDuringDial(t *testing.T) {
	addrs := []netip.Addr{controlFake}
	check := false
	rechecks := 0
	d := &controlDialer{
		host:   "control.test",
		ports:  []uint16{443},
		ours:   func(netip.Addr) bool { return false },
		log:    slog.New(slog.DiscardHandler),
		lookup: func(context.Context, string) ([]netip.Addr, error) { return addrs, nil },

		recheck: func() { rechecks++ },
	}
	d.routed = func(ctx context.Context, _, _ string) (net.Conn, error) {
		if check { // the proxy starts again, and has other fake IPs
			addrs = []netip.Addr{netip.MustParseAddr("198.18.0.6")}
			d.closeStale(ctx)
		}
		c, _ := net.Pipe()
		return c, nil
	}
	for _, check = range []bool{false, true} {
		rechecks = 0
		c, err := d.dial(t.Context(), "tcp", "198.18.0.5:443")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if want := map[bool]int{true: 1}[check]; rechecks != want {
			t.Errorf("%d checks after the dial, want %d", rechecks, want)
		}
	}
	d.closeStale(t.Context())
	if len(d.conns) != 0 {
		t.Errorf("%d connections to an old fake IP are left", len(d.conns))
	}
}

// proxied is a control server, called control.test, that has a fake IP while a
// proxy runs and a real address otherwise. Both lead to the test's server.
type proxied struct {
	n *testNetwork

	mu      sync.Mutex
	addrs   []netip.Addr  // of control.test
	lookups int           // by Polynet
	held    chan struct{} // they get no answer until this is closed
	dials   map[string]int
	open    map[string]int
}

var (
	controlFake = netip.MustParseAddr("198.18.0.5")
	controlReal = netip.MustParseAddr("192.0.2.10")
)

// newProxied returns a network whose control server has the address addr. The
// network has not started.
func newProxied(t *testing.T, c *tailscaletest.Control, addr netip.Addr) *proxied {
	t.Helper()
	p := &proxied{dials: map[string]int{}, open: map[string]int{}}
	p.set(addr)

	// tsnet connects to port 443 again if it was connected just before.
	https := httptest.NewUnstartedServer(c.Server)
	https.StartTLS()
	t.Cleanup(https.Close)
	servers := map[string]string{
		"80":  c.Server.HTTPTestServer.Listener.Addr().String(),
		"443": https.Listener.Addr().String(),
	}

	// tsnet has its own lookups, and remembers what they find.
	cache := dnscache.Get()
	forward := cache.Forward
	cache.Forward = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go p.serveDNS(server)
		return client, nil
	}}
	t.Cleanup(func() { cache.Forward = forward })

	p.n = newTestNetwork(t, c, "mac", "")
	p.n.cfg.ControlURL = "http://control.test"
	dial := func(way string, to netip.Addr) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil || host != to.String() || servers[port] == "" {
				t.Errorf("%s dial to %s %s, want %v", way, network, addr, to)
				return nil, errors.New("not in this test")
			}
			p.mu.Lock()
			p.dials[way]++
			works := slices.Contains(p.addrs, to) || to == controlReal
			p.mu.Unlock()
			if !works { // nobody answers there without the proxy
				<-ctx.Done()
				return nil, ctx.Err()
			}
			var d net.Dialer
			conn, err := d.DialContext(ctx, network, servers[port])
			if err != nil {
				return nil, err
			}
			p.mu.Lock()
			defer p.mu.Unlock()
			p.open[way]++
			return &countedConn{Conn: conn, closed: sync.OnceFunc(func() {
				p.mu.Lock()
				defer p.mu.Unlock()
				p.open[way]--
			})}, nil
		}
	}
	p.n.boundDial, p.n.routedDial = dial("bound", controlReal), dial("routed", controlFake)
	p.n.lookupIP = func(ctx context.Context, host string) ([]netip.Addr, error) {
		if host != "control.test" {
			t.Errorf("looked up %q", host)
		}
		p.mu.Lock()
		p.lookups++
		addrs, held := p.addrs, p.held
		p.mu.Unlock()
		if held != nil {
			select {
			case <-held:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return addrs, nil
	}
	return p
}

type countedConn struct {
	net.Conn
	closed func()
}

func (c *countedConn) Close() error {
	c.closed()
	return c.Conn.Close()
}

func (p *proxied) set(addr netip.Addr) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.addrs = []netip.Addr{addr}
}

// hold keeps lookups by Polynet from getting an answer until answer is called.
func (p *proxied) hold() (answer func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	held := make(chan struct{})
	p.held = held
	return func() { close(held) }
}

// count returns how many dials there were one way and how many of the
// connections are open.
func (p *proxied) count(way string) (dials, open int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dials[way], p.open[way]
}

func (p *proxied) looked() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lookups
}

// serveDNS answers queries for A records with p.addrs, over a stream.
func (p *proxied) serveDNS(conn net.Conn) {
	defer conn.Close()
	for {
		var size [2]byte
		if _, err := io.ReadFull(conn, size[:]); err != nil {
			return
		}
		b := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(conn, b); err != nil {
			return
		}
		var msg dnsmessage.Message
		if err := msg.Unpack(b); err != nil {
			return
		}
		msg.Response, msg.RecursionAvailable, msg.Additionals = true, true, nil
		if q := msg.Questions[0]; q.Name.String() != "control.test." {
			msg.RCode = dnsmessage.RCodeNameError
		} else if q.Type == dnsmessage.TypeA {
			p.mu.Lock()
			for _, a := range p.addrs {
				msg.Answers = append(msg.Answers, resource(q, addrBody(a)))
			}
			p.mu.Unlock()
		}
		b, err := msg.Pack()
		if err != nil {
			return
		}
		conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...))
	}
}

// follows checks that the network hears from its control server.
func (p *proxied) follows(t *testing.T, c *tailscaletest.Control, domain string) {
	t.Helper()
	c.SetDNS(tailscaletest.DNS{MagicDNS: true, Split: map[string][]string{domain: {"192.0.2.53"}}})
	p.n.wait(t, "news from the control server about "+domain, func(st network.Status) bool {
		return strings.Contains(strings.Join(st.DNSDomains, " "), domain)
	}, nil)
}

// The control server is reached while a proxy gives it a fake IP. When the
// proxy stops, the connection through it is closed and tsnet connects to the
// real address, although it remembers the fake one for 10 minutes.
func TestControlFakeIPThenReal(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	p := newProxied(t, c, controlFake)
	p.n.start(t)
	p.n.waitState(t, network.Connected)
	p.follows(t, c, "one.example")
	if dials, open := p.count("routed"); dials == 0 || open == 0 {
		t.Errorf("%d dials and %d connections over the system's routes, want some", dials, open)
	}

	// Without a change, the connection stays.
	before, _ := p.count("routed")
	looked := p.looked()
	p.n.SystemChanged(false)
	waitFor(t, "the control server is looked up", func() bool { return p.looked() > looked })
	p.follows(t, c, "two.example")
	if dials, open := p.count("routed"); dials != before || open == 0 {
		t.Errorf("%d dials and %d connections over the system's routes, want %d and some", dials, open, before)
	}

	p.set(controlReal)
	start := time.Now()
	p.n.SystemChanged(false)
	waitFor(t, "the connections through the proxy are closed", func() bool { _, open := p.count("routed"); return open == 0 })
	waitFor(t, "tsnet has connected to the real address", func() bool { _, open := p.count("bound"); return open > 0 })
	p.follows(t, c, "three.example")
	t.Logf("connected again after %v", time.Since(start))
	if dials, _ := p.count("routed"); dials != before {
		t.Errorf("%d dials to the fake IP after the proxy stopped", dials-before)
	}
}

// A connection to the control server's real address stays when a proxy starts.
// (After a sleep, tsnet can decide by itself to connect again.)
func TestControlRealIPThenFake(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	p := newProxied(t, c, controlReal)
	p.n.start(t)
	p.n.waitState(t, network.Connected)
	p.follows(t, c, "one.example")
	before, open := p.count("bound")

	p.set(controlFake)
	p.n.SystemChanged(false)
	p.follows(t, c, "two.example")
	time.Sleep(200 * time.Millisecond) // for what must not happen
	if dials, stillOpen := p.count("bound"); dials != before || stillOpen != open {
		t.Errorf("%d dials and %d connections, want %d and %d as before", dials, stillOpen, before, open)
	}
	if dials, _ := p.count("routed"); dials != 0 {
		t.Errorf("%d dials over the system's routes", dials)
	}
	if n := p.looked(); n != 0 {
		t.Errorf("%d lookups of the control server without a connection to a fake IP", n)
	}
}

// The connections are checked after every change, also when the device has not
// slept.
func TestSystemChangedWakesCheck(t *testing.T) {
	for _, slept := range []bool{false, true} {
		n, err := New(Config{Name: "home", Hostname: "mac"}, Options{StateDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		n.SystemChanged(slept)
		select {
		case <-n.staleControl:
		default:
			t.Errorf("SystemChanged(%v) does not wake the check", slept)
		}
	}
}

// However often SystemChanged is called, one lookup runs at a time and one
// more follows. Close waits for neither an answer nor a timeout.
func TestSystemChangedLookups(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	p := newProxied(t, c, controlFake)
	p.n.start(t)
	p.n.waitState(t, network.Connected)
	p.follows(t, c, "one.example")

	before := p.looked()
	answer := p.hold()
	p.n.SystemChanged(false)
	waitFor(t, "the control server is looked up", func() bool { return p.looked() == before+1 })
	for range 1000 {
		p.n.SystemChanged(false)
	}
	time.Sleep(50 * time.Millisecond) // for what must not happen
	if n := p.looked() - before; n != 1 {
		t.Errorf("%d lookups at the same time", n)
	}
	answer()
	waitFor(t, "the control server is looked up again", func() bool { return p.looked() == before+2 })
	time.Sleep(50 * time.Millisecond) // for what must not happen
	if n := p.looked() - before; n != 2 {
		t.Errorf("%d lookups for 1001 calls, want 2", n)
	}

	defer p.hold()()
	p.n.SystemChanged(false)
	waitFor(t, "the control server is looked up", func() bool { return p.looked() == before+3 })
	start := time.Now()
	p.n.Close()
	if took := time.Since(start); took > 2*time.Second { // less than a lookup may take
		t.Errorf("Close took %v during a lookup", took)
	}
	p.n.SystemChanged(false)
	time.Sleep(50 * time.Millisecond) // for what must not happen
	if n := p.looked() - before; n != 3 {
		t.Errorf("%d lookups after Close", n-3)
	}
}

// The tailnet's admin can choose a fake IP as a DNS server. A query to it over
// TCP must not follow the system's routes: they lead to the proxy, or to
// another network.
func TestDNSServerFakeIP(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "") // fails the test for dials that are not to loopback
	n.start(t)
	n.waitState(t, network.Connected)
	// tsnet asks over UDP and TCP at the same time. UDP does not go through
	// the dialer, and nothing can be sent to port 0.
	c.SetDNS(tailscaletest.DNS{MagicDNS: true, Split: map[string][]string{"corp.example": {"198.18.0.53:0"}}})
	n.wait(t, "the DNS domain", func(st network.Status) bool {
		return strings.Contains(strings.Join(st.DNSDomains, " "), "corp.example")
	}, nil)

	start := time.Now()
	b, err := n.QueryDNS(testCtx(t), dnsQuery(t, 1, "db.corp.example.", dnsmessage.TypeA))
	if err == nil {
		var msg dnsmessage.Message
		if err := msg.Unpack(b); err != nil || msg.RCode != dnsmessage.RCodeServerFailure {
			t.Errorf("answer %v, %v; want a server failure", msg.GoString(), err)
		}
	}
	t.Logf("answered after %v", time.Since(start))
	if !strings.Contains(n.logs.String(), "not connecting to a fake IP") {
		t.Error("the query did not get to the dialer")
	}
}

// Without a dialer from the test, tsnet connects as it does by itself, also
// before its Start has returned.
func TestDialBoundDuringStart(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	requests := make(chan struct{}, 1)
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case requests <- struct{}{}:
		default:
		}
		c.Server.ServeHTTP(w, r)
	}))
	t.Cleanup(front.Close)

	dir := filepath.Join(t.TempDir(), "state")
	start := func(onLog func(msg string)) *testNetwork {
		n, err := New(Config{Name: "home", ControlURL: front.URL, Hostname: "mac"}, Options{
			StateDir: dir,
			Logger:   slog.New(logHook{slog.DiscardHandler, onLog}),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { n.Close() })
		tn := &testNetwork{Network: n}
		tn.start(t)
		return tn
	}
	n := start(func(string) {})
	n.waitState(t, network.Connected)
	n.Close()
	select {
	case <-requests:
	default:
	}

	// A device that has logged in connects at once. tsnet logs this message
	// during Start, after that began, if it is told to log in anyway.
	t.Setenv("TSNET_FORCE_LOGIN", "1")
	early := false
	n = start(func(msg string) {
		if strings.Contains(msg, "running StartLoginInteractive") {
			select {
			case <-requests:
				early = true
			case <-time.After(10 * time.Second):
			}
		}
	})
	if !early {
		t.Error("tsnet did not connect before Start returned")
	}
	n.waitState(t, network.Connected)

	if _, err := dialBound(new(tsnet.Server).Sys)(t.Context(), "tcp", "127.0.0.1:1"); err == nil {
		t.Error("dialed without a network monitor")
	}
}

type logHook struct {
	slog.Handler
	f func(msg string)
}

func (h logHook) Enabled(context.Context, slog.Level) bool { return true }

func (h logHook) Handle(_ context.Context, r slog.Record) error {
	h.f(r.Message)
	return nil
}

func (h logHook) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h logHook) WithGroup(string) slog.Handler      { return h }
