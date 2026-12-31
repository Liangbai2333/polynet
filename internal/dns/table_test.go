package dns

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

func TestDomains(t *testing.T) {
	type net struct {
		name       string
		domains    []string
		remembered []string
		hosts      []string
		state      network.State // 0 means Connected
		self       string        // its own address, "none", or "" for any IPv4 address
		noPort     bool
		noSnapshot bool
		noResolver bool
	}
	conflict := func(domain, network, winner string) problem.Problem {
		return problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": domain, "network": network, "winner": winner}}
	}
	serverIn := func(domain, network, winner, server string) problem.Problem {
		return problem.Problem{Code: problem.DNSServerInDomain, Params: map[string]string{
			"domain": domain, "network": network, "winner": winner, "server": server,
		}}
	}
	for _, tt := range []struct {
		name      string
		nets      []net
		want      map[string]string // domain to network
		held      map[string]string // those that the system does not get
		conflicts []problem.Problem
	}{
		{name: "no networks"},
		{
			name: "one network",
			nets: []net{{name: "home", domains: []string{"example.com", "home-net.ts.net", "internal", "sub_1.example.org"}}},
			want: map[string]string{
				"home": "home", "example.com": "home", "home-net.ts.net": "home", "internal": "home", "sub_1.example.org": "home",
			},
		},
		{
			name: "only the names of networks that do not work",
			nets: []net{
				{name: "a", domains: []string{"a.example.com"}, state: network.Connecting},
				{name: "b", domains: []string{"b.example.com"}, state: network.NeedsLogin},
				{name: "c", domains: []string{"c.example.com"}, state: network.Failed},
				{name: "d", domains: []string{"d.example.com"}, self: "none"},
				{name: "e", domains: []string{"e.example.com"}, noResolver: true},
			},
			want: map[string]string{"a": "a", "b": "b", "c": "c", "d": "d", "e": "e"},
			held: map[string]string{"e.example.com": "e"},
		},
		{
			// It may not know its domains yet.
			name: "a network that is connected, but has no address yet",
			nets: []net{
				{name: "home", remembered: []string{"example.com"}, self: "none"},
				{name: "corp", domains: []string{"db.example.com", "example.com", "example.org"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.org": "corp"},
			held:      map[string]string{"example.com": "home"},
			conflicts: []problem.Problem{conflict("db.example.com", "corp", "home"), conflict("example.com", "corp", "home")},
		},
		{
			// Its domains are known, but only IPv4 is forwarded.
			name: "a network that is connected, but has only an IPv6 address",
			nets: []net{
				{name: "home", domains: []string{"example.com"}, remembered: []string{"example.org"}, self: "fd7a::9"},
				{name: "corp", domains: []string{"db.example.com", "example.com", "example.org"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.org": "corp"},
			held:      map[string]string{"example.com": "home"},
			conflicts: []problem.Problem{conflict("db.example.com", "corp", "home"), conflict("example.com", "corp", "home")},
		},
		{
			name: "a network that connected after the snapshot was made",
			nets: []net{
				{name: "home", domains: []string{"example.com"}, remembered: []string{"example.org"}, noSnapshot: true},
				{name: "corp", domains: []string{"example.com", "example.org"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.org": "corp"},
			held:      map[string]string{"example.com": "home"},
			conflicts: []problem.Problem{conflict("example.com", "corp", "home")},
		},
		{
			name: "domains nobody may take over",
			nets: []net{{name: "home", domains: []string{
				"com", "co.uk", "ts.net", "local", "arpa", "64.100.in-addr.arpa",
			}}},
			want: map[string]string{"home": "home"},
		},
		{
			name: "not domains",
			nets: []net{{name: "home", domains: []string{
				"", ".", "a..example.com", ".example.com", "example.com.", "Example.com", "*.example.com", "a b.example.com",
				"a\nb.example.com", "münchen.example", strings.Repeat("a", 64) + ".example.com",
				strings.Repeat("a.", 121) + "example.com",    // 253 characters
				strings.Repeat("a.", 120) + "aa.example.com", // 254
				strings.Repeat("b", 63) + ".example.com",
			}}},
			want: map[string]string{
				"home": "home", strings.Repeat("a.", 121) + "example.com": "home", strings.Repeat("b", 63) + ".example.com": "home",
			},
		},
		{
			name: "the same domain twice",
			nets: []net{
				{name: "home", domains: []string{"example.com"}},
				{name: "corp", domains: []string{"example.com", "example.org"}},
				{name: "lab", domains: []string{"example.com", "example.org"}},
			},
			want: map[string]string{"home": "home", "corp": "corp", "lab": "lab", "example.com": "home", "example.org": "corp"},
			conflicts: []problem.Problem{
				conflict("example.com", "corp", "home"), conflict("example.com", "lab", "home"), conflict("example.org", "lab", "corp"),
			},
		},
		{
			name: "networks that are not connected keep their domains",
			nets: []net{
				{name: "home", remembered: []string{"example.com", "example.org", "x.example.org"}, state: network.Connecting},
				{name: "corp", domains: []string{"a.example.com", "example.com", "example.org.uk", "example.net"}},
				{name: "lab", remembered: []string{"b.example.com", "example.net", "lab.org"}, state: network.NeedsLogin},
				{name: "test", domains: []string{"lab.org", "org.uk", "test.org"}},
			},
			want: map[string]string{
				"home": "home", "corp": "corp", "lab": "lab", "test": "test",
				"example.org.uk": "corp", "example.net": "corp", "test.org": "test",
			},
			held: map[string]string{"example.com": "home", "example.org": "home", "x.example.org": "home", "lab.org": "lab"},
			conflicts: []problem.Problem{
				conflict("a.example.com", "corp", "home"), conflict("example.com", "corp", "home"),
				conflict("b.example.com", "lab", "home"), conflict("example.net", "lab", "corp"),
				conflict("lab.org", "test", "lab"),
			},
		},
		{
			name: "a network that is not connected has a part of the domain",
			nets: []net{
				{name: "home", remembered: []string{"a.example.com"}, state: network.Starting},
				{name: "corp", domains: []string{"example.com", "x.a.example.com"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.com": "corp"},
			held:      map[string]string{"a.example.com": "home"},
			conflicts: []problem.Problem{conflict("x.a.example.com", "corp", "home")},
		},
		{
			name: "what is remembered of a connected network",
			nets: []net{
				{name: "home", domains: []string{"example.com"}, remembered: []string{"example.com", "example.org"}},
				{name: "corp", domains: []string{"example.org"}},
			},
			want: map[string]string{"home": "home", "corp": "corp", "example.com": "home", "example.org": "corp"},
		},
		{
			// It comes from a file.
			name: "what is remembered and nobody may take over",
			nets: []net{
				{name: "home", remembered: []string{"com", "ts.net", "", "a..org", "Example.com", "example.org.", "hs.tailscale.com", "ok.org", "ok.org"}, state: network.Connecting},
				{name: "corp", domains: []string{"example.com", "example.org", "home-net.ts.net", "ok.org"}},
			},
			want: map[string]string{
				"home": "home", "corp": "corp", "example.com": "corp", "example.org": "corp", "home-net.ts.net": "corp",
			},
			held:      map[string]string{"ok.org": "home"},
			conflicts: []problem.Problem{conflict("ok.org", "corp", "home")},
		},
		{
			name: "networks that Polynet does not forward to",
			nets: []net{
				{name: "corp", domains: []string{"db.lab", "lab", "mylab", "x.old"}},
				{name: "lab", noPort: true},
				{name: "old", noPort: true, remembered: []string{"old.org"}, state: network.Failed},
				{name: "test", domains: []string{"old.org"}},
			},
			want: map[string]string{"corp": "corp", "mylab": "corp", "test": "test"},
			held: map[string]string{"lab": "lab", "old": "old", "old.org": "old"},
			conflicts: []problem.Problem{
				conflict("db.lab", "corp", "lab"), conflict("lab", "corp", "lab"), conflict("x.old", "corp", "old"),
				conflict("old.org", "test", "old"),
			},
		},
		{
			name: "servers that other networks need",
			nets: []net{
				{name: "corp", domains: []string{
					"example.com", "hs.example.com", "a.hs.example.com", "s.example.com", "b.example.com", "peer.example.org", "example.net",
				}},
				{name: "home", hosts: []string{"HS.Example.com."}, domains: []string{"home.org"}},
				{name: "lab", hosts: []string{"peer.example.org", "hs.example.com", "b.example.net"}, noPort: true},
				{name: "down", hosts: []string{"example.net"}, state: network.Connecting},
			},
			want: map[string]string{
				"corp": "corp", "home": "home", "down": "down",
				"a.hs.example.com": "corp", "s.example.com": "corp", "b.example.com": "corp", "home.org": "home",
			},
			held: map[string]string{"lab": "lab"},
			conflicts: []problem.Problem{
				serverIn("example.com", "corp", "home", "hs.example.com"), serverIn("example.net", "corp", "lab", "b.example.net"),
				serverIn("hs.example.com", "corp", "home", "hs.example.com"), serverIn("peer.example.org", "corp", "lab", "peer.example.org"),
			},
		},
		{
			name: "servers that an earlier network needs",
			nets: []net{
				{name: "home", hosts: []string{"hs.example.com"}, state: network.NeedsLogin},
				{name: "corp", domains: []string{"example.com", "example.org"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.org": "corp"},
			conflicts: []problem.Problem{serverIn("example.com", "corp", "home", "hs.example.com")},
		},
		{
			name: "a network's own servers",
			nets: []net{
				{name: "home", hosts: []string{"hs.example.com"}, domains: []string{"example.com"}},
				{name: "corp", hosts: []string{"hs.example.org"}, domains: []string{"example.org", "a.example.com"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.com": "home", "example.org": "corp"},
			conflicts: []problem.Problem{conflict("a.example.com", "corp", "home")},
		},
		{
			name: "servers in domains that an earlier network has",
			nets: []net{
				{name: "home", hosts: []string{"hs.example.com"}, domains: []string{"example.com"}},
				{name: "corp", domains: []string{"example.com", "hs.example.com", "x.lab"}},
				{name: "lab", hosts: []string{"hs.x.lab"}, remembered: []string{"example.com"}, state: network.Connecting},
			},
			want: map[string]string{"home": "home", "corp": "corp", "lab": "lab", "example.com": "home"},
			conflicts: []problem.Problem{
				conflict("example.com", "corp", "home"), conflict("hs.example.com", "corp", "home"), conflict("x.lab", "corp", "lab"),
				conflict("example.com", "lab", "home"),
			},
		},
		{
			name: "servers that several networks need",
			nets: []net{
				{name: "home", hosts: []string{"hs.example.com"}, domains: []string{"example.com"}},
				{name: "corp", hosts: []string{"hs.example.com"}, domains: []string{"example.com"}},
			},
			want: map[string]string{"home": "home", "corp": "corp"},
			conflicts: []problem.Problem{
				serverIn("example.com", "home", "corp", "hs.example.com"), serverIn("example.com", "corp", "home", "hs.example.com"),
			},
		},
		{
			name: "several servers in one domain",
			nets: []net{
				{name: "home", domains: []string{"example.com"}},
				{name: "corp", hosts: []string{"a.example.org", "b.example.com", "c.example.com"}},
				{name: "lab", hosts: []string{"d.example.com"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "lab": "lab"},
			conflicts: []problem.Problem{serverIn("example.com", "home", "corp", "b.example.com")},
		},
		{
			name: "servers with other names",
			nets: []net{
				{name: "home", domains: []string{"1", "0.0.1", "xn--mnchen-3ya.example", "example.com", "example.org"}},
				{name: "corp", hosts: []string{"10.0.0.1", "10.0.0.1.", "::1", "fe80::1%en0", "", ".", "hs.M\u00dcnchen.example", "a_b.example.com", "\xff.example.org"}},
			},
			want: map[string]string{"home": "home", "corp": "corp", "1": "home", "0.0.1": "home"},
			conflicts: []problem.Problem{
				serverIn("example.com", "home", "corp", "a_b.example.com"), serverIn("example.org", "home", "corp", "\xff.example.org"),
				serverIn("xn--mnchen-3ya.example", "home", "corp", "hs.xn--mnchen-3ya.example"),
			},
		},
		{
			name: "a domain that only the network with a server in it can have",
			nets: []net{
				{name: "home", domains: []string{"example.com"}},
				{name: "corp", hosts: []string{"hs.example.com"}, domains: []string{"example.com"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.com": "corp"},
			conflicts: []problem.Problem{serverIn("example.com", "home", "corp", "hs.example.com")},
		},
		{
			name: "the same while the first network is not connected",
			nets: []net{
				{name: "home", remembered: []string{"example.com"}, state: network.Connecting},
				{name: "corp", hosts: []string{"hs.example.com"}, domains: []string{"example.com"}},
			},
			want:      map[string]string{"home": "home", "corp": "corp", "example.com": "corp"},
			conflicts: []problem.Problem{serverIn("example.com", "home", "corp", "hs.example.com")},
		},
		{
			name: "the names of networks come first",
			nets: []net{
				{name: "home", domains: []string{"a.b.corp", "corp", "home", "x.home"}},
				{name: "corp", domains: []string{"notcorp"}, state: network.Starting},
			},
			want: map[string]string{"home": "home", "corp": "corp"},
			conflicts: []problem.Problem{
				conflict("a.b.corp", "home", "corp"), conflict("corp", "home", "corp"),
				conflict("home", "home", "home"), conflict("x.home", "home", "home"),
			},
		},
		{
			name: "domains in an earlier network's domain",
			nets: []net{
				{name: "home", domains: []string{"example.com", "home-net.ts.net", "internal"}},
				{name: "corp", domains: []string{"notexample.com", "db.home-net.ts.net", "a.b.example.com", "corp.internal"}},
			},
			want: map[string]string{
				"home": "home", "corp": "corp", "example.com": "home", "home-net.ts.net": "home", "internal": "home", "notexample.com": "corp",
			},
			conflicts: []problem.Problem{
				conflict("a.b.example.com", "corp", "home"), conflict("corp.internal", "corp", "home"),
				conflict("db.home-net.ts.net", "corp", "home"),
			},
		},
		{
			name: "an earlier network has a part of the domain",
			nets: []net{
				{name: "home", domains: []string{"a.example.com"}},
				{name: "corp", domains: []string{"example.com"}},
			},
			want: map[string]string{"home": "home", "corp": "corp", "a.example.com": "home", "example.com": "corp"},
		},
		{
			name: "domains in a domain and in an earlier part of it",
			nets: []net{
				{name: "home", domains: []string{"a.example.com"}},
				{name: "corp", domains: []string{"example.com", "x.a.example.com"}}, // in its own domain, too
				{name: "lab", domains: []string{"b.example.com", "y.a.example.com"}},
			},
			want: map[string]string{"home": "home", "corp": "corp", "lab": "lab", "a.example.com": "home", "example.com": "corp"},
			conflicts: []problem.Problem{
				conflict("x.a.example.com", "corp", "home"),
				conflict("b.example.com", "lab", "corp"), conflict("y.a.example.com", "lab", "home"),
			},
		},
		{
			name: "domains of one network in one another",
			nets: []net{
				{name: "home"},
				{name: "corp", domains: []string{"x.example.com", "example.com", "a.example.com", "example.com"}},
			},
			want: map[string]string{
				"home": "home", "corp": "corp", "a.example.com": "corp", "example.com": "corp", "x.example.com": "corp",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tables := router.Tables{Local: testLocal, Fakeips: testFakeips}
			var nets []Net
			for _, n := range tt.nets {
				net := Net{Name: n.name, Remembered: n.remembered, Hosts: n.hosts}
				if !n.noPort {
					net.Port = &router.Port{Name: n.name}
				}
				if !n.noPort && !n.noSnapshot && n.self == "" {
					tables.Members = append(tables.Members, router.Member{Port: net.Port, Self: testLocal})
				}
				if n.state == 0 {
					n.state = network.Connected
				}
				net.Status = network.Status{State: n.state, DNSDomains: n.domains}
				if n.self != "none" {
					net.Status.Self.Addrs = addrs(cmp.Or(n.self, testLocal.String()))
				}
				if !n.noResolver {
					net.Resolver = failing()
				}
				nets = append(nets, net)
			}
			table := NewTable(router.NewSnapshot(tables), nets)

			if got, want := table.Domains(), slices.Sorted(maps.Keys(tt.want)); !slices.Equal(got, want) {
				t.Errorf("Domains() = %q, want %q", got, want)
			}
			for _, p := range tt.conflicts {
				if got, loser := table.Owner(p.Params["domain"]), p.Params["network"]; got == loser && loser != p.Params["winner"] {
					t.Errorf("Owner(%s) = %q", p.Params["domain"], got)
				}
			}
			for _, domains := range []map[string]string{tt.want, tt.held} {
				for domain, want := range domains {
					if got := table.Owner(domain); got != want {
						t.Errorf("Owner(%s) = %q, want %q", domain, got, want)
					}
				}
			}
			for domain, z := range table.zones {
				if tt.want[domain] == "" && tt.held[domain] == "" {
					t.Errorf("%s belongs to %s", domain, z.Name)
				}
			}
			if got := table.Problems(); !slices.EqualFunc(got, tt.conflicts, func(a, b problem.Problem) bool { return a.String() == b.String() }) {
				t.Errorf("Problems() = %v, want %v", got, tt.conflicts)
			}
		})
	}
}

// TestTooManyDomains has networks with more domains than one can have.
func TestTooManyDomains(t *testing.T) {
	// many returns n domains with three labels: d000.example.org and so on.
	many := func(n int) (domains []string) {
		for i := range n {
			domains = append(domains, fmt.Sprintf("d%03d.example.org", i))
		}
		return domains
	}
	with := func(domains []string, more ...string) []string { return append(domains, more...) }
	tooMany := func(network, count string) problem.Problem {
		return problem.Problem{Code: problem.DNSTooManyDomains, Params: map[string]string{"network": network, "count": count, "limit": "100"}}
	}
	conflicts := func(network, winner string, domains ...string) (ps []problem.Problem) {
		for _, d := range domains {
			ps = append(ps, problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": d, "network": network, "winner": winner}})
		}
		return ps
	}
	for _, tt := range []struct {
		name               string
		home, corp         []string
		down               bool     // home is not connected any more
		wantHome, wantCorp []string // that the system gets, besides their names
		held               []string // home's, that the system does not get
		heldCorp           []string
		free               []string // no network's
		problems           []problem.Problem
	}{
		{name: "as many as there can be", home: many(100), corp: many(0), wantHome: many(100)},
		{
			name: "one too many", home: with([]string{"z.example.org"}, many(100)...), wantHome: with(many(99), "z.example.org"),
			held: many(100)[99:], problems: []problem.Problem{tooMany("home", "101")},
		},
		{
			name: "far too many", home: many(500), wantHome: many(100), held: many(500)[100:],
			problems: []problem.Problem{tooMany("home", "500")},
		},
		{
			name: "too many to keep them from others", home: many(1500), corp: []string{"d999.example.org", "d1000.example.org"},
			wantHome: many(100), held: many(1000)[100:], wantCorp: []string{"d1000.example.org"}, free: many(1500)[1001:],
			problems: slices.Concat([]problem.Problem{tooMany("home", "1500")}, conflicts("corp", "home", "d999.example.org")),
		},
		{
			// As a tailnet with 101 split DNS domains names them.
			name:     "the MagicDNS suffix and too many others",
			home:     with([]string{"tail1234.ts.net"}, many(101)...),
			wantHome: with(many(99), "tail1234.ts.net"),
			held:     many(101)[99:],
			problems: []problem.Problem{tooMany("home", "102")},
		},
		{
			name:     "neither the alphabet nor the length counts",
			home:     with([]string{"z.y.x.w.v.u.example.org"}, with(many(99), "a.com", "b")...),
			wantHome: with(many(99), "z.y.x.w.v.u.example.org"),
			held:     []string{"a.com", "b"},
			problems: []problem.Problem{tooMany("home", "102")},
		},
		{
			name:     "domains nobody may have do not count",
			home:     with(many(100), "com", "ts.net", "", "a..example.org", "D001.example.org", "local"),
			corp:     with(nil, "com"),
			wantHome: many(100),
			free:     []string{"com", "ts.net", "local"},
		},
		{
			name:     "too many, and domains nobody may have",
			home:     with([]string{"com", "ts.net", "", "a..example.org", "D001.example.org", "local"}, with(many(1000), "com", "x.org")...),
			wantHome: many(100),
			held:     many(1000)[100:],
			free:     []string{"com", "ts.net", "local", "x.org"},
			problems: []problem.Problem{tooMany("home", "1001")},
		},
		{name: "repeats do not count", home: with(many(50), many(100)...), wantHome: many(100)},
		{
			name: "too many, and repeats", home: with(many(150), many(1000)...), wantHome: many(100), held: many(1000)[100:],
			problems: []problem.Problem{tooMany("home", "1000")},
		},
		{
			// Those in home's other domains are answered as before.
			name:     "the first network has too many",
			home:     with([]string{"example.com"}, with(many(100), "x.y.example.com", "x.example.net")...),
			corp:     []string{"a.d099.example.org", "d098.example.org", "d099.example.org", "example.net", "x.y.example.com"},
			wantHome: with(many(99), "example.com"),
			wantCorp: []string{"example.net"},
			held:     []string{"d099.example.org", "x.example.net"},
			problems: slices.Concat([]problem.Problem{tooMany("home", "103")},
				conflicts("corp", "home", "a.d099.example.org", "d098.example.org", "d099.example.org", "x.y.example.com")),
		},
		{
			// Domains that corp does not get still count.
			name:     "the second network has too many",
			home:     []string{"d000.example.org", "d001.example.org", "d100.example.org"},
			corp:     many(102),
			wantHome: []string{"d000.example.org", "d001.example.org", "d100.example.org"},
			wantCorp: many(100)[2:],
			heldCorp: []string{"d101.example.org"},
			problems: slices.Concat([]problem.Problem{tooMany("corp", "102")}, conflicts("corp", "home", "d000.example.org", "d001.example.org")),
		},
		{
			name:     "both have too many",
			home:     with([]string{"corp"}, many(150)...),
			corp:     many(200),
			wantHome: many(99),
			held:     many(150)[99:],
			heldCorp: many(200)[150:],
			problems: slices.Concat([]problem.Problem{tooMany("home", "151")}, conflicts("home", "corp", "corp"),
				[]problem.Problem{tooMany("corp", "200")}, conflicts("corp", "home", many(100)...)),
		},
		{
			// They are in neither network, and not in the problems.
			name:     "a server of another network in the rest",
			home:     with(many(100), "corp-hs.org", "hs.corp-hs.org"),
			corp:     []string{"hs.corp-hs.org"},
			wantHome: many(100),
			wantCorp: []string{"hs.corp-hs.org"},
			free:     []string{"corp-hs.org"},
			problems: []problem.Problem{tooMany("home", "102")},
		},
		{
			// They are sorted, unlike the domains.
			name:     "no more conflicts than domains",
			home:     []string{"example.org", "z.org"},
			corp:     with([]string{"z.org"}, many(500)...),
			wantHome: []string{"example.org", "z.org"},
			problems: slices.Concat([]problem.Problem{tooMany("corp", "501")}, conflicts("corp", "home", with(many(99), "z.org")...)),
		},
		{
			// Nobody gets more than before.
			name: "not connected", home: many(1500), corp: []string{"d000.example.org", "d999.example.org", "d1000.example.org"}, down: true,
			held: many(1000), wantCorp: []string{"d1000.example.org"}, free: many(1500)[1001:],
			problems: conflicts("corp", "home", "d000.example.org", "d999.example.org"),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			given := map[string]string{"home": "home", "corp": "corp"}
			owners := maps.Clone(given)
			for _, l := range []struct {
				owner   string
				domains []string
				given   bool
			}{{"home", tt.wantHome, true}, {"corp", tt.wantCorp, true}, {"home", tt.held, false}, {"corp", tt.heldCorp, false}, {"", tt.free, false}} {
				for _, d := range l.domains {
					owners[d] = l.owner
					if l.given {
						given[d] = l.owner
					}
				}
			}
			w := newWorld()
			w.home.Status.DNSDomains, w.corp.Status.DNSDomains = slices.Clone(tt.home), slices.Clone(tt.corp)
			w.corp.Hosts = []string{"hs.corp-hs.org"}
			if tt.down {
				disconnect(&w.home, network.Connecting)
			}
			table := w.table()

			if got, want := table.Domains(), slices.Sorted(maps.Keys(given)); !slices.Equal(got, want) {
				t.Errorf("Domains() = %q, want %q", got, want)
			}
			for d, want := range owners {
				if got := table.Owner(d); got != want {
					t.Errorf("Owner(%s) = %q, want %q", d, got, want)
				}
			}
			if got := table.Problems(); !slices.EqualFunc(got, tt.problems, func(a, b problem.Problem) bool { return a.String() == b.String() }) {
				t.Errorf("Problems() = %v, want %v", got, tt.problems)
			}
			if !slices.Equal(append(w.home.Status.DNSDomains, w.home.Remembered...), tt.home) || !slices.Equal(w.corp.Status.DNSDomains, tt.corp) {
				t.Error("the inputs were modified")
			}
		})
	}
}

// TestNotConnected has corp claim what belongs to home, in every state that
// home can be in.
func TestNotConnected(t *testing.T) {
	const (
		suffix = "db.home-net.ts.net"
		split  = "www.home.example.com" // corp has example.com
	)
	state := func(s network.State) func(home *Net) { return func(home *Net) { disconnect(home, s) } }
	for _, tt := range []struct {
		name   string
		change func(home *Net) // nil if home can answer
	}{
		{"connected", nil},
		{"connecting", state(network.Connecting)},
		{"connecting, but with its hosts", func(home *Net) {
			home.Status.State, home.KeepHosts, home.Remembered = network.Connecting, true, home.Status.DNSDomains
		}},
		{"login expired", state(network.NeedsLogin)},
		{"corp connects first after a restart", state(network.Starting)},
		{"failed", state(network.Failed)},
		{"connected, but without an address yet", state(network.Connected)},
		{"connected, but with only an IPv6 address", func(home *Net) { home.Status.Self.Addrs = addrs("fd7a::9") }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			home := respondWith(func(m *dnsmessage.Message) {
				m.Answers = records(plain(m.Questions[0].Name) + " 5 A 100.64.0.1")
			})
			corp := respondWith(func(m *dnsmessage.Message) {
				m.Answers = records(plain(m.Questions[0].Name) + " 5 A 100.64.0.6")
			})
			w.home.Resolver, w.corp.Resolver = home, corp
			w.corp.Status.DNSDomains = []string{"example.com", "home-net.ts.net", "home.example.com"}
			domains := []string{"corp", "example.com", "home"}
			var want []string
			rcode := dnsmessage.RCodeServerFailure
			if tt.change == nil {
				domains = []string{"corp", "example.com", "home", "home-net.ts.net", "home.example.com"}
				want, rcode = []string{"100.64.0.1"}, dnsmessage.RCodeSuccess
			} else {
				tt.change(&w.home)
			}
			s := w.server()

			if got := s.table.Domains(); !slices.Equal(got, domains) {
				t.Errorf("Domains() = %q, want %q", got, domains)
			}
			for i, d := range []string{"home-net.ts.net", "home.example.com"} {
				p := problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": d, "network": "corp", "winner": "home"}}
				if got := s.table.Problems(); len(got) != 2 || got[i].String() != p.String() {
					t.Errorf("Problems() = %v, want %v", got, p)
				}
			}
			for _, name := range []string{suffix, split, "home-net.ts.net"} {
				if got := s.table.Owner(name); got != "home" {
					t.Errorf("Owner(%s) = %q", name, got)
				}
				m := exchange(t, s, name, "A")
				if got := addresses(m); m.RCode != rcode || !slices.Equal(got, want) {
					t.Errorf("%s: %v %q, want %v %q", name, m.RCode, got, rcode, want)
				}
				checkLookup(t, s.table, name, m)
				if m := exchange(t, s, name, "AAAA"); m.RCode != rcode {
					t.Errorf("%s AAAA: %v, want %v", name, m.RCode, rcode)
				}
			}
			if n := corp.calls.Load(); n > 0 {
				t.Errorf("corp was asked %d times", n)
			}
			if tt.change != nil && home.calls.Load() > 0 {
				t.Error("home was asked")
			}
			if got := addresses(exchange(t, s, "x.example.com", "A")); !slices.Equal(got, []string{"100.64.0.6"}) {
				t.Errorf("x.example.com: %q", got)
			}
		})
	}
}

// TestKeepHosts asks for the hosts of a network that lost its connection.
func TestKeepHosts(t *testing.T) {
	const (
		failed  = dnsmessage.RCodeServerFailure
		missing = dnsmessage.RCodeNameError
		ok      = dnsmessage.RCodeSuccess
	)
	type answer struct {
		rcode dnsmessage.RCode
		addr  string
	}
	kept := map[string]answer{
		"db.home": {ok, "100.64.0.1"}, "nas.home": {ok, "100.64.0.2"}, "laptop.home": {ok, testLocal.String()},
		"nobody.home": {missing, ""}, "home": {ok, ""}, "db.home-net.ts.net": {failed, ""}, "db.corp": {ok, "198.19.1.0"},
	}
	none := map[string]answer{
		"db.home": {failed, ""}, "nas.home": {failed, ""}, "laptop.home": {failed, ""},
		"nobody.home": {failed, ""}, "home": {ok, ""}, "db.home-net.ts.net": {failed, ""}, "db.corp": {ok, "198.19.1.0"},
	}
	for _, tt := range []struct {
		name   string
		change func(home *Net)
		want   map[string]answer
	}{
		{"kept", func(home *Net) { home.KeepHosts = true }, kept},
		{"not kept", func(*Net) {}, none},
		{"without an address", func(home *Net) { home.KeepHosts, home.Status.Self.Addrs = true, nil }, none},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			snapshot := w.snapshot()
			w.home.Status.State, w.home.Remembered = network.Connecting, w.home.Status.DNSDomains
			tt.change(&w.home)
			if len(w.home.Status.Self.Addrs) == 0 {
				snapshot = w.snapshot()
			}
			s := NewServer(quiet)
			s.SetTable(NewTable(snapshot, []Net{w.home, w.corp}))
			for name, want := range tt.want {
				m := exchange(t, s, name, "A")
				if got := strings.Join(addresses(m), " "); m.RCode != want.rcode || got != want.addr {
					t.Errorf("%s: %v %q, want %v %q", name, m.RCode, got, want.rcode, want.addr)
				}
				checkLookup(t, s.table, name, m)
			}
			// The network's name still leads here, its other domains do not.
			if got, want := s.table.Domains(), []string{"corp", "corp-net.ts.net", "example.com", "home"}; !slices.Equal(got, want) {
				t.Errorf("Domains() = %q, want %q", got, want)
			}
		})
	}
}

// TestOverLimitAnswers asks about home's domains that are too many.
func TestOverLimitAnswers(t *testing.T) {
	w := newWorld()
	home := respondWith(func(m *dnsmessage.Message) { m.Answers = records(plain(m.Questions[0].Name) + " 5 A 100.64.0.1") })
	corp := failing()
	w.home.Resolver, w.corp.Resolver = home, corp
	w.home.Status.DNSDomains = nil
	for i := range maxDomains {
		w.home.Status.DNSDomains = append(w.home.Status.DNSDomains, fmt.Sprintf("d%d.org", i))
	}
	w.home.Status.DNSDomains = append(w.home.Status.DNSDomains, "x.d7.org", "home.example.com")
	s := w.server()
	for name, want := range map[string]dnsmessage.RCode{
		"www.d7.org":           dnsmessage.RCodeSuccess,
		"www.x.d7.org":         dnsmessage.RCodeSuccess, // home's resolver has d7.org
		"www.home.example.com": dnsmessage.RCodeServerFailure,
	} {
		before := home.calls.Load()
		m := exchange(t, s, name, "A")
		if m.RCode != want {
			t.Errorf("%s: %v, want %v", name, m.RCode, want)
		}
		if asked := home.calls.Load() > before; asked != (want == dnsmessage.RCodeSuccess) {
			t.Errorf("%s: home was asked: %v", name, asked)
		}
		checkLookup(t, s.table, name, m)
	}
	if corp.calls.Load() > 0 {
		t.Error("corp was asked")
	}
	if _, _, err := s.table.Lookup(t.Context(), "www.home.example.com"); err == nil || !strings.Contains(err.Error(), "too many domains") {
		t.Errorf("Lookup: %v", err)
	}
}

// TestServersOfOthers has a network claim the names of servers that another
// one needs to connect.
func TestServersOfOthers(t *testing.T) {
	for _, first := range []string{"home", "corp"} {
		for _, state := range []network.State{network.Connected, network.Connecting} {
			w := newWorld()
			w.home.Hosts = []string{"HS.Example.com"}
			w.home.Status.DNSDomains = []string{"home-net.ts.net"}
			w.corp.Status.DNSDomains = []string{"controlplane.tailscale.com", "corp-net.ts.net", "example.com", "hs.example.com", "tailscale.com"}
			corp := failing()
			w.corp.Resolver = corp
			if state != network.Connected {
				disconnect(&w.home, state)
			}
			nets := []Net{w.home, w.corp}
			if first == "corp" {
				slices.Reverse(nets)
			}
			table := NewTable(w.snapshot(), nets)
			s := NewServer(quiet)
			s.SetTable(table)
			for _, name := range []string{"hs.example.com", "example.com", "controlplane.tailscale.com", "tailscale.com", "log.tailscale.com"} {
				if got := table.Owner(name); got != "" {
					t.Errorf("%s first, home %v: Owner(%s) = %q", first, state, name, got)
				}
				if m := exchange(t, s, name, "A"); m.RCode != dnsmessage.RCodeRefused || corp.calls.Load() > 0 {
					t.Errorf("%s first, home %v: %s: %v, corp asked %d times", first, state, name, m.RCode, corp.calls.Load())
				}
			}
			if got := table.Owner("x.corp-net.ts.net"); got != "corp" {
				t.Errorf("%s first, home %v: Owner(x.corp-net.ts.net) = %q", first, state, got)
			}
			var got []string
			for _, p := range table.Problems() {
				got = append(got, p.String())
			}
			want := []string{
				"dns_server_in_domain domain=example.com network=corp server=hs.example.com winner=home",
				"dns_server_in_domain domain=hs.example.com network=corp server=hs.example.com winner=home",
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s first, home %v: %q, want %q", first, state, got, want)
			}
		}
	}
}

// TestOwnServerInDomain has corp's control server in a domain of its own, and
// home, the first network, claim the server's name. If home kept it from corp
// while nobody can answer for home, corp could never connect again.
func TestOwnServerInDomain(t *testing.T) {
	const server = "hs.corp.example.com" // corp has example.com
	many := func(last ...string) (domains []string) {
		for i := range maxDomains {
			domains = append(domains, fmt.Sprintf("d%d.org", i))
		}
		return append(domains, last...)
	}
	for _, tt := range []struct {
		name    string
		domains []string
		state   network.State
	}{
		{"home is connected", []string{server}, network.Connected},
		{"home is not connected", []string{server}, network.NeedsLogin},
		{"home has too many domains", many(server), network.Connected},
		{"home has too many domains and is not connected", many(server), network.Connecting},
		{"home has a domain around it", []string{"corp.example.com"}, network.Connecting},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.corp.Hosts = []string{server}
			w.corp.Resolver = respondRecords(server + " 5 A 203.0.113.5")
			home := failing()
			w.home.Resolver = home
			w.home.Status.DNSDomains = tt.domains
			if tt.state != network.Connected {
				disconnect(&w.home, tt.state)
			}
			s := w.server()
			m := exchange(t, s, server, "A")
			if got := addresses(m); !slices.Equal(got, []string{"203.0.113.5"}) || home.calls.Load() > 0 {
				t.Errorf("%v %q, home asked %d times", m.RCode, got, home.calls.Load())
			}
			checkLookup(t, s.table, server, m)

			// Once corp is not connected any more either, the system must not
			// ask Polynet.
			disconnect(&w.corp, network.Connecting)
			for _, d := range w.table().Domains() {
				if d == server || strings.HasSuffix(server, "."+d) {
					t.Errorf("the system asks Polynet about %s", d)
				}
			}
		})
	}
}

// TestNotForwarded has a network that Polynet does not forward to.
func TestNotForwarded(t *testing.T) {
	w := newWorld()
	corp := respondWith(func(m *dnsmessage.Message) { m.Answers = records(plain(m.Questions[0].Name) + " 5 A 100.64.0.6") })
	w.corp.Resolver = corp
	w.corp.Status.DNSDomains = []string{"corp-net.ts.net", "db.lab", "lab"}
	w.others = []Net{{Name: "lab", Remembered: []string{"x.org"}}, {Name: "lab2"}}
	s := w.server()
	if got, want := s.table.Domains(), []string{"corp", "corp-net.ts.net", "home", "home-net.ts.net", "home.example.com"}; !slices.Equal(got, want) {
		t.Errorf("Domains() = %q, want %q", got, want)
	}
	for name, want := range map[string]string{"db.lab": "lab", "lab": "lab", "x.org": "lab", "a.lab2": "lab2"} {
		if got := s.table.Owner(name); got != want {
			t.Errorf("Owner(%s) = %q, want %q", name, got, want)
		}
		if m := exchange(t, s, name, "A"); m.RCode != dnsmessage.RCodeServerFailure || len(m.Answers) > 0 {
			t.Errorf("%s: %v %q", name, m.RCode, showAll(m.Answers))
		}
		if from, addrs, err := s.table.Lookup(t.Context(), name); from != nil || addrs != nil || err != nil {
			t.Errorf("Lookup(%s) = %v, %v, %v; want nothing", name, from, addrs, err)
		}
	}
	if corp.calls.Load() > 0 {
		t.Error("corp was asked")
	}
	// Answers must not lead there either.
	w.corp.Resolver = respondRecords("x.corp-net.ts.net 5 CNAME db.lab", "db.lab 5 A 100.64.0.6")
	if m := exchange(t, w.server(), "x.corp-net.ts.net", "A"); len(m.Answers) > 0 {
		t.Errorf("an alias in lab: %q", showAll(m.Answers))
	}
}

func TestOwner(t *testing.T) {
	table := newWorld().table()
	for name, want := range map[string]string{
		"home":                      "home",
		"db.home":                   "home",
		"a.b.corp":                  "corp",
		"example.com":               "corp",
		"www.example.com":           "corp",
		"home.example.com":          "home",
		"www.home.example.com":      "home",
		"myhome.example.com":        "corp",
		"db.corp-net.ts.net":        "corp",
		"ts.net":                    "",
		"other.ts.net":              "",
		"notexample.com":            "",
		"com":                       "",
		"":                          "",
		"home.example.org":          "",
		"home.example.com.evil.org": "",
	} {
		if got := table.Owner(name); got != want {
			t.Errorf("Owner(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestHosts looks up names of the form <host>.<network>.
func TestHosts(t *testing.T) {
	const (
		ok      = dnsmessage.RCodeSuccess
		missing = dnsmessage.RCodeNameError
		failure = dnsmessage.RCodeServerFailure
	)
	type lookup struct {
		name, typ string
		rcode     dnsmessage.RCode
		want      []string
	}
	for _, tt := range []struct {
		name    string
		change  func(*world)
		lookups []lookup
	}{
		{
			name: "connected",
			lookups: []lookup{
				{"db.home", "A", ok, []string{"100.64.0.1"}},
				{"db.corp", "A", ok, []string{"198.19.1.0"}}, // the first of two called db
				{"DB.Corp", "A", ok, []string{"198.19.1.0"}},
				{"laptop.home", "A", ok, []string{"198.19.0.1"}},
				{"laptop-1.corp", "A", ok, []string{"198.19.0.1"}}, // not the peer with this name
				{"two.corp", "A", ok, []string{"100.64.0.6", "198.19.1.1"}},

				// Without an address that leads to them.
				{"full.corp", "A", ok, nil},
				{"odd.corp", "A", ok, nil},
				{"six.corp", "A", ok, nil},

				{"db.home", "AAAA", ok, nil},
				{"db.home", "TXT", ok, nil},
				{"db.home", "HTTPS", ok, nil},
				{"db.home", "ANY", ok, nil},

				{"nobody.home", "A", missing, nil},
				{"nobody.home", "AAAA", missing, nil},
				{"nas.corp", "A", missing, nil}, // it is in home
				{"a.db.home", "A", missing, nil},
				{"db.db.home", "A", missing, nil},

				{"home", "A", ok, nil},
				{"home", "SOA", ok, nil},
			},
		},
		{
			name:   "not connected",
			change: func(w *world) { w.home.Status.State = network.Connecting },
			lookups: []lookup{
				{"db.home", "A", failure, nil},
				{"db.home", "AAAA", failure, nil},
				{"laptop.home", "A", failure, nil},
				{"nobody.home", "A", failure, nil},
				{"a.db.home", "A", failure, nil},
				{"home", "A", ok, nil},
				{"db.corp", "A", ok, []string{"198.19.1.0"}},
			},
		},
		{
			// As in EasyTier networks. No device loses its name to them.
			name: "peers without addresses",
			change: func(w *world) {
				w.home.Status.Peers = append([]network.Peer{
					{ID: "a", Name: "NAS"},
					{ID: "b", Name: "laptop"},
					{ID: "c", Name: "relay"},
					{ID: "d", Name: "relay"},
				}, w.home.Status.Peers...)
				w.home.Status.Peers = append(w.home.Status.Peers,
					network.Peer{ID: "e", Name: "db"},
					network.Peer{ID: "f", Name: "nas", Addrs: addrs("100.64.0.1")},
				)
			},
			lookups: []lookup{
				{"nas.home", "A", ok, []string{"100.64.0.2"}},
				{"db.home", "A", ok, []string{"100.64.0.1"}},
				{"laptop.home", "A", ok, []string{"198.19.0.1"}},
				{"relay.home", "A", ok, nil},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			// Names with a dot are not hosts, wherever they come from.
			w.home.Status.Peers = append(w.home.Status.Peers, network.Peer{ID: "9", Name: "db.db", Addrs: addrs("100.64.0.2")})
			if tt.change != nil {
				tt.change(w)
			}
			s := w.server()
			for _, l := range tt.lookups {
				m := exchange(t, s, l.name, l.typ)
				var want []string
				for _, a := range l.want {
					want = append(want, l.name+" 5 A "+a)
				}
				if got := showAll(m.Answers); m.RCode != l.rcode || !slices.Equal(got, want) {
					t.Errorf("%s %s: %v %q, want %v %q", l.name, l.typ, m.RCode, got, l.rcode, want)
				}
				if l.typ == "A" {
					checkLookup(t, s.table, l.name, m)
				}
			}
		})
	}
}

// TestNotInSnapshot has a network that connected after the snapshot was made.
func TestNotInSnapshot(t *testing.T) {
	w := newWorld()
	w.home.Port = &router.Port{Name: "home"}
	s := NewServer(quiet)
	s.SetTable(NewTable(newWorld().snapshot(), []Net{w.home}))
	if m := exchange(t, s, "db.home", "A"); m.RCode != dnsmessage.RCodeServerFailure || len(m.Answers) > 0 {
		t.Errorf("db.home: %v %q", m.RCode, showAll(m.Answers))
	}
}
