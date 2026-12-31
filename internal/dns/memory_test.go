package dns

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// TestStale asks something, changes the networks and checks whether the
// system's cache may be wrong.
func TestStale(t *testing.T) {
	ask := func(names ...string) []string { return names }
	for _, tt := range []struct {
		name    string
		answers []string     // of corp's resolver
		before  func(*world) // changes the first table
		ask     []string     // "<name> <type>"
		change  func(*world) // changes the second table
		want    bool
	}{
		// <host>.<network>
		{name: "nothing changed", ask: ask("db.corp A", "db.home A", "nobody.home A", "db.home AAAA")},
		{
			name:   "nothing asked",
			change: func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
		},
		{
			name:   "a host has another address",
			ask:    ask("db.corp A"),
			change: func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
			want:   true,
		},
		{
			name:   "nobody asked for the address",
			ask:    ask("db.corp AAAA", "db.corp TXT"),
			change: func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
		},
		// Short names
		{
			name: "nothing changed for short names",
			ask:  ask("db.polynet.internal A", "nobody.polynet.internal A", "nas.polynet.internal AAAA", "polynet.internal A"),
		},
		{
			name:   "a short name leads to another network",
			ask:    ask("db.polynet.internal A"),
			change: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[1:] },
			want:   true,
		},
		{
			name:   "a short name got a host",
			before: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[:1] },
			ask:    ask("nas.polynet.internal A"),
			want:   true,
		},
		{
			name:   "a short name is kept for a network that was disconnected",
			ask:    ask("db.polynet.internal A"),
			change: func(w *world) { disconnect(&w.home, network.Connecting); w.home.RememberedHosts = []string{"db"} },
			want:   true,
		},
		{
			name:   "a network with the host of a short name was connected",
			before: func(w *world) { disconnect(&w.home, network.Connecting); w.home.RememberedHosts = []string{"db"} },
			ask:    ask("db.polynet.internal A"),
			want:   true,
		},
		{
			name:   "a short name leads to another network, and only IPv6 was asked for",
			ask:    ask("db.polynet.internal AAAA"),
			change: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[1:] },
			want:   true,
		},
		{
			name:   "another short name leads to another network",
			ask:    ask("nas.polynet.internal A", "two.polynet.internal A"),
			change: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[1:] },
		},
		{
			name:   "another host has another address",
			ask:    ask("db.home A", "two.corp A"),
			change: func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
		},
		{
			name:   "a host has one address less",
			ask:    ask("two.corp A"),
			change: func(w *world) { w.corpRanges = slices.Delete(w.corpRanges, 3, 4) },
			want:   true,
		},
		{
			name:   "a host has one address more",
			ask:    ask("two.corp A"),
			change: func(w *world) { w.corp.Status.Peers[6].Addrs = addrs("100.64.0.6", "100.64.0.7", "100.64.0.1") },
		},
		{
			name:   "a host has gone",
			ask:    ask("db.home A"),
			change: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[1:] },
			want:   true,
		},
		{
			name:   "a missing host has gone",
			ask:    ask("nobody.home A"),
			change: func(w *world) { w.home.Status.Peers = nil },
		},
		{
			name:   "a network was disconnected",
			ask:    ask("db.home A"),
			change: func(w *world) { w.home.Status.State = network.Connecting },
			want:   true,
		},
		{
			name:   "a network was disconnected, but keeps its hosts",
			ask:    ask("db.home A", "laptop.home A", "nobody.home A"),
			change: func(w *world) { w.home.Status.State, w.home.KeepHosts = network.Connecting, true },
		},
		{
			name:   "a network that kept its hosts was connected",
			before: func(w *world) { w.home.Status.State, w.home.KeepHosts = network.Connecting, true },
			ask:    ask("db.home A", "laptop.home A", "nobody.home A"),
		},
		{
			name:   "a network that kept its hosts has other ones",
			before: func(w *world) { w.home.Status.State, w.home.KeepHosts = network.Connecting, true },
			ask:    ask("db.home A"),
			change: func(w *world) {
				w.home.Status.State, w.home.KeepHosts = network.Connecting, true
				w.home.Status.Peers = w.home.Status.Peers[1:]
			},
			want: true,
		},
		{
			name:   "a network does not keep its hosts any longer",
			before: func(w *world) { w.home.Status.State, w.home.KeepHosts = network.Connecting, true },
			ask:    ask("db.home A"),
			change: func(w *world) { w.home.Status.State = network.Connecting },
			want:   true,
		},
		{
			name:   "a network was connected",
			before: func(w *world) { w.home.Status.State = network.Connecting },
			ask:    ask("db.home AAAA"),
			want:   true,
		},
		{
			name:   "a network was connected, but the host is missing",
			before: func(w *world) { w.home.Status.State = network.Connecting },
			ask:    ask("nobody.home A", "home A", "lb._dns-sd._udp.home PTR"),
		},
		{
			name:   "a missing host appeared",
			before: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[:1] },
			ask:    ask("nas.home A"),
			want:   true,
		},
		{
			name:   "another host appeared",
			before: func(w *world) { w.home.Status.Peers = w.home.Status.Peers[:1] },
			ask:    ask("nobody.home A", "db.home A"),
		},
		{
			name: "a host's other address may be used now",
			before: func(w *world) {
				w.corp.Status.Peers[6].Addrs = addrs("100.64.0.6", "100.64.0.5")
			},
			ask: ask("two.corp A"),
			change: func(w *world) {
				w.corp.Status.Peers[6].Addrs = addrs("100.64.0.6", "100.64.0.5")
				w.corpRanges[1].Local = prefix("198.19.1.5/32")
			},
		},
		{
			name:   "this device has another address in the network",
			ask:    ask("laptop.home A"),
			change: func(w *world) { w.home.Status.Self.Addrs = addrs("100.64.0.99") },
		},
		{
			name:   "there is still no room for a host",
			ask:    ask("full.corp A"),
			change: func(w *world) { w.corp.Status.Peers = w.corp.Status.Peers[:len(w.corp.Status.Peers)-1] },
		},
		{
			name:   "there is room for a host now",
			ask:    ask("full.corp A"),
			change: func(w *world) { w.corpRanges[1].Local = prefix("198.19.1.5/32") },
			want:   true,
		},

		// Names that a network's resolver answers.
		{
			name:    "nothing changed for a resolver's name",
			answers: []string{"x.corp.example.com 5 A 100.64.0.1"},
			ask:     ask("x.corp.example.com A", "x.corp.example.com AAAA", "x.corp.example.com TXT"),
		},
		{
			name:    "a resolver's address stands for another device",
			answers: []string{"x.corp.example.com 5 A 100.64.0.1"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
			want:    true,
		},
		{
			name:    "a resolver's address in an alias",
			answers: []string{"x.corp.example.com 5 CNAME cdn.example.org", "cdn.example.org 5 A 100.64.0.1"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
			want:    true,
		},
		{
			name:    "a resolver's address belongs to the network now",
			answers: []string{"x.corp.example.com 5 A 172.16.0.1"},
			ask:     ask("x.corp.example.com A"),
			change: func(w *world) {
				w.corpRanges = append(w.corpRanges, router.Range{Remote: prefix("172.16.0.0/24"), Local: prefix("198.19.62.0/24")})
			},
			want: true,
		},
		{
			name:    "a resolver's address belongs to another network now",
			answers: []string{"x.corp.example.com 5 A 172.16.0.1"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.homeRanges = append(w.homeRanges, same("172.16.0.0/24")) },
			want:    true,
		},
		{
			name:    "a resolver's address may be used now",
			answers: []string{"x.corp.example.com 5 A 100.64.0.5", "x.corp.example.com 5 A 203.0.113.5"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.corpRanges[1].Local = prefix("198.19.1.5/32") },
			want:    true,
		},
		{
			name:    "another network answers now",
			answers: []string{"x.corp.example.com 5 A 203.0.113.5"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.home.Status.DNSDomains = []string{"corp.example.com"} },
			want:    true,
		},
		{
			name:    "a resolver is not asked any more",
			answers: []string{"x.corp.example.com 5 A 203.0.113.5"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.corp.Status.State = network.Connecting },
			want:    true,
		},
		{
			name:   "no answer, and nothing changed",
			ask:    ask("x.corp.example.com A", "x.corp-net.ts.net A"),
			change: func(w *world) { w.home.Status.Peers = nil },
		},
		{
			name:   "no answer, and disconnected",
			ask:    ask("x.corp.example.com A"),
			change: func(w *world) { w.corp.Status.State = network.Connecting },
			want:   true,
		},
		{
			name:    "no record of this type, and a new peer",
			answers: []string{"x.corp.example.com 5 TXT x"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { w.corp.Status.Peers = w.corp.Status.Peers[1:] },
			want:    true,
		},

		// Names in domains that are held for a network.
		{
			name:    "a network was disconnected and keeps its domains",
			answers: []string{"x.corp.example.com 5 A 203.0.113.5"},
			ask:     ask("x.corp.example.com A"),
			change:  func(w *world) { disconnect(&w.corp, network.Connecting) },
			want:    true,
		},
		{
			name:    "a network was disconnected and keeps its domains and hosts",
			answers: []string{"x.corp.example.com 5 A 203.0.113.5"},
			ask:     ask("x.corp.example.com A"),
			change: func(w *world) {
				w.corp.Status.State, w.corp.KeepHosts, w.corp.Remembered = network.Connecting, true, w.corp.Status.DNSDomains
			},
			want: true,
		},
		{
			name:    "only the domains of a network are held now",
			answers: []string{"x.corp.example.com 5 TXT x"},
			ask:     ask("x.corp.example.com TXT"),
			change:  func(w *world) { w.corp.Status.State, w.corp.Remembered = network.Connecting, w.corp.Status.DNSDomains },
			want:    true,
		},
		{
			name:   "no answer, and only the domains are held now",
			ask:    ask("x.corp.example.com A"),
			change: func(w *world) { w.corp.Status.State, w.corp.Remembered = network.Connecting, w.corp.Status.DNSDomains },
			want:   true,
		},
		{
			name:   "a network that kept its domains was connected",
			before: func(w *world) { disconnect(&w.home, network.Connecting) },
			ask:    ask("www.home.example.com A"),
			want:   true,
		},
		{
			name:   "a network that keeps its domains is still not connected",
			before: func(w *world) { disconnect(&w.home, network.Connecting) },
			ask:    ask("www.home.example.com A", "db.home A"),
			change: func(w *world) {
				disconnect(&w.home, network.NeedsLogin)
				w.corp.Status.Peers = w.corp.Status.Peers[1:]
			},
		},
		{
			name:   "a network that kept its domains was logged out",
			before: func(w *world) { disconnect(&w.home, network.Connecting) },
			ask:    ask("www.home.example.com A"),
			change: func(w *world) { w.home.Status = network.Status{State: network.NeedsLogin} },
			want:   true,
		},
		{
			name:   "nobody has the domain any more",
			before: func(w *world) { disconnect(&w.home, network.Connecting) },
			ask:    ask("www.home.example.com A"),
			change: func(w *world) { w.home.Status.DNSDomains, w.corp.Status.DNSDomains = nil, nil },
			want:   true,
		},

		{
			name:   "questions that no resolver gets",
			ask:    ask("x.corp.example.com AAAA", "lb._dns-sd._udp.corp.example.com PTR", "example.org A"),
			change: func(w *world) { w.corp.Status.Peers = w.corp.Status.Peers[1:] },
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			if tt.answers != nil {
				w.corp.Resolver = respondRecords(tt.answers...)
			}
			first, second := w.clone(), w.clone()
			if tt.before != nil {
				tt.before(first)
			}
			if tt.change != nil {
				tt.change(second)
			}
			s := NewServer(quiet)
			if s.SetTable(first.table()) {
				t.Error("stale before the first question")
			}
			for _, q := range tt.ask {
				var name, typ string
				fmt.Sscan(q, &name, &typ)
				exchange(t, s, name, typ)
			}
			if got := s.SetTable(second.table()); got != tt.want {
				t.Errorf("stale = %v, want %v", got, tt.want)
			}
			// What was reported is forgotten, so going back is no change.
			if s.SetTable(second.table()) || tt.want && s.SetTable(first.table()) {
				t.Error("stale again")
			}
		})
	}
}

