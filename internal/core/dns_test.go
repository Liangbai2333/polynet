package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// fakeSockets are the DNS sockets of a fakeTUN, in memory. ask sends queries
// over UDP; nobody uses TCP.
type fakeSockets struct {
	addr             netip.AddrPort
	queries, answers chan []byte
	closed           chan struct{}
	close            func()
}

type fakePacketConn struct {
	net.PacketConn // nil: the server does not use its other methods
	*fakeSockets
}

type fakeListener struct{ *fakeSockets }

func (s fakePacketConn) ReadFrom(buf []byte) (int, net.Addr, error) {
	select {
	case q := <-s.queries:
		return copy(buf, q), net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:50000")), nil
	case <-s.closed:
		return 0, nil, net.ErrClosed
	}
}

func (s fakePacketConn) WriteTo(answer []byte, _ net.Addr) (int, error) {
	select {
	case s.answers <- slices.Clone(answer):
		return len(answer), nil
	case <-s.closed:
		return 0, net.ErrClosed
	}
}

func (s fakePacketConn) LocalAddr() net.Addr {
	return net.UDPAddrFromAddrPort(s.addr)
}

func (s fakePacketConn) Close() error { s.fakeSockets.close(); return nil }

func (s fakeListener) Accept() (net.Conn, error) { <-s.closed; return nil, net.ErrClosed }
func (s fakeListener) Addr() net.Addr            { return nil }
func (s fakeListener) Close() error              { s.fakeSockets.close(); return nil }

func (d *fakeTUN) ListenDNS() (net.PacketConn, net.Listener, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, call{time.Now(), "listen"})
	if d.listenErr != nil {
		return nil, nil, d.listenErr
	}
	s := &fakeSockets{addr: d.dnsAddr, queries: make(chan []byte), answers: make(chan []byte, 1), closed: make(chan struct{})}
	s.close = sync.OnceFunc(func() { close(s.closed) })
	d.sockets = s
	return fakePacketConn{fakeSockets: s}, fakeListener{s}, nil
}

func (d *fakeTUN) SyncDNS(domains []string) ([]string, error) {
	d.mu.Lock()
	d.calls = append(d.calls, call{time.Now(), strings.TrimSpace("sync " + strings.Join(domains, " "))})
	f := d.onSyncDNS
	d.mu.Unlock()
	if f != nil {
		return f(domains)
	}
	return nil, nil
}

func (d *fakeTUN) FlushDNS() error {
	d.mu.Lock()
	d.calls = append(d.calls, call{time.Now(), "flush"})
	f := d.onFlush
	d.mu.Unlock()
	if f != nil {
		return f()
	}
	return nil
}

func (d *fakeTUN) LAN() ([]netip.Prefix, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.lan, d.lanErr
}

func (d *fakeTUN) Changed() <-chan struct{} { return d.signals }

func (d *fakeTUN) PhysicalInterface() int { return 0 }

func (d *fakeTUN) PermitOwn(tcp, udp []netip.AddrPort) error { return nil }

func (d *fakeTUN) DefaultRoute() (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return !d.noRoute, d.routeErr
}

func (d *fakeTUN) Slept() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	slept := d.slept
	d.slept = false
	return slept
}

// signal says that the system changed, as osnet does: without waiting, and
// not twice before core has noticed.
func (d *fakeTUN) signal() {
	select {
	case d.signals <- struct{}{}:
	default:
	}
}

// set changes d's fields while it is in use.
func (d *fakeTUN) set(change func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change()
}

// takeCalls returns the DNS calls since the last takeCalls.
func (d *fakeTUN) takeCalls() []call {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.calls
	d.calls = nil
	return c
}

// checkCalls checks the DNS calls since the last takeCalls, like "5s flush"
// for one five seconds after began.
func (d *fakeTUN) checkCalls(t *testing.T, what string, began time.Time, want ...string) {
	t.Helper()
	synctest.Wait()
	var got []string
	for _, c := range d.takeCalls() {
		got = append(got, fmt.Sprintf("%v %s", c.at.Sub(began), c.what))
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s: DNS calls\n%q\nwant\n%q", what, got, want)
	}
}

