package easytier

import (
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/network"
)

func TestLabel(t *testing.T) {
	long := strings.Repeat("a", 63)
	for _, tt := range []struct{ hostname, want string }{
		{"nas", "nas"},
		{"My NAS", "my-nas"},
		{"NAS.local", "nas"},
		{"nas.", "nas"},
		{".nas", ""},
		{"a  b\t\u4e66\u623fc", "a-b-c"},
		{"a--b", "a--b"},
		{"a -b", "a--b"},
		{"-_-nas-_-", "nas"},
		{"7", "7"},
		{"\u4e66\u623f", ""},
		{"", ""},
		{"-", ""},
		{"\u212aelvin", "elvin"}, // the Kelvin sign, whose lower case is an ASCII k
		{"a\x00\x1b[2Jb", "a-2jb"},
		{"a\xff\xfeb", "a-b"},
		{long, long},
		{long + "b", long},
		{long[:62] + "-b", long[:62]},
		{" " + long, long},
		{strings.Repeat("\u4e66", 10000) + "a", "a"},
	} {
		if got := label(tt.hostname); got != tt.want {
			t.Errorf("label(%.80q) = %q, want %q", tt.hostname, got, tt.want)
		}
	}
}

// device returns a peer as EasyTier lists it. An empty addr is for one
// without an address.
func device(id, hostname, addr string) network.Peer {
	p := network.Peer{ID: id, Name: hostname, Online: true, Path: network.PathDirect}
	if addr != "" {
		p.Addrs = []netip.Addr{netip.MustParseAddr(addr)}
	}
	return p
}