// TestResolverChanges changes the networks after corp's resolver was asked, or
// while it thinks. Then the system must forget the answer, or the resolver
// must be asked again.
func TestResolverChanges(t *testing.T) {
	const name = "x.corp.example.com"
	for _, tt := range []struct {
		name    string
		change  func(*world)
		found   bool // whether that matters for an answer with records
		missing bool // and for one without
	}{
		{"a peer has another name", func(w *world) { w.corp.Status.Peers[2].Name = "new" }, true, true},
		{"a peer has another address", func(w *world) { w.corp.Status.Peers[2].Addrs = addrs("100.64.0.77") }, true, true},
		{"a peer was replaced", func(w *world) { w.corp.Status.Peers[2].ID = "8" }, true, true},
		{"a peer has gone", func(w *world) { w.corp.Status.Peers = w.corp.Status.Peers[1:] }, true, true},
		{"this device has another name", func(w *world) { w.corp.Status.Self.Name = "new" }, true, true},
		{"this device has another address", func(w *world) { w.corp.Status.Self.Addrs = addrs("100.64.0.77") }, true, true},
		{"other domains", func(w *world) { w.corp.Status.DNSDomains = []string{"corp.example.com"} }, true, true},
		{"something else has a name", func(w *world) { w.corp.Status.DNSVersion = "2" }, true, true},
		{"a peer is online now", func(w *world) { w.corp.Status.Peers[2].Online = true }, false, true},
		{"a peer has another subnet", func(w *world) { w.corp.Status.Peers[2].Routes = prefixes("10.9.0.0/16") }, false, true},
		{"another path to a peer", func(w *world) { w.corp.Status.Peers[2].Path = network.PathDirect }, false, false},
		{"another network changed", func(w *world) { w.home.Status.Peers, w.home.Status.DNSVersion = nil, "2" }, false, false},
	} {
		for _, q := range []struct {
			typ, answer string
			found       bool
		}{
			{"A", name + " 5 A 203.0.113.5", true},
			{"TXT", name + " 5 TXT x", true},
			{"A", name + " 5 TXT x", false},
			{"TXT", "", false},
		} {
			t.Run(tt.name+"/"+q.typ+" "+q.answer, func(t *testing.T) {
				want := tt.missing
				if q.found {
					want = tt.found
				}
				w := newWorld()
				reply := failing()
				if q.answer != "" {
					reply = respondRecords(q.answer)
				}
				w.corp.Resolver = reply
				changed := w.clone()
				tt.change(changed)

				s := w.server()
				exchange(t, s, name, q.typ)
				if got := s.SetTable(changed.table()); got != want {
					t.Errorf("after the answer: stale = %v, want %v", got, want)
				}
				if s.SetTable(changed.table()) {
					t.Error("stale again")
				}

				s = NewServer(quiet)
				corp := &resolver{}
				corp.f = func(ctx context.Context, query []byte) ([]byte, error) {
					if corp.calls.Load() == 1 {
						s.SetTable(changed.table())
					}
					return reply.f(ctx, query)
				}
				w.corp.Resolver, changed.corp.Resolver = corp, corp
				s.SetTable(w.table())
				exchange(t, s, name, q.typ)
				if again := corp.calls.Load() == 2; again != want {
					t.Errorf("before the answer: asked %d times", corp.calls.Load())
				}
			})
		}
	}
}