// ask asks for the IPv4 addresses of name, as the system would. It returns
// them, "none", the response code if there is an error, or "silence".
func (d *fakeTUN) ask(name string) string {
	d.mu.Lock()
	s := d.sockets
	d.mu.Unlock()
	if s == nil {
		return "silence"
	}
	query := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: 1, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
	}
	raw, err := query.Pack()
	if err != nil {
		panic(err)
	}
	select {
	case s.queries <- raw:
	case <-s.closed:
		return "silence"
	}
	var m dnsmessage.Message
	select {
	case raw = <-s.answers:
	case <-s.closed:
		return "silence"
	}
	if err := m.Unpack(raw); err != nil {
		panic(err)
	}
	if m.RCode != dnsmessage.RCodeSuccess {
		return m.RCode.String()
	}
	var addrs []string
	for _, r := range m.Answers {
		addrs = append(addrs, netip.AddrFrom4(r.Body.(*dnsmessage.AResource).A).String())
	}
	if addrs == nil {
		return "none"
	}
	return strings.Join(addrs, " ")
}

func (d *fakeTUN) checkAnswer(t *testing.T, name, want string) {
	t.Helper()
	if got := d.ask(name); got != want {
		t.Errorf("the answer for %s is %q, want %q", name, got, want)
	}
}

// netsForDNS returns a function that returns the networks that the latest table
// for DNS was made with.
func netsForDNS(t *testing.T) func() []dns.Net {
	var last atomic.Pointer[[]dns.Net]
	f := newTable
	t.Cleanup(func() { newTable = f })
	newTable = func(s *router.Snapshot, nets []dns.Net) *dns.Table {
		last.Store(&nets)
		return f(s, nets)
	}
	return func() []dns.Net { return *last.Load() }
}

// always returns a resolver that answers every query with addr.
func always(addr string) func(context.Context, []byte) ([]byte, error) {
	return func(_ context.Context, query []byte) ([]byte, error) {
		var m dnsmessage.Message
		if err := m.Unpack(query); err != nil {
			return nil, err
		}
		m.Response = true
		m.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: m.Questions[0].Name, Class: dnsmessage.ClassINET, TTL: 5},
			Body:   &dnsmessage.AResource{A: netip.MustParseAddr(addr).As4()},
		}}
		return m.Pack()
	}
}

// named is a connected network's status with one peer called db.
func named(self, db string, domains ...string) network.Status {
	s := joined(self, db)
	s.Peers[0].Name = "db"
	s.DNSDomains = domains
	return s
}

func dnsFailed(detail string) problem.Problem {
	return problem.Problem{Code: problem.DNSUpdateFailed, Params: map[string]string{"detail": detail}}
}

// dnsConflict is the problem for a domain that another program has.
func dnsConflict(domain, network string) problem.Problem {
	return problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": domain, "network": network}}
}

func (h *harness) checkDomains(want ...string) {
	h.t.Helper()
	if got := h.c.Status().Forwarding.DNSDomains; !slices.Equal(got, want) {
		h.t.Errorf("DNS domains %q, want %q", got, want)
	}
}

