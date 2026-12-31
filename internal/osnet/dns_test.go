package osnet

import (
	"log/slog"
	"maps"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestDNSDomains(t *testing.T) {
	label := strings.Repeat("a", 63)
	long := strings.Repeat(label+".", 3) + label[:61]
	for _, d := range []string{"home", "_a.b-c.0", "-", "_", "123", label, long} {
		if !validDomain(d) {
			t.Errorf("rejected %q", d)
		}
	}
	for _, d := range []string{"", ".", ".home", "home.", "a..b", "a b", "a\tb", "a\nquit", "a\rb",
		"a#b", "a/b", "a\\b", "a'b", "a\"b", "a*b", "\x00", "a\x1b", "\x7f", "\xff", "aü", "家", "HOME",
		label + "a", long + "a"} {
		if validDomain(d) {
			t.Errorf("accepted %q", d)
		}
	}
	got, err := checkedDomains([]string{"home", "bad\nquit", "home", "a.example"})
	if err == nil || !maps.Equal(got, domains{"home": true, "a.example": true}) {
		t.Errorf("mixed domains = %q, %v", slices.Sorted(maps.Keys(got)), err)
	}
}

// Where Polynet listens in these tests.
var dnsServer = netip.MustParseAddrPort("127.0.0.1:15353")

// Where the system looks for names without a dot in these tests.
const testSearch = "search.example"

func TestDNSCommands(t *testing.T) {
	add := domains{"home": true, "a.example": true, testSearch: true}
	remove := domains{"old": true}
	const want = `d.init
d.add ServerAddresses * 127.0.0.1
d.add ServerPort # 15353
d.add SupplementalMatchDomains * a.example
d.add SupplementalMatchDomainsNoSearch # 1
add State:/Network/Service/polynet-123-456-a.example/DNS temporary
d.init
d.add ServerAddresses * 127.0.0.1
d.add ServerPort # 15353
d.add SupplementalMatchDomains * home
d.add SupplementalMatchDomainsNoSearch # 1
add State:/Network/Service/polynet-123-456-home/DNS temporary
d.init
d.add ServerAddresses * 127.0.0.1
d.add ServerPort # 15353
d.add SupplementalMatchDomains * search.example
d.add SupplementalMatchDomainsNoSearch # 0
add State:/Network/Service/polynet-123-456-search.example/DNS temporary
remove State:/Network/Service/polynet-123-456-old/DNS
`
	if got := dnsCommands("polynet-123-456", dnsServer, testSearch, add, remove); got != want {
		t.Fatalf("unexpected scutil commands:\n%s", got)
	}
	if got := dnsCommands("polynet-123-456", dnsServer, "", nil, nil); got != "" {
		t.Fatalf("wrote %q for no changes", got)
	}
}

func FuzzDNSCommands(f *testing.F) {
	for _, d := range []string{"home", "_a.b-123", "a\nquit", "x *", "a\x00", "a..b", "家", strings.Repeat("a", 64)} {
		f.Add(d)
	}
	safe := regexp.MustCompile(`^[a-z0-9_-]{1,63}(\.[a-z0-9_-]{1,63})*$`)
	f.Fuzz(func(t *testing.T, d string) {
		checked, err := checkedDomains([]string{d})
		got := dnsCommands("polynet-1-2", dnsServer, "", checked, checked)
		if len(d) > 253 || !safe.MatchString(d) {
			if err == nil || got != "" {
				t.Fatalf("invalid domain generated %q, %v", got, err)
			}
			return
		}
		key := "State:/Network/Service/polynet-1-2-" + d + "/DNS"
		want := []string{
			"d.init", "d.add ServerAddresses * 127.0.0.1", "d.add ServerPort # 15353",
			"d.add SupplementalMatchDomains * " + d, "d.add SupplementalMatchDomainsNoSearch # 1",
			"add " + key + " temporary", "remove " + key, "",
		}
		if err != nil || !slices.Equal(strings.Split(got, "\n"), want) {
			t.Fatalf("unexpected commands %q, %v", got, err)
		}
	})
}

// Anonymized scutil --dns output, with unrelated resolvers omitted.
const dnsSample = `DNS configuration

resolver #1
  search domain[0] : lan.example
  nameserver[0] : 192.0.2.1
  if_index : 2 (en0)
  flags    : Request A records
  reach    : 0x00020002 (Reachable,Directly Reachable Address)

resolver #2
  domain   : home
  nameserver[0] : 127.0.0.1
  port     : 15353
  flags    : Supplemental, Request A records
  reach    : 0x00030002 (Reachable,Local Address,Directly Reachable Address)
  order    : 101400

resolver #3
  domain   : two.example
  nameserver[0] : 127.0.0.1
  nameserver[1] : 192.0.2.1
  port     : 15353
  flags    : Supplemental, Request A records
  reach    : 0x00000002 (Reachable)
  order    : 101600

resolver #4
  domain   : local
  options  : mdns
  timeout  : 5
  flags    : Request A records
  reach    : 0x00000000 (Not Reachable)
  order    : 300000

resolver #5
  domain   : HOME.
  nameserver[0] : 127.0.0.1
  flags    : Request A records
  reach    : 0x00000002 (Reachable)

DNS configuration (for scoped queries)

resolver #1
  domain   : scoped.example
  nameserver[0] : 192.0.2.1
  if_index : 2 (en0)
  flags    : Scoped, Request A records
  reach    : 0x00020002 (Reachable,Directly Reachable Address)
`

func TestParseDNS(t *testing.T) {
	want := dnsConfig{
		"home":        {{server: dnsServer, order: 101400}, {server: netip.MustParseAddrPort("127.0.0.1:53")}},
		"two.example": {{order: 101600}},
		"local":       {{order: 300000}},
	}
	if got := parseDNS(dnsSample); !reflect.DeepEqual(got, want) {
		t.Fatalf("resolvers = %v, want %v", got, want)
	}
}

// Changes of our own entries must not look like someone else's.
func TestOthersDNS(t *testing.T) {
	ours := func(a netip.AddrPort) bool { return a == dnsServer }
	base := othersDNS(dnsSample, ours, testSearch)
	if strings.Contains(base, "101400") || strings.Contains(base, " home\n") {
		t.Fatalf("kept our entry:\n%s", base)
	}
	if got := strings.Count(base, "domain  "); got != 4 {
		t.Fatalf("%d domains left, want those of the 4 others:\n%s", got, base)
	}
	own := dnsSample[strings.Index(dnsSample, "resolver #2"):strings.Index(dnsSample, "resolver #3")]
	for _, tc := range []struct {
		name, old, new string
		same           bool
	}{
		{"our entry removed", own, "", true},
		{"another entry of ours", own, own + strings.Replace(own, ": home", ": corp", 1), true},
		{"numbers", "resolver #5", "resolver #7", true},
		{"orders", "101600", "101800", true},
		{"reachability", "0x00000000 (Not Reachable)", "0x00000002 (Reachable)", true},
		{"default server", "192.0.2.1\n  if_index : 2 (en0)\n  flags    : Request", "192.0.2.2\n  if_index : 2 (en0)\n  flags    : Request", false},
		{"search domain", "lan.example", "wifi.example", false},
		{"another search domain", "  search domain[0]", "  search domain[0] : other.example\n  search domain[1]", false},
		{"our search domain", "  search domain[0]", "  search domain[0] : " + testSearch + "\n  search domain[1]", true},
		{"port of an entry at our address", "domain   : HOME.\n", "domain   : HOME.\n  port     : 5354\n", false},
		{"entry at our address removed", dnsSample[strings.Index(dnsSample, "resolver #5"):strings.Index(dnsSample, scopedDNS)], "", false},
		{"scoped", "scoped.example", "other.example", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := strings.Replace(dnsSample, tc.old, tc.new, 1)
			if changed == dnsSample {
				t.Fatal("the sample does not have that")
			}
			if got := othersDNS(changed, ours, testSearch); (got == base) != tc.same {
				t.Errorf("same = %t, want %t:\n%s", got == base, tc.same, got)
			}
		})
	}
}