// TestNewAnswers has names that lead somewhere else after a change in the
// network, although the old address still stands for the same device.
func TestNewAnswers(t *testing.T) {
	const db, wiki = "db.corp-net.ts.net", "wiki.corp-net.ts.net"
	record := func(version string) func(*world) {
		return func(w *world) { w.corp.Status.DNSVersion = version }
	}
	for _, tt := range []struct {
		name          string
		ask           string
		before, after func(*world)
		old, new      string // the address in the network, "" if there is no such name
		wantOld, want []string
	}{
		{
			name:   "a name went to another device",
			ask:    db,
			before: func(*world) {},
			after: func(w *world) {
				w.corp.Status.Peers[0].Name, w.corp.Status.Peers[1].Name = "old", "old-1"
				w.corp.Status.Peers[6].Name = "db"
			},
			old: "100.64.0.1", wantOld: []string{"198.19.1.0"},
			new: "100.64.0.7", want: []string{"198.19.1.1"},
		},
		{
			name: "the admin added a record", ask: wiki,
			before: record("1"), after: record("2"),
			new: "203.0.113.10", want: []string{"203.0.113.10"},
		},
		{
			name: "the admin changed a record", ask: wiki,
			before: record("2"), after: record("3"),
			old: "203.0.113.10", wantOld: []string{"203.0.113.10"},
			new: "203.0.113.11", want: []string{"203.0.113.11"},
		},
		{
			name: "the admin removed a record", ask: wiki,
			before: record("3"), after: record("4"),
			old: "203.0.113.11", wantOld: []string{"203.0.113.11"},
		},
	} {
		for _, waiting := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/waiting=%v", tt.name, waiting), func(t *testing.T) {
				first := newWorld()
				s := NewServer(quiet)
				addr := tt.old // what the resolver says
				corp := respondWith(func(m *dnsmessage.Message) {
					if addr == "" {
						m.RCode = dnsmessage.RCodeNameError
						return
					}
					m.Answers = records(tt.ask + " 5 A " + addr)
				})
				first.corp.Resolver = corp
				second := first.clone()
				tt.before(first)
				tt.after(second)
				s.SetTable(first.table())

				if waiting {
					// The resolver has its answer, but it arrives after the change.
					respond := corp.f
					corp.f = func(ctx context.Context, query []byte) ([]byte, error) {
						reply, err := respond(ctx, query)
						if corp.calls.Load() == 1 {
							addr = tt.new
							s.SetTable(second.table())
						}
						return reply, err
					}
				} else {
					if got := addresses(exchange(t, s, tt.ask, "A")); !slices.Equal(got, tt.wantOld) {
						t.Errorf("before: %q, want %q", got, tt.wantOld)
					}
					addr = tt.new
					if !s.SetTable(second.table()) {
						t.Error("not stale")
					}
				}
				if got := addresses(exchange(t, s, tt.ask, "A")); !slices.Equal(got, tt.want) {
					t.Errorf("after: %q, want %q", got, tt.want)
				}
				if n := corp.calls.Load(); n != 2 {
					t.Errorf("asked %d times", n)
				}
				if s.SetTable(second.table()) {
					t.Error("stale without a change")
				}
			})
		}
	}
}

