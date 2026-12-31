package dns

import (
	"maps"
	"slices"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// TestShortNames checks which host a name without a dot leads to.
func TestShortNames(t *testing.T) {
	away := func(n *Net, hosts ...string) {
		disconnect(n, network.Connecting)
		n.RememberedHosts = hosts
	}
	const none = dnsmessage.RCodeNameError
	for _, tt := range []struct {
		name   string
		change func(*world)
		ask    string
		typ    string // "" means A
		rcode  dnsmessage.RCode
		want   []string
	}{
		{name: "in both networks", ask: "db", want: []string{"db.polynet.internal 5 A 100.64.0.1"}},
		{name: "only in the later one", ask: "two", want: []string{
			"two.polynet.internal 5 A 100.64.0.6", "two.polynet.internal 5 A 198.19.1.1",
		}},
		{name: "upper case", ask: "Nas", want: []string{"Nas.polynet.internal 5 A 100.64.0.2"}},
		{name: "this device", ask: "laptop-1", want: []string{"laptop-1.polynet.internal 5 A 198.19.0.1"}},
		{name: "IPv6", ask: "two", typ: "AAAA", want: []string{
			"two.polynet.internal 5 AAAA ::ffff:100.64.0.6", "two.polynet.internal 5 AAAA ::ffff:198.19.1.1",
		}},
		{name: "another type", ask: "db", typ: "TXT"},
		{name: "a host that cannot be reached", ask: "full", want: []string{"full.polynet.internal 5 A 198.19.0.2"}},
		{name: "IPv6 for a host that cannot be reached", ask: "full", typ: "AAAA", want: []string{"full.polynet.internal 5 AAAA ::ffff:198.19.0.2"}},
		{name: "IPv6, no such host", ask: "nobody", typ: "AAAA", rcode: none},
		{name: "a host with only an IPv6 address", ask: "six", rcode: none},
		{name: "no such host", ask: "nobody", rcode: none},
		{name: "a name with a dot", ask: "db.home", rcode: none},
		{name: "what macOS asks about each domain", ask: "lb._dns-sd._udp", typ: "PTR", rcode: none},
		{
			name: "a host without an address in the first network",
			change: func(w *world) {
				w.home.Status.Peers = append(w.home.Status.Peers, network.Peer{ID: "3", Name: "two"})
			},
			ask: "two", want: []string{"two.polynet.internal 5 A 100.64.0.6", "two.polynet.internal 5 A 198.19.1.1"},
		},
		{
			name: "names that programs look up by themselves",
			change: func(w *world) {
				w.home.Status.Peers[0].Name, w.corp.Status.Peers[0].Name = "WPAD", "wpad"
			},
			ask: "wpad", rcode: none,
		},
		{
			// Windows asks for it by itself, over and over.
			name: "IPv6 for wpad", change: func(w *world) { w.corp.Status.Peers[0].Name = "wpad" },
			ask: "wpad", typ: "AAAA", rcode: none,
		},
		{name: "wpad in a network that is away", change: func(w *world) { away(&w.home, "wpad") }, ask: "wpad", rcode: none},
		{name: "munki", change: func(w *world) { w.corp.Status.Peers[0].Name = "munki" }, ask: "munki", rcode: none},
		{name: "localhost", change: func(w *world) { w.home.Status.Peers[0].Name = "localhost" }, ask: "localhost", rcode: none},
		{
			name:   "the server of a network",
			change: func(w *world) { w.corp.Hosts = []string{"DB"} }, // http://DB:8080
			ask:    "db", rcode: none,
		},

		{name: "the first network is away", change: func(w *world) { away(&w.home, "db", "nas") }, ask: "db", want: []string{"db.polynet.internal 5 A 198.19.0.2"}},
		{
			name: "IPv6, the first network is away", change: func(w *world) { away(&w.home, "db", "nas") },
			ask: "db", typ: "AAAA", want: []string{"db.polynet.internal 5 AAAA ::ffff:198.19.0.2"},
		},
		{
			name: "the first network is away and never had it", change: func(w *world) { away(&w.home, "nas") },
			ask: "db", want: []string{"db.polynet.internal 5 A 198.19.1.0"},
		},
		{name: "a later network is away", change: func(w *world) { away(&w.corp, "db", "two") }, ask: "two", want: []string{"two.polynet.internal 5 A 198.19.0.2"}},
		{
			name: "a later network is away, but the first has it", change: func(w *world) { away(&w.corp, "db") },
			ask: "db", want: []string{"db.polynet.internal 5 A 100.64.0.1"},
		},
		{
			name: "the first network lost its connection a moment ago",
			change: func(w *world) {
				w.home.Status.State, w.home.KeepHosts, w.home.RememberedHosts = network.Connecting, true, []string{"db"}
			},
			ask: "db", want: []string{"db.polynet.internal 5 A 100.64.0.1"},
		},
		{
			name: "the first network does not have an address yet",
			change: func(w *world) {
				w.home.Status.Self.Addrs, w.home.Status.Peers, w.home.RememberedHosts = nil, nil, []string{"db"}
			},
			ask: "db", want: []string{"db.polynet.internal 5 A 198.19.0.2"},
		},
		{
			name: "a host has gone from a connected network",
			change: func(w *world) {
				w.home.Status.Peers, w.home.RememberedHosts = w.home.Status.Peers[1:], []string{"db"}
			},
			ask: "db", want: []string{"db.polynet.internal 5 A 198.19.1.0"},
		},
		{
			name: "a network with domains around the short names",
			change: func(w *world) {
				w.corp.Status.DNSDomains = []string{"db.polynet.internal", "internal", "polynet.internal"}
				w.corp.Resolver = respondRecords("db.polynet.internal 5 A 203.0.113.5")
			},
			ask: "db", want: []string{"db.polynet.internal 5 A 100.64.0.1"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			if tt.change != nil {
				tt.change(w)
			}
			typ := "A"
			if tt.typ != "" {
				typ = tt.typ
			}
			m := exchange(t, w.server(), tt.ask+"."+ShortNames, typ)
			if m.RCode != tt.rcode || !slices.Equal(showAll(m.Answers), tt.want) {
				t.Errorf("%v %q, want %v %q", m.RCode, showAll(m.Answers), tt.rcode, tt.want)
			}
		})
	}
	if m := exchange(t, newWorld().server(), ShortNames, "A"); m.RCode != dnsmessage.RCodeSuccess || len(m.Answers) != 0 {
		t.Errorf("the domain itself: %v %q", m.RCode, showAll(m.Answers))
	}
}

// TestShortNamesDomain checks that no network gets the domain of the short
// names, or a part of it, and that the system hears of it elsewhere.
func TestShortNamesDomain(t *testing.T) {
	w := newWorld()
	w.corp.Status.DNSDomains = []string{"db.polynet.internal", "internal", "polynet.internal"}
	if got, want := w.table().Domains(), []string{"corp", "home", "home-net.ts.net", "home.example.com", "internal"}; !slices.Equal(got, want) {
		t.Errorf("Domains = %q, want %q", got, want)
	}
}

// TestTableShortNames checks which names each network has, in its own
// spelling, and that a question about any of them agrees.
func TestTableShortNames(t *testing.T) {
	peer := func(name string, a ...string) network.Peer { return network.Peer{Name: name, Addrs: addrs(a...)} }
	away := func(n *Net, hosts ...string) { n.Status.State, n.RememberedHosts = network.Connecting, hosts }
	for _, tt := range []struct {
		name       string
		change     func(*world)
		home, corp []string
	}{
		{
			// home has db. In corp, full cannot be reached, and six has only
			// an IPv6 address.
			name: "both connected",
			home: []string{"Laptop", "db", "nas"}, corp: []string{"full", "laptop-1", "odd", "two"},
		},
		{
			name:   "a new device in the first network",
			change: func(w *world) { w.home.Status.Peers = append(w.home.Status.Peers, peer("Two", "100.64.0.3")) },
			home:   []string{"Laptop", "Two", "db", "nas"}, corp: []string{"full", "laptop-1", "odd"},
		},
		{
			name: "a new device without an address in the first network",
			change: func(w *world) {
				w.home.Status.Peers = append(w.home.Status.Peers, peer("two", "fd7a::3"), peer("full"), peer("NAS"))
			},
			home: []string{"Laptop", "db", "nas"}, corp: []string{"full", "laptop-1", "odd", "two"},
		},
		{
			name:   "this device has one name in both",
			change: func(w *world) { w.corp.Status.Self.Name = "laptop" },
			home:   []string{"Laptop", "db", "nas"}, corp: []string{"full", "laptop-1", "odd", "two"},
		},
		{
			name: "upper case in the later network",
			change: func(w *world) {
				w.corp.Status.Peers = []network.Peer{peer("NAS", "100.64.0.1"), peer("Files", "100.64.0.6")}
			},
			home: []string{"Laptop", "db", "nas"}, corp: []string{"Files", "laptop-1"},
		},
		{
			name: "names that are nobody's",
			change: func(w *world) {
				w.home.Status.Peers = []network.Peer{peer("localhost", "100.64.0.1"), peer("WPAD", "100.64.0.2"), peer("a.b", "100.64.0.1"), peer("", "100.64.0.2")}
				w.corp.Hosts = []string{"TWO"}
			},
			home: []string{"Laptop"}, corp: []string{"DB", "db", "full", "laptop-1", "odd"},
		},
		{
			// The names that it had stay its own, but no others.
			name:   "the first network is away",
			change: func(w *world) { away(&w.home, "db", "laptop", "two") },
			home:   []string{"Laptop", "db"}, corp: []string{"full", "laptop-1", "odd"},
		},
		{
			name: "the first network lost its connection a moment ago",
			change: func(w *world) {
				away(&w.home, "two")
				w.home.KeepHosts = true
			},
			home: []string{"Laptop", "db", "nas"}, corp: []string{"full", "laptop-1", "odd", "two"},
		},
		{
			name:   "nothing is known about the first network now",
			change: func(w *world) { away(&w.home, "two"); w.home.Status = network.Status{State: network.Connecting} },
			corp:   []string{"DB", "db", "full", "laptop-1", "odd"},
		},
		{
			name:   "the later network is away",
			change: func(w *world) { away(&w.corp, "two", "nas") },
			home:   []string{"Laptop", "db", "nas"}, corp: []string{"two"},
		},
		{
			name: "the first network is paused",
			change: func(w *world) {
				w.home.Port, w.home.Status, w.home.RememberedHosts = nil, network.Status{}, []string{"db"}
				w.homeRanges = nil
			},
			corp: []string{"full", "laptop-1", "odd", "two"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			if tt.change != nil {
				tt.change(w)
			}
			table := w.table()
			for _, n := range []struct {
				Net
				want []string
			}{{w.home, tt.home}, {w.corp, tt.corp}} {
				if got := slices.Sorted(maps.Keys(table.ShortNames(n.Port))); !slices.Equal(got, n.want) {
					t.Errorf("%s has %q, want %q", n.Name, got, n.want)
				}
				for name, ok := range table.ShortNames(n.Port) {
					if m := table.shortOwner(canonical(name)); !ok || m == nil || m.Port != n.Port {
						t.Errorf("%s has %q=%v, but it leads to %v", n.Name, name, ok, m)
					}
				}
			}
		})
	}
	if got := newWorld().table().ShortNames(&router.Port{Name: "home"}); got != nil {
		t.Errorf("another port has %v", got)
	}
}

func TestHostNames(t *testing.T) {
	w := newWorld()
	if got, want := HostNames(w.corp.Status), []string{"db", "full", "laptop-1", "odd", "two"}; !slices.Equal(got, want) {
		t.Errorf("HostNames = %q, want %q", got, want)
	}
	if got := HostNames(network.Status{Self: network.Self{Name: "laptop"}}); len(got) != 0 {
		t.Errorf("HostNames = %q without an address", got)
	}
}