func TestNamed(t *testing.T) {
	const (
		a7 = "10.144.144.7"
		a8 = "10.144.144.8"
		a9 = "10.144.144.9"
	)
	prefix := netip.MustParsePrefix("10.144.144.5/24")
	long := strings.Repeat("a", 63)
	type hosts [][2]string // hostname and address
	for _, tt := range []struct {
		name  string
		self  string
		hosts hosts
		want  []string // in the same order
	}{
		{"different names", "mac", hosts{{"nas", a7}, {"My PC", a8}}, []string{"nas", "my-pc"}},
		{"the same name twice", "mac", hosts{{"ubuntu", a7}, {"ubuntu", a8}, {"nas", a9}},
			[]string{"ubuntu-10-144-144-7", "ubuntu-10-144-144-8", "nas"}},
		{"the same only as a label", "mac", hosts{{"My NAS", a7}, {"my_nas.local", a8}},
			[]string{"my-nas-10-144-144-7", "my-nas-10-144-144-8"}},
		{"nothing usable", "mac", hosts{{"\u4e66\u623f", a7}, {"\u5ba2\u5385", a8}}, []string{"10-144-144-7", "10-144-144-8"}},

		{"like this device", "mac", hosts{{"mac", a7}}, []string{"mac-10-144-144-7"}},
		{"like this device but for the case", "MacBook", hosts{{"MACBOOK.local", a7}},
			[]string{"macbook-10-144-144-7"}},

		// A device that has restarted is still listed under its old ID.
		{"the same address twice", "mac", hosts{{"nas", a7}, {"nas", a7}}, []string{"nas", "nas"}},
		{"the same address twice, and the name", "mac", hosts{{"nas", a7}, {"nas", a8}, {"nas", a7}},
			[]string{"nas-10-144-144-7", "nas-10-144-144-8", "nas-10-144-144-7"}},
		{"renamed", "mac", hosts{{"old", a7}, {"new", a7}, {"old", a8}}, []string{"new", "new", "old"}},
		{"renamed from nothing usable", "mac", hosts{{"\u4e66\u623f", a7}, {"nas", a7}}, []string{"nas", "nas"}},

		{"a hostname that is another's name", "mac", hosts{{"ubuntu", a7}, {"ubuntu", a8}, {"ubuntu-10-144-144-7", a9}},
			[]string{"ubuntu-10-144-144-7", "ubuntu-10-144-144-8", "ubuntu-10-144-144-7-10-144-144-9"}},
		{"a hostname that is another's address", "mac", hosts{{"\u4e66\u623f", a7}, {"10-144-144-7", a8}},
			[]string{"10-144-144-7", "10-144-144-7-10-144-144-8"}},
		{"a hostname that is its own name", "mac", hosts{{"ubuntu", a8}, {"ubuntu", a7}, {"ubuntu-10-144-144-9", a9}},
			[]string{"ubuntu-10-144-144-8", "ubuntu-10-144-144-7", "ubuntu-10-144-144-9"}},
		{"a hostname with an address that nobody has", "mac", hosts{{"ubuntu-10-144-144-7", a9}, {"10-144-144-8", a8}, {"NAS-10-144-144-7", a7}},
			[]string{"ubuntu-10-144-144-7-10-144-144-9", "10-144-144-8", "nas-10-144-144-7"}},
		{"a hostname that is an address that nobody has", "mac", hosts{{"10-144-144-7", a9}}, []string{"10-144-144-7-10-144-144-9"}},
		{"a hostname with another's address, but only once it is cut", "mac", hosts{{long[:50] + "-10-144-144-79", a9}},
			[]string{long[:50] + "-10-144-144-9"}},
		{"two hostnames with the same address", "mac", hosts{{"ubuntu-10-144-144-7", a7}, {"ubuntu-10-144-144-7", a8}},
			[]string{"ubuntu-10-144-144-7", "ubuntu-10-144-144-7-10-144-144-8"}},
		{"like this device, with its own address", "ubuntu-10-144-144-7", hosts{{"ubuntu-10-144-144-7", a7}},
			[]string{"ubuntu-10-144-144-7-10-144-144-7"}},

		// Cloud servers are often called like this.
		{"a hostname with an address from elsewhere", "mac", hosts{{"ip-172-31-5-6", a7}, {"172-31-5-7", a8}},
			[]string{"ip-172-31-5-6", "172-31-5-7"}},
		{"a hostname with nearly an address", "mac", hosts{{"144-144-7", a8}, {"ubuntu-10-144-144-07", a9}, {"ubuntu10-144-144-7", a7}},
			[]string{"144-144-7", "ubuntu-10-144-144-07", "ubuntu10-144-144-7"}},
		{"devices with addresses from elsewhere", "mac", hosts{{"ubuntu", "172.31.5.6"}, {"ubuntu", a7}, {"ubuntu-172-31-5-6", a8}},
			[]string{"ubuntu-172-31-5-6", "ubuntu-10-144-144-7", "ubuntu-172-31-5-6-10-144-144-8"}},

		{"a chain of them", "mac", hosts{{"mac", a7}, {"mac-10-144-144-7", a8}, {"mac-10-144-144-7-10-144-144-8", a9}},
			[]string{"mac-10-144-144-7", "mac-10-144-144-7-10-144-144-8", "mac-10-144-144-7-10-144-144-8-10-144-144-9"}},

		{"this device has the name with the address", "ubuntu-10-144-144-7", hosts{{"ubuntu", a7}, {"ubuntu", a8}},
			[]string{"10-144-144-7", "ubuntu-10-144-144-8"}},
		{"this device has the address as its name", "10-144-144-7", hosts{{"\u4e66\u623f", a7}, {"\u5ba2\u5385", a8}},
			[]string{"10-144-144-7-10-144-144-7", "10-144-144-8"}},

		{"too long", "mac", hosts{{long + "b", a7}}, []string{long}},
		{"too long and the same", "mac", hosts{{long + "b", a7}, {long + "c", "10.144.144.100"}},
			[]string{long[:50] + "-10-144-144-7", long[:48] + "-10-144-144-100"}},
		{"cut at a dash", "mac", hosts{{long[:49] + "-bcdefghijklmno", a7}, {long[:49] + "-bcdefghijklmno", a8}},
			[]string{long[:49] + "-10-144-144-7", long[:49] + "-10-144-144-8"}},

		{"without an address", "mac", hosts{{"nas", ""}, {"nas", a7}, {"My Relay", ""}, {"mac", ""}, {"My Relay", ""}},
			[]string{"nas", "nas", "My Relay", "mac", "My Relay"}},
		{"nobody", "mac", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var peers []network.Peer
			want := make(map[string]string) // by ID
			for i, h := range tt.hosts {
				id := strconv.Itoa(i)
				peers = append(peers, device(id, h[0], h[1]))
				want[id] = tt.want[i]
			}
			before := slices.Clone(peers)
			// In any order.
			for range max(1, len(peers)) {
				got := named(peers, tt.self, prefix)
				if len(got) != len(peers) {
					t.Fatalf("%d peers became %d", len(peers), len(got))
				}
				for _, p := range got {
					if p.Name != want[p.ID] {
						t.Errorf("%q at %v is called %q, want %q", tt.hosts[atoi(p.ID)][0], p.Addrs, p.Name, want[p.ID])
					}
				}
				if len(peers) > 0 {
					peers = append(peers[1:], peers[0])
				}
			}
			if !slices.EqualFunc(peers, before, peerEqual) {
				t.Error("named changed its argument")
			}
		})
	}
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func TestNamedSorts(t *testing.T) {
	got := named([]network.Peer{
		device("30", "relay", ""), device("20", "b", "10.144.0.3"), device("10", "b", "10.144.0.3"), device("40", "A", "10.144.0.4"),
	}, "mac", netip.MustParsePrefix("10.144.0.1/24"))
	var order []string
	for _, p := range got {
		order = append(order, p.Name+" "+p.ID)
	}
	if want := []string{"a 40", "b 10", "b 20", "relay 30"}; !slices.Equal(order, want) {
		t.Errorf("got %q, want %q", order, want)
	}
}

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// addressEnd matches a name that is or ends with four numbers.
var addressEnd = regexp.MustCompile(`^(?:.*-)?(\d+-\d+-\d+-\d+)$`)