// TestNetworkKeepsChanging has a network that changes whenever its resolver
// is asked.
func TestNetworkKeepsChanging(t *testing.T) {
	const name = "x.corp.example.com"
	for _, tt := range []struct {
		name    string
		changes int32
		takes   time.Duration // each reply
		rcode   dnsmessage.RCode
		calls   int32
		after   time.Duration
	}{
		{name: "often", changes: 4, calls: 5},
		{name: "too often", changes: 1000, rcode: dnsmessage.RCodeServerFailure, calls: 5},
		{name: "slowly", changes: 2, takes: time.Second, calls: 3, after: 3 * time.Second},
		{name: "for too long", changes: 2, takes: 2 * time.Second, rcode: dnsmessage.RCodeServerFailure, calls: 3, after: 5 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld()
				s := NewServer(quiet)
				reply := respondRecords(name + " 5 A 203.0.113.5")
				corp := &resolver{}
				w.corp.Resolver = corp
				corp.f = func(ctx context.Context, query []byte) ([]byte, error) {
					select {
					case <-time.After(tt.takes):
					case <-ctx.Done():
						return nil, ctx.Err()
					}
					if n := corp.calls.Load(); n <= tt.changes {
						w.corp.Status.DNSVersion = fmt.Sprint(n)
						s.SetTable(w.table())
					}
					return reply.f(ctx, query)
				}
				s.SetTable(w.table())
				start := time.Now()
				m := exchange(t, s, name, "A")
				if d := time.Since(start); m.RCode != tt.rcode || d != tt.after {
					t.Errorf("%v after %v, want %v after %v", m.RCode, d, tt.rcode, tt.after)
				}
				if n := corp.calls.Load(); n != tt.calls {
					t.Errorf("asked %d times, want %d", n, tt.calls)
				}
				// The system must forget a failure too.
				w.corp.Status.DNSVersion = "last"
				if !s.SetTable(w.table()) {
					t.Error("not stale")
				}
			})
		})
	}
}