func TestDNSChanges(t *testing.T) {
	c := parseDNS(dnsSample)
	c["other"] = []resolver{{server: dnsServer}}
	// Entries for another port are wrong.
	c["moved"] = []resolver{{server: netip.MustParseAddrPort("127.0.0.1:15354")}}
	owned := domains{"home": true, "lost": true, "moved": true, "old": true}
	want := domains{"home": true, "lost": true, "moved": true, "new": true}
	add, remove := c.changes(dnsServer, owned, want)
	if !maps.Equal(add, domains{"lost": true, "moved": true, "new": true}) || !maps.Equal(remove, domains{"old": true}) {
		t.Fatalf("add = %v, remove = %v", add, remove)
	}
	if c.matches(dnsServer, want, remove) {
		t.Fatal("accepted missing domains")
	}
	for d := range add {
		c[d] = []resolver{{server: dnsServer}}
	}
	c["old"] = []resolver{{server: dnsServer}}
	if c.matches(dnsServer, want, remove) {
		t.Fatal("accepted pending withdrawal")
	}
	delete(c, "old")
	if !c.matches(dnsServer, want, remove) {
		t.Fatal("rejected active configuration")
	}
	if a, r := c.changes(dnsServer, want, want); len(a)+len(r) != 0 {
		t.Fatalf("unnecessary changes: %v, %v", a, r)
	}
}

func TestDNSTaken(t *testing.T) {
	ours := resolver{server: dnsServer, order: 100}
	other := resolver{server: netip.MustParseAddrPort("192.0.2.1:53"), order: 200}
	c := parseDNS(dnsSample)
	c["corp"] = []resolver{other, ours}
	c["a.corp"] = []resolver{other}
	c["team.example"] = []resolver{ours}
	c["example"] = []resolver{other}
	c["alpha"] = []resolver{ours, {server: other.server, order: 90}}
	c["tie"] = []resolver{ours, {server: other.server, order: 100}}
	want := domains{"corp": true, "home": true, "team.example": true, "alpha": true, "tie": true}
	if got := c.taken(dnsServer, want, slog.Default()); !slices.Equal(got, []string{"alpha", "home"}) {
		t.Fatalf("taken = %v", got)
	}
}