// TestNetsForDNS checks that the table for DNS is made with every network in
// the configuration, in its order, and with what Polynet needs to know of each.
func TestNetsForDNS(t *testing.T) {
	nets := netsForDNS(t)
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		tailnet := func(name, url string) string {
			return fmt.Sprintf(`{"name": %q, "tailscale": {"controlUrl": %q}}`, name, url)
		}
		h.newErr["broken"] = errors.New("no such directory")
		h.start(file(et("lab"), tailnet("home", "https://hs.example.com"), tailnet("broken", "https://hs.example.org:8443/x"), ts("corp")))
		h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2"))
		h.net("corp").SetStatus(statusB)
		check := func(want ...string) {
			t.Helper()
			settle()
			var got []string
			for _, n := range nets() {
				got = append(got, fmt.Sprintf("%s: port %s, %v, %d peers, resolver %v, %q", n.Name, n.Port.Name, n.Status.State, len(n.Status.Peers), n.Resolver != nil, n.Hosts))
			}
			if !slices.Equal(got, want) {
				t.Fatalf("networks\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
		check(
			`lab: port lab, connected, 1 peers, resolver false, []`,
			`home: port home, stopped, 0 peers, resolver true, ["hs.example.com"]`,
			`broken: port broken, failed, 0 peers, resolver false, ["hs.example.org"]`,
			`corp: port corp, connected, 1 peers, resolver true, []`,
		)
		if r, ok := nets()[3].Resolver.(sendTailnet); !ok || r.sendNetwork != h.sender("corp") {
			t.Error("corp has another resolver")
		}
		h.reload(file(ts("corp"), tailnet("home", "http://hs.example.net"), et("lab")))
		check(
			`corp: port corp, connected, 1 peers, resolver true, []`,
			`home: port home, stopped, 0 peers, resolver true, ["hs.example.net"]`,
			`lab: port lab, connected, 1 peers, resolver false, []`,
		)
	})
}

// TestOrder checks the order in which a change takes effect: the file, the
// tables for packets, the routes, the table for DNS, the system's DNS
// settings and then its cache.
func TestOrder(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), ts("b")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		h.net("b").SetStatus(named("100.64.0.8", "100.64.0.2"))
		settle()
		a := h.sender("a")
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		time.Sleep(flushInterval)

		// Each step looks at what has taken effect.
		var steps []string
		step := func(what string) {
			dev.inject(t, udp("198.19.0.1", "100.64.0.3"))
			time.Sleep(time.Millisecond)
			packets := "old"
			select {
			case <-a.sent:
				packets = "new"
			default:
			}
			dns := "old"
			if dev.ask("db.a") == "100.64.0.3" {
				dns = "new"
			}
			steps = append(steps, fmt.Sprintf("%s: %s packets, %s DNS", what, packets, dns))
		}
		defer func(f func(string, []byte) error) { writeFile = f }(writeFile)
		write := writeFile
		writeFile = func(path string, data []byte) error {
			step("file")
			return write(path, data)
		}
		dev.set(func() {
			dev.onSync = func([]netip.Prefix) ([]problem.Problem, error) { step("routes"); return nil, nil }
			dev.onSyncDNS = func([]string) ([]string, error) { step("domains"); return nil, nil }
			dev.onFlush = func() error { step("flush"); return nil }
		})
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.3", "a.example.com"))
		time.Sleep(time.Second)
		synctest.Wait()
		dev.set(func() { dev.onSync, dev.onSyncDNS, dev.onFlush = nil, nil, nil })
		want := []string{
			"file: old packets, old DNS",
			"routes: new packets, old DNS",
			"domains: new packets, new DNS",
			"flush: new packets, new DNS",
		}
		if !slices.Equal(steps, want) {
			t.Errorf("steps\n%q\nwant\n%q", steps, want)
		}
	})
}

// TestFlush checks that the system's cache is emptied after an answer
// changed, but at most every five seconds, and never forgotten.
func TestFlush(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		// change gives db another address after someone asked for it.
		last := 0
		change := func() {
			t.Helper()
			dev.ask("db.a")
			last++
			h.net("a").SetStatus(named("100.64.0.9", fmt.Sprintf("100.64.0.%d", 10+last)))
		}
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		settle()
		dev.takeCalls()

		// Nobody asked, so nothing is stale.
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2"))
		settle()
		dev.checkCalls(t, "without a query", time.Now())

		// Several in a row, about one per second.
		began := time.Now()
		for range 4 {
			change()
			time.Sleep(time.Second)
		}
		time.Sleep(8 * time.Second)
		dev.checkCalls(t, "several changes", began, "100ms flush", "5.1s flush")
		dev.checkAnswer(t, "db.a", "100.64.0.14")

		// One change right after a flush, and then nothing else.
		began = time.Now()
		change()
		time.Sleep(200 * time.Millisecond)
		change()
		time.Sleep(10 * time.Second)
		dev.checkCalls(t, "a change after a flush", began, "100ms flush", "5.1s flush")
	})
}

// TestFlushFails checks that a failed flush is tried again at the next check
// and logged once, and that it does not count as a problem: answers expire
// soon anyway.
func TestFlushFails(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		began := time.Now()
		h.start(file(ts("a")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		settle()
		dev.ask("db.a")
		dev.takeCalls()
		dev.set(func() { dev.onFlush = func() error { return errors.New("no such program") } })
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2"))
		time.Sleep(checkInterval*2 + time.Second)
		dev.checkCalls(t, "failing", began, "200ms flush", "30s sync a", "30s flush", "1m0s sync a", "1m0s flush")
		h.checkProblems()
		if n := h.logged("cannot empty the system's DNS cache"); n != 1 {
			t.Errorf("logged %d times, want once", n)
		}
		dev.set(func() { dev.onFlush = nil })
		time.Sleep(2 * checkInterval)
		dev.checkCalls(t, "working again", began, "1m30s sync a", "1m30s flush", "2m0s sync a")
	})
}