// TestStaleExpires checks for how long answers count.
func TestStaleExpires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		moved := w.clone()
		moved.corpRanges[0].Local = prefix("198.19.1.9/32")
		s := NewServer(quiet)
		for _, tt := range []struct {
			after time.Duration
			want  bool
		}{{2 * time.Minute, true}, {2*time.Minute + 1, false}} {
			s.SetTable(w.table())
			exchange(t, s, "db.corp", "A")
			time.Sleep(time.Minute)
			exchange(t, s, "db.home", "A") // does not count for db.corp
			time.Sleep(tt.after - time.Minute)
			if got := s.SetTable(moved.table()); got != tt.want {
				t.Errorf("after %v: stale = %v", tt.after, got)
			}
		}

		// Asking again starts the time again.
		s.SetTable(w.table())
		for range 3 {
			exchange(t, s, "db.corp", "A")
			time.Sleep(time.Minute + time.Second)
		}
		if !s.SetTable(moved.table()) {
			t.Error("a repeated question expired")
		}
	})
}

// TestMemoryLimit asks for more names than fit.
func TestMemoryLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.home.Status.Peers = nil
		s := w.server()
		for i := range maxRemembered + 10 {
			exchange(t, s, fmt.Sprintf("host-%d.home", i), "A")
			if i < maxRemembered {
				exchange(t, s, "host-5.home", "A") // stays
			}
			time.Sleep(time.Millisecond)
		}
		if n := len(s.said["home"].said); n != maxRemembered || s.said["home"].order.Len() != n {
			t.Errorf("%d remembered, want %d", n, maxRemembered)
		}
		// Nobody knows about those that are not remembered.
		if !s.SetTable(w.table()) {
			t.Error("not stale after some were dropped")
		}
		if s.SetTable(w.table()) {
			t.Error("stale again")
		}
		appear := func(i int) bool {
			w := w.clone()
			w.home.Status.Peers = []network.Peer{{ID: "1", Name: fmt.Sprintf("host-%d", i), Addrs: addrs("100.64.0.1")}}
			return s.SetTable(w.table())
		}
		for i, want := range map[int]bool{0: false, 5: true, 10: false, 11: true, maxRemembered + 9: true} {
			if got := appear(i); got != want {
				t.Errorf("host-%d appears: stale = %v, want %v", i, got, want)
			}
		}
	})
}