// FuzzNamed makes devices from script, two bytes for each. Their hostnames
// are a, b or this device's name, as they are or with some address behind
// them, to have names that clash. Most addresses are in the network's range.
func FuzzNamed(f *testing.F) {
	f.Add("ubuntu", "nas", "mac", []byte("\x00\x07\x00\x08\x74\x09\x01\x0a"))
	f.Add("My NAS", "\u4e66\u623f", "Mac", []byte("\x01\x07\x01\x08\x74\x09\x02\x01\x0a\x01"))
	f.Add("mac", "", "mac-10-144-144-7", []byte("\x00\x07\x74\x08\x84\x09\x01\x07\x02\x07"))
	f.Add("mac", "", "mac-10-144-144-7", []byte("\x00\x07\x00\x08"))
	f.Add(strings.Repeat("a", 70), strings.Repeat("a", 49)+"-"+strings.Repeat("b", 20), "10-144-144-7", []byte("\x00\x07\x00\x08\x01\x09\x01\x0a\x03\x07"))
	f.Add("a\x00\x1b[2J", "\xff\xfe", strings.Repeat("a", 47)+"-10-144-144-7", []byte("\x00\x07\x01\x08\x00\x17\x74\x09"))
	f.Add("ubuntu", "ip", "mac", []byte("\x74\x09\x75\x29\x00\x47\x00\x08\x74\x2a"))
	f.Fuzz(func(t *testing.T, a, b, self string, script []byte) {
		prefix := netip.MustParsePrefix("10.144.144.5/24")
		var peers []network.Peer
		for i := 0; i+1 < len(script) && i < 128; i += 2 {
			x, y := script[i], script[i+1]
			hostname := []string{a, b, self, ""}[x&3]
			if x&4 != 0 {
				net := "10-144-144"
				if y&0x20 != 0 {
					net = "172-31-5"
				}
				hostname += fmt.Sprintf("-%s-%d", net, x>>4)
			}
			if x&8 != 0 {
				hostname = strings.ToUpper(hostname)
			}
			addr := fmt.Sprintf("10.144.144.%d", y&15)
			if y&0x40 != 0 {
				addr = fmt.Sprintf("172.31.5.%d", y&15)
			}
			if y&0x80 != 0 {
				addr = ""
			}
			peers = append(peers, device(strconv.Itoa(i), hostname, addr))
		}
		hostnames := make(map[string]string)
		labels := make(map[netip.Addr][]string) // more than one if a device is listed with several hostnames
		for _, p := range peers {
			hostnames[p.ID] = p.Name
			if len(p.Addrs) > 0 {
				labels[p.Addrs[0]] = append(labels[p.Addrs[0]], label(p.Name))
			}
		}

		got := named(peers, self, prefix)
		owner := make(map[string]netip.Addr)
		name := make(map[netip.Addr]string)
		for _, p := range got {
			if len(p.Addrs) == 0 {
				if p.Name != hostnames[p.ID] {
					t.Errorf("%q without an address is called %q", hostnames[p.ID], p.Name)
				}
				continue
			}
			addr := p.Addrs[0]
			if !dnsLabel.MatchString(p.Name) {
				t.Errorf("%q is not a DNS label", p.Name)
			}
			if strings.EqualFold(p.Name, self) {
				t.Errorf("%v has this device's name %q", addr, self)
			}
			if o, ok := owner[p.Name]; ok && o != addr {
				t.Errorf("%v and %v are both called %q", o, addr, p.Name)
			}
			owner[p.Name] = addr
			if n, ok := name[addr]; ok && n != p.Name {
				t.Errorf("%v is called both %q and %q", addr, n, p.Name)
			}
			name[addr] = p.Name
			if end := addressIn(p.Name); end == addr {
				continue
			} else if prefix.Contains(end) {
				t.Errorf("%v is called %q", addr, p.Name)
			}
			if !slices.Contains(labels[addr], p.Name) {
				t.Errorf("%v is called %q, but its labels are %q", addr, p.Name, labels[addr])
			}
			for other, ls := range labels {
				if ls = slices.Compact(slices.Clone(ls)); other != addr && len(ls) == 1 && ls[0] == p.Name {
					t.Errorf("%v is called %q, which is also the label of %v", addr, p.Name, other)
				}
			}
		}

		// Whichever device goes, no name with an address goes to another one.
		for gone := range labels {
			rest := slices.DeleteFunc(slices.Clone(peers), func(p network.Peer) bool { return slices.Contains(p.Addrs, gone) })
			for _, p := range named(rest, self, prefix) {
				if len(p.Addrs) == 0 || !prefix.Contains(addressIn(p.Name)) {
					continue
				}
				if o, ok := owner[p.Name]; ok && o != p.Addrs[0] {
					t.Errorf("without %v, %q is no longer %v but %v", gone, p.Name, o, p.Addrs[0])
				}
			}
		}

		slices.Reverse(peers)
		if again := named(peers, self, prefix); !slices.EqualFunc(got, again, peerEqual) {
			t.Errorf("another order gives other names:\n%v\n%v", got, again)
		}
	})
}

// addressIn returns the address at the end of name, or the zero Addr.
func addressIn(name string) netip.Addr {
	m := addressEnd.FindStringSubmatch(name)
	if m == nil {
		return netip.Addr{}
	}
	a, _ := netip.ParseAddr(strings.ReplaceAll(m[1], "-", "."))
	return a
}