// TestListenFails checks that packets are forwarded even if Polynet cannot
// listen for DNS queries, that the system gets no domains then, and that it
// tries again soon, and later at every check.
func TestListenFails(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		began := time.Now()
		busy := errors.New("listen udp 198.19.0.1:53: address already in use")
		dev.set(func() { dev.listenErr = busy })
		h.start(file(ts("a")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		settle()
		dev.checkCalls(t, "failing", began, "100ms listen")
		h.checkProblems(dnsFailed(busy.Error()))
		h.checkDomains()
		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to a", h.sender("a").sent, "100.64.0.9", "100.64.0.1")

		// Changes in between do not try.
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2"))
		time.Sleep(70 * time.Second)
		dev.checkCalls(t, "still failing", began, "2.1s listen", "6.1s listen", "14.1s listen", "30s listen", "1m0s listen")
		h.checkProblems(dnsFailed(busy.Error()))
		if n := h.logged("cannot answer DNS queries"); n != 1 {
			t.Errorf("logged %d times, want once", n)
		}

		dev.set(func() { dev.listenErr = nil })
		time.Sleep(20 * time.Second)
		dev.checkCalls(t, "working again", began, "1m30s listen", "1m30s sync a")
		h.checkProblems()
		h.checkDomains("a")
		dev.checkAnswer(t, "db.a", "100.64.0.2")
	})
}

// TestServeEnds checks what happens if the DNS server stops by itself: the
// system gets its domains back at once, and it soon starts again.
func TestServeEnds(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		time.Sleep(checkInterval + 10*time.Second)
		synctest.Wait()
		h.checkDomains("a")
		dev.takeCalls()
		ch, cancel := h.c.SubscribeStatus()
		defer cancel()

		began := time.Now() // ten seconds after a check
		dev.sockets.close()
		dev.checkCalls(t, "after it ended", began, "0s sync")
		h.checkDomains()
		ps := h.c.Status().Forwarding.Problems
		if len(ps) != 1 || ps[0].Code != problem.DNSUpdateFailed || !strings.Contains(ps[0].Params["detail"], net.ErrClosed.Error()) {
			t.Errorf("problems %v, want why it ended", ps)
		}
		if !pending(ch) {
			t.Error("no signal")
		}
		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to a", h.sender("a").sent, "100.64.0.9", "100.64.0.1")

		// A change does not give the system the domains as long as nobody
		// answers.
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2", "a.example.com"))
		settle()
		dev.checkCalls(t, "a change", began)

		time.Sleep(20 * time.Second)
		dev.checkCalls(t, "soon", began, "2s listen", "2s sync a a.example.com", "20s sync a a.example.com")
		h.checkDomains("a", "a.example.com")
		h.checkProblems()
		dev.checkAnswer(t, "db.a", "100.64.0.2")
	})
}

// TestWithdrawFails checks that if the DNS server stops and the system does
// not give the domains back, that is tried again too.
func TestWithdrawFails(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		time.Sleep(checkInterval + 10*time.Second)
		dev.takeCalls()
		stuck := errors.New("scutil: timed out")
		dev.set(func() {
			dev.listenErr = errors.New("in use")
			dev.onSyncDNS = func([]string) ([]string, error) { return nil, stuck }
		})
		began := time.Now()
		dev.sockets.close()
		synctest.Wait()
		h.checkDomains("a") // it still has them
		time.Sleep(25 * time.Second)
		dev.checkCalls(t, "failing", began, "0s sync", "2s listen", "2s sync", "6s listen", "6s sync", "14s listen", "14s sync", "20s listen", "20s sync")
		h.checkProblems(dnsFailed("in use; scutil: timed out"))
		dev.set(func() { dev.onSyncDNS = nil })
		time.Sleep(2 * checkInterval)
		dev.checkCalls(t, "working again", began, "50s listen", "50s sync", "1m20s listen")
		h.checkDomains()
		h.checkProblems(dnsFailed("in use"))
	})
}