// TestMemoryOfOthers has corp use up its own memory. What was said about home
// must stay.
func TestMemoryOfOthers(t *testing.T) {
	names := func(n int) func(*testing.T, *Server) {
		return func(t *testing.T, s *Server) {
			for i := range n {
				exchange(t, s, fmt.Sprintf("x%d.corp.example.com", i), "TXT")
			}
		}
	}
	for _, tt := range []struct {
		name  string
		ask   func(*testing.T, *Server)
		wait  time.Duration
		stale bool // without any change
	}{
		{"no more names than fit", names(maxRemembered), 0, false},
		{"one name too many", names(maxRemembered + 1), 0, true},
		{"many names", names(2 * maxRemembered), 0, true},
		{"many names, just before they expire", names(2 * maxRemembered), rememberFor, true},
		{"many names, but they have expired", names(2 * maxRemembered), rememberFor + 1, false},
		{"one answer with many addresses", func(t *testing.T, s *Server) { exchange(t, s, "x.corp.example.com", "A") }, 0, false},
		{"many answers with many addresses", func(t *testing.T, s *Server) {
			for i := range maxRemembered/maxAddrs + 1 {
				exchange(t, s, fmt.Sprintf("x%d.corp.example.com", i), "A")
			}
		}, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld()
				w.corp.Resolver = respondWith(func(m *dnsmessage.Message) {
					if m.Questions[0].Type != dnsmessage.TypeA {
						return
					}
					for i := range 4000 {
						r := record(fmt.Sprintf("x 5 A 203.0.%d.%d", i/256, i%256))
						r.Header.Name = m.Questions[0].Name
						m.Answers = append(m.Answers, r)
					}
				})
				s := w.server()
				tt.ask(t, s)
				time.Sleep(tt.wait)
				exchange(t, s, "db.home", "A")
				if n := len(s.said["corp"].said); n > maxRemembered {
					t.Errorf("%d remembered of corp", n)
				}
				if got := s.SetTable(w.table()); got != tt.stale {
					t.Errorf("stale = %v, want %v", got, tt.stale)
				}
				if s.SetTable(w.table()) {
					t.Error("stale again")
				}
				w.home.Status.Peers = nil
				if !s.SetTable(w.table()) {
					t.Error("db.home was forgotten")
				}
			})
		})
	}
}

// TestTableChangesDuringQuestion replaces the table while a resolver
// thinks. SetTable cannot know about the answer, so it must be right for
// the new table.
func TestTableChangesDuringQuestion(t *testing.T) {
	const name = "x.corp.example.com"
	for _, tt := range []struct {
		name    string
		answers []string
		change  func(*world)
		want    []string
		rcode   dnsmessage.RCode
		calls   int32 // of corp's resolver
		back    bool  // whether the answer is stale if the first table comes back
	}{
		{
			name:    "an address stands for another device",
			answers: []string{name + " 5 A 100.64.0.1"},
			change:  func(w *world) { w.corpRanges[0].Local = prefix("198.19.1.9/32") },
			want:    []string{"198.19.1.9"},
			calls:   1,
			back:    true,
		},
		{
			name:    "peers changed",
			answers: []string{name + " 5 A 100.64.0.1"},
			change:  func(w *world) { w.corp.Status.Peers = w.corp.Status.Peers[1:] },
			want:    []string{"198.19.1.0"},
			calls:   2,
			back:    true,
		},
		{
			name:   "no answer, but peers changed",
			change: func(w *world) { w.corp.Status.Peers = w.corp.Status.Peers[1:] },
			calls:  2,
			back:   true,
		},
		{
			name:   "no answer, and another network changed",
			change: func(w *world) { w.home.Status.Peers = nil },
			calls:  1,
		},
		{
			name:    "another network answers now",
			answers: []string{name + " 5 A 100.64.0.1"},
			change: func(w *world) {
				w.home.Status.DNSDomains = []string{"corp.example.com"}
				w.home.Resolver = respondRecords(name + " 5 A 203.0.113.5")
			},
			want:  []string{"203.0.113.5"},
			calls: 1,
			back:  true,
		},
		{
			name:    "the network was disconnected",
			answers: []string{name + " 5 A 100.64.0.1"},
			change:  func(w *world) { disconnect(&w.corp, network.Connecting) },
			rcode:   dnsmessage.RCodeServerFailure,
			calls:   1,
			back:    true,
		},
		{
			name:    "the name is held for another network now",
			answers: []string{name + " 5 A 100.64.0.1"},
			change: func(w *world) {
				w.home.Status.DNSDomains = []string{"corp.example.com"}
				disconnect(&w.home, network.NeedsLogin)
			},
			rcode: dnsmessage.RCodeServerFailure,
			calls: 1,
			back:  true,
		},
		{
			name:    "nobody answers now",
			answers: []string{name + " 5 A 100.64.0.1"},
			change:  func(w *world) { w.home.Status.DNSDomains, w.corp.Status.DNSDomains = nil, nil },
			rcode:   dnsmessage.RCodeRefused,
			calls:   1,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			s := NewServer(quiet)
			changed := w.clone()
			tt.change(changed)
			corp := &resolver{}
			corp.f = func(ctx context.Context, query []byte) ([]byte, error) {
				if corp.calls.Load() == 1 && s.SetTable(changed.table()) {
					t.Error("stale before any answer")
				}
				return respondRecords(tt.answers...).f(ctx, query)
			}
			w.corp.Resolver, changed.corp.Resolver = corp, corp
			s.SetTable(w.table())
			m := exchange(t, s, name, "A")
			if got := addresses(m); !slices.Equal(got, tt.want) || m.RCode != tt.rcode {
				t.Errorf("%v %q, want %v %q", m.RCode, got, tt.rcode, tt.want)
			}
			if n := corp.calls.Load(); n != tt.calls {
				t.Errorf("asked %d times, want %d", n, tt.calls)
			}
			if s.SetTable(changed.table()) {
				t.Error("the answer was not from the current table")
			}
			if got := s.SetTable(w.table()); got != tt.back {
				t.Errorf("back to the first table: stale = %v", got)
			}
		})
	}
}