// TestSyncDNS checks when the system is told the domains: after they changed
// or could not be set, and at every check. It checks what an error means.
func TestSyncDNS(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		began := time.Now()
		h.start(file(ts("a"), et("lab"), ts("b")))
		settle()
		// Names of networks that are not connected are here too: they must
		// not be looked up anywhere else.
		dev.checkCalls(t, "starting", began, "100ms listen", "100ms sync a b lab")
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1", "a.example.com"))
		time.Sleep(time.Second)
		dev.checkCalls(t, "a new domain", began, "200ms sync a a.example.com b lab")
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2", "a.example.com"))
		h.net("b").SetStatus(named("100.64.0.9", "100.64.0.3"))
		time.Sleep(time.Second)
		dev.checkCalls(t, "other changes", began)
		h.checkDomains("a", "a.example.com", "b", "lab")

		stuck := errors.Join(errors.New("scutil: timed out"), errors.New("exit status 1"))
		const detail = "scutil: timed out; exit status 1"
		dev.set(func() { dev.onSyncDNS = func([]string) ([]string, error) { return nil, stuck } })
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2"))
		time.Sleep(time.Second)
		dev.checkCalls(t, "failing", began, "2.2s sync a b lab")
		h.checkProblems(dnsFailed(detail))
		h.checkDomains("a", "a.example.com", "b", "lab") // as before
		h.net("b").SetStatus(named("100.64.0.9", "100.64.0.4"))
		time.Sleep(checkInterval)
		dev.checkCalls(t, "still failing", began, "3.2s sync a b lab", "4.2s sync a b lab", "8.2s sync a b lab", "16.2s sync a b lab", "30s sync a b lab")
		h.checkProblems(dnsFailed(detail))
		if n := h.logged("cannot update the system's DNS settings"); n != 1 {
			t.Errorf("logged %d times, want once", n)
		}
		dev.inject(t, udp("198.19.0.1", "100.64.0.4"))
		checkPacket(t, "to b", h.sender("b").sent, "100.64.0.9", "100.64.0.4")

		dev.set(func() { dev.onSyncDNS = nil })
		time.Sleep(checkInterval)
		dev.checkCalls(t, "working again", began, "1m0s sync a b lab")
		h.checkProblems()
		h.checkDomains("a", "b", "lab")
	})
}

// TestDNSConflict checks the domains that another program has, and the order
// of all kinds of problems.
func TestDNSConflict(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), ts("b")))
		taken := func(domains ...string) {
			dev.set(func() { dev.onSyncDNS = func([]string) ([]string, error) { return domains, nil } })
		}
		taken("corp.example.com", "b")
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1", "example.com"))
		h.net("b").SetStatus(named("100.64.0.8", "100.64.0.2", "corp.example.com", "example.com", "example.org"))
		settle()
		between := problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": "example.com", "network": "b", "winner": "a"}}
		below := problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": "corp.example.com", "network": "b", "winner": "a"}}
		h.checkProblems(below, between, dnsConflict("b", "b"))
		h.checkDomains("a", "example.com", "example.org")

		// A domain that no network has any more is no conflict, even if the
		// system could not be told yet.
		taken("example.com", "example.org")
		time.Sleep(checkInterval)
		synctest.Wait()
		h.checkProblems(below, between, dnsConflict("example.com", "a"), dnsConflict("example.org", "b"))
		h.checkDomains("a", "b")
		dev.set(func() { dev.onSyncDNS = func([]string) ([]string, error) { return nil, errors.New("busy") } })
		b := named("100.64.0.8", "100.64.0.1", "example.com")
		b.Peers[0].Routes = prefixes("10.0.0.0/16")
		a := named("100.64.0.9", "100.64.0.1", "example.com")
		a.Peers[0].Routes = prefixes("10.0.0.0/16")
		h.net("a").SetStatus(a)
		h.net("b").SetStatus(b)
		settle()
		h.checkProblems(rangeFull("10.0.0.0/16", "b"), between, dnsConflict("example.com", "a"), dnsFailed("busy"))

		// All kinds.
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
			return []problem.Problem{routeConflict("100.64.0.1/32")}, errors.New("no buffer space")
		})
		h.reload(`{"fakeipRange": "198.18.0.0/18", "networks": [` + ts("a") + "," + ts("b") + `]}`)
		settle()
		h.checkProblems(rangeFull("10.0.0.0/16", "b"), between, routeConflict("100.64.0.1/32"), updateFailed("no buffer space"),
			dnsConflict("example.com", "a"), dnsFailed("busy"), restartRequired)
	})
}

// TestNames checks how names of both kinds are answered, and that Resolve
// says the same.
func TestNames(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		if _, err := h.c.Resolve(t.Context(), "db.home"); err == nil {
			t.Error("Resolve knows a name before the start")
		}
		h.start(file(ts("home"), ts("corp")))
		home := named("100.64.0.9", "100.64.0.1", "home-net.ts.net")
		home.Self.Name = "laptop"
		h.net("home").SetStatus(home)
		corp := named("100.64.0.8", "100.64.0.1", "corp-net.ts.net", "corp.example.com", "broken.example.com")
		corp.Peers[0].Routes = prefixes("10.0.5.0/24")
		h.net("corp").SetStatus(corp)
		h.sender("home").resolve = always("100.64.0.1")
		h.sender("corp").resolve = func(ctx context.Context, query []byte) ([]byte, error) {
			var p dnsmessage.Parser
			if _, err := p.Start(query); err != nil {
				return nil, err
			}
			q, err := p.Question()
			switch {
			case err != nil:
				return nil, err
			case q.Name.String() == "www.corp.example.com.":
				return always("10.0.5.7")(ctx, query)
			case q.Name.String() == "db.corp-net.ts.net.":
				return always("100.64.0.1")(ctx, query)
			case q.Name.String() == "self.corp.example.com.":
				return always("100.64.0.8")(ctx, query)
			case q.Name.String() == "public.corp.example.com.":
				return always("203.0.113.7")(ctx, query)
			}
			return nil, errors.New("it is down")
		}
		settle()

		addr := netip.MustParseAddr
		for _, tt := range []struct {
			name, answer string
			want         []ipc.Destination
		}{
			{"db.home", "100.64.0.1", []ipc.Destination{{Network: "home", Peer: "db", Address: addr("100.64.0.1"), Local: addr("100.64.0.1")}}},
			{"db.corp", "198.19.1.0", []ipc.Destination{{Network: "corp", Peer: "db", Address: addr("100.64.0.1"), Local: addr("198.19.1.0")}}},
			{"laptop.home", "198.19.0.1", []ipc.Destination{{Network: "home", Address: addr("100.64.0.9"), Local: testLocal}}},
			{"db.home-net.ts.net", "100.64.0.1", []ipc.Destination{{Network: "home", Peer: "db", Address: addr("100.64.0.1"), Local: addr("100.64.0.1")}}},
			{"db.corp-net.ts.net", "198.19.1.0", []ipc.Destination{{Network: "corp", Peer: "db", Address: addr("100.64.0.1"), Local: addr("198.19.1.0")}}},
			{"www.corp.example.com", "10.0.5.7", []ipc.Destination{{Network: "corp", Peer: "db", Address: addr("10.0.5.7"), Local: addr("10.0.5.7")}}},
			{"self.corp.example.com", "198.19.0.1", []ipc.Destination{{Network: "corp", Address: addr("100.64.0.8"), Local: testLocal}}},
			{"public.corp.example.com", "203.0.113.7", []ipc.Destination{{Network: "corp", Address: addr("203.0.113.7"), Local: addr("203.0.113.7")}}},
			{"nobody.home", "RCodeNameError", nil},
			{"home", "none", nil},
			{"example.org", "RCodeRefused", nil},
		} {
			dev.checkAnswer(t, tt.name, tt.answer)
			if got, err := h.c.Resolve(t.Context(), tt.name); err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("Resolve(%q) = %v, %v; want %v", tt.name, got, err, tt.want)
			}
		}

		checkError := func(name, network, detail string) {
			t.Helper()
			dev.checkAnswer(t, name, "RCodeServerFailure")
			got, err := h.c.Resolve(t.Context(), name)
			if got != nil || err == nil || !strings.Contains(err.Error(), network) || !strings.Contains(err.Error(), detail) {
				t.Errorf("Resolve(%q) = %v, %v; want an error with %q and %q", name, got, err, network, detail)
			}
		}
		checkError("x.broken.example.com", "corp", "it is down")
		s := h.net("home").Status()
		s.State = network.Connecting
		h.net("home").SetStatus(s)
		time.Sleep(keepHostsFor + time.Second)
		synctest.Wait()
		checkError("db.home", "home", "network_not_connected")
	})
}