// TestTableChangesDuringAnswer replaces the table at any moment. Either
// SetTable knows about the answer, or it is right for the new table.
func TestTableChangesDuringAnswer(t *testing.T) {
	t.Run("host", func(t *testing.T) {
		w := newWorld()
		moved := w.clone()
		moved.corpRanges[0].Local = prefix("198.19.1.9/32")
		before, after := w.table(), moved.table()
		s := NewServer(quiet)
		for range 5000 {
			got, stale := changeDuringAnswer(t, s, "db.corp", before, after, func() {})
			if old := got == "198.19.1.0"; old != stale || !old && got != "198.19.1.9" {
				t.Fatalf("%v, but stale = %v", got, stale)
			}
		}
	})
	t.Run("resolver", func(t *testing.T) {
		const name = "x.corp.example.com"
		w := newWorld()
		var changed atomic.Bool
		old, new := respondRecords(name+" 5 A 203.0.113.5"), respondRecords(name+" 5 A 203.0.113.6")
		w.corp.Resolver = &resolver{f: func(ctx context.Context, query []byte) ([]byte, error) {
			if changed.Load() {
				return new.f(ctx, query)
			}
			return old.f(ctx, query)
		}}
		later := w.clone()
		later.corp.Status.DNSVersion = "2"
		before, after := w.table(), later.table()
		s := NewServer(quiet)
		for range 5000 {
			changed.Store(false)
			got, stale := changeDuringAnswer(t, s, name, before, after, func() { changed.Store(true) })
			// The new answer may already have come with the old table.
			if got == "203.0.113.5" && !stale || got != "203.0.113.5" && got != "203.0.113.6" {
				t.Fatalf("%v, but stale = %v", got, stale)
			}
		}
	})
}

// changeDuringAnswer calls change and replaces the table before with after
// while s answers a question for name. It returns the address in the answer,
// and whether SetTable said that the system's cache is stale.
func changeDuringAnswer(t *testing.T, s *Server, name string, before, after *Table, change func()) (addr string, stale bool) {
	s.SetTable(before)
	clear(s.said)
	answered := make(chan answer)
	go func() { answered <- s.answer(t.Context(), 1, question(name, "A"), new(atomic.Int32)) }()
	runtime.Gosched()
	change()
	stale = s.SetTable(after)
	return strings.Join(addresses(dnsmessage.Message{Answers: (<-answered).answers}), " "), stale
}
