package router

import (
	"net/netip"
	"slices"
	"testing"
)

func addr(s string) netip.Addr { return netip.MustParseAddr(s) }

func prefix(s string) netip.Prefix { return netip.MustParsePrefix(s) }

func host(remote, local string) Range {
	return Range{Remote: netip.PrefixFrom(addr(remote), addr(remote).BitLen()), Local: netip.PrefixFrom(addr(local), addr(local).BitLen())}
}

// sameAddrs compares ranges without what explains them, which TestExplain
// checks.
func sameAddrs(a, b Range) bool { return a.Remote == b.Remote && a.Local == b.Local }

// tables is a Snapshot's input with the local address 198.19.0.1.
func tables(members ...Member) Tables {
	return Tables{Local: testLocal, Fakeips: testFakeips, Members: members}
}

func TestSnapshot(t *testing.T) {
	home, lab, gone := &Port{Name: "home"}, &Port{Name: "lab"}, &Port{Name: "gone"}
	s := NewSnapshot(tables([]Member{
		{Port: home, Self: addr("100.64.0.9"), Ranges: []Range{
			host("100.64.0.2", "100.64.0.2"),
			host("100.64.0.3", "100.64.0.3"),
			host("100.64.0.4", "100.64.0.4"),
		}},
		{Port: lab, Self: addr("100.64.0.2"), Ranges: []Range{
			host("100.64.0.3", "198.19.1.0"), // the same address as home's peer
		}},
	}...))

	if got := s.Local(); got != addr("198.19.0.1").As4() {
		t.Errorf("Local() = %v", got)
	}

	for _, tt := range []struct {
		dst  string
		want Target
	}{
		{"100.64.0.3", Target{Port: home, Self: addr("100.64.0.9").As4(), Remote: addr("100.64.0.3").As4()}},
		{"198.19.1.0", Target{Port: lab, Self: addr("100.64.0.2").As4(), Remote: addr("100.64.0.3").As4()}},
	} {
		if got, ok := s.Target(addr(tt.dst).As4()); !ok || got != tt.want {
			t.Errorf("Target(%s) = %v, %v; want %v", tt.dst, got, ok, tt.want)
		}
	}
	// This device's own addresses and strangers belong to no network.
	for _, dst := range []string{"100.64.0.9", "198.19.0.1", "8.8.8.8"} {
		if got, ok := s.Target(addr(dst).As4()); ok {
			t.Errorf("Target(%s) = %v, want none", dst, got)
		}
	}

	n := s.Net(lab)
	if n.Self() != addr("100.64.0.2").As4() {
		t.Errorf("lab: Self() = %v", n.Self())
	}
	if got, ok := n.Local(addr("100.64.0.3").As4()); !ok || got != addr("198.19.1.0").As4() {
		t.Errorf("lab: Local(100.64.0.3) = %v, %v", got, ok)
	}
	// home's peer is not lab's: a packet from it through lab is forged.
	if got, ok := n.Local(addr("100.64.0.4").As4()); ok {
		t.Errorf("lab: Local(100.64.0.4) = %v, want none", got)
	}
	if s.Net(gone) != nil {
		t.Error("a port that is not in the snapshot has a Net")
	}

	want := []netip.Prefix{
		prefix("100.64.0.2/31"),
		prefix("100.64.0.4/32"),
		testFakeips,
	}
	if got := s.Routes(); !slices.Equal(got, want) {
		t.Errorf("Routes() = %v, want %v", got, want)
	}
}

// TestRouted checks that Routed agrees with Routes.
func TestRouted(t *testing.T) {
	in := tables(Member{Port: &Port{Name: "home"}, Self: addr("100.64.0.9"), Ranges: []Range{
		host("100.64.0.1", "100.64.0.1"),
		host("100.64.0.2", "198.19.1.0"),
		{Remote: prefix("10.0.0.0/16"), Local: prefix("10.0.0.0/16")},
		{Remote: prefix("10.1.0.0/16")}, // cannot be reached
	}})
	in.LAN = []netip.Prefix{prefix("10.0.5.0/24")}
	s := NewSnapshot(in)
	for a, want := range map[string]bool{
		"100.64.0.1":        true,
		"100.64.0.2":        false, // only its fake IP is
		"10.0.4.255":        true,
		"10.0.5.0":          false, // on the LAN
		"10.0.5.255":        false,
		"10.0.6.0":          true,
		"10.1.0.1":          false,
		"198.19.0.1":        true, // this device
		"198.19.1.0":        true,
		"198.19.63.255":     true, // nobody has it yet
		"198.19.64.0":       false,
		"192.0.2.1":         false,
		"::ffff:100.64.0.1": false,
		"fd7a::1":           false,
	} {
		if got := s.Routed(addr(a)); got != want {
			t.Errorf("Routed(%s) = %v, want %v", a, got, want)
		}
		if routes := slices.ContainsFunc(s.Routes(), func(p netip.Prefix) bool { return p.Contains(addr(a)) }); routes != want {
			t.Errorf("%s is in Routes(): %v, want %v", a, routes, want)
		}
	}
	if s.Routed(netip.Addr{}) {
		t.Error("the zero address is routed")
	}
}

func TestEmptySnapshot(t *testing.T) {
	s := NewSnapshot(tables())
	if r := s.Routes(); !slices.Equal(r, []netip.Prefix{testFakeips}) {
		t.Errorf("Routes() = %v, want only the fake IP range", r)
	}
	if _, ok := s.Target(addr("100.64.0.1").As4()); ok {
		t.Error("an empty snapshot has a target")
	}
}

// TestSnapshotRanges has two networks with overlapping subnets, and a LAN
// inside one of them.
func TestSnapshotRanges(t *testing.T) {
	home, corp := &Port{Name: "home"}, &Port{Name: "corp"}
	tb := tables(
		Member{Port: home, Self: addr("100.64.0.9"), Ranges: []Range{
			host("100.64.0.1", "100.64.0.1"),
			{Remote: prefix("10.0.5.0/24"), Local: prefix("10.0.5.0/24")},
		}},
		Member{Port: corp, Self: addr("100.64.0.8"), Ranges: []Range{
			host("100.64.0.1", "198.19.1.0"),
			{Remote: prefix("10.0.0.0/16"), Local: prefix("10.0.0.0/16")},
			{Remote: prefix("10.0.5.0/24"), Local: prefix("198.19.63.0/24")},
			{Remote: prefix("10.0.7.0/24"), Local: prefix("198.19.62.0/24")}, // the LAN
			{Remote: prefix("10.0.9.0/30")},                                  // no room
		}},
	)
	tb.LAN = []netip.Prefix{prefix("10.0.7.0/24"), prefix("192.168.1.0/24")}
	s := NewSnapshot(tb)

	for _, tt := range []struct {
		local  string
		port   *Port
		remote string
	}{
		{"10.0.5.20", home, "10.0.5.20"},
		{"198.19.63.20", corp, "10.0.5.20"},
		{"10.0.4.255", corp, "10.0.4.255"},
		{"198.19.62.1", corp, "10.0.7.1"},
		{"198.19.1.0", corp, "100.64.0.1"},
		// Inside corp's /16, but not at these addresses on this device.
		{"10.0.7.1", nil, ""},
		{"10.0.9.1", nil, ""},
		{"198.19.1.1", nil, ""}, // a fake IP nobody has
	} {
		got, ok := s.Target(addr(tt.local).As4())
		if ok != (tt.port != nil) || got.Port != tt.port || ok && got.Remote != addr(tt.remote).As4() {
			t.Errorf("Target(%s) = %+v, %v; want %s in %+v", tt.local, got, ok, tt.remote, tt.port)
		}
		if !ok {
			continue
		}
		if back, ok := s.Net(tt.port).Local(addr(tt.remote).As4()); !ok || back != addr(tt.local).As4() {
			t.Errorf("%s: Local(%s) = %v, %v; want %s", tt.port.Name, tt.remote, back, ok, tt.local)
		}
	}
	for _, forged := range []string{"10.0.4.1", "10.1.0.0", "100.64.0.9"} {
		if got, ok := s.Net(home).Local(addr(forged).As4()); ok {
			t.Errorf("home: Local(%s) = %v, want none", forged, got)
		}
	}
	if got, ok := s.Net(corp).Local(addr("10.0.9.1").As4()); ok {
		t.Errorf("corp: Local(10.0.9.1) = %v, want none", got)
	}

	for _, tt := range []struct {
		port       *Port
		addr, want string // "" if the address must not be used
	}{
		{home, "100.64.0.1", "100.64.0.1"},
		{corp, "100.64.0.1", "198.19.1.0"},
		{corp, "10.0.5.20", "198.19.63.20"},
		{corp, "10.0.7.1", "198.19.62.1"},
		{corp, "10.0.9.1", ""},
		{corp, "100.64.0.8", "198.19.0.1"},   // this device
		{home, "10.0.4.1", ""},               // only corp has it
		{home, "198.19.63.20", ""},           // only means something here
		{home, "198.19.40.1", ""},            // in the fake IP range
		{home, "203.0.113.5", "203.0.113.5"}, // on the internet
		{home, "192.168.1.5", "192.168.1.5"}, // on the LAN
		{home, "fd7a::1", ""},
	} {
		got, ok := s.Answer(tt.port, addr(tt.addr))
		if ok != (tt.want != "") || ok && got != addr(tt.want) {
			t.Errorf("Answer(%s, %s) = %v, %v; want %q", tt.port.Name, tt.addr, got, ok, tt.want)
		}
	}

	for a, want := range map[string][]Place{
		"100.64.0.1":   {{home, addr("100.64.0.1"), addr("100.64.0.1")}, {corp, addr("100.64.0.1"), addr("198.19.1.0")}},
		"198.19.63.20": {{corp, addr("10.0.5.20"), addr("198.19.63.20")}},
		"10.0.7.1":     {{corp, addr("10.0.7.1"), addr("198.19.62.1")}},
		"10.0.9.1":     {{corp, addr("10.0.9.1"), netip.Addr{}}},
		"203.0.113.5":  nil,
	} {
		if got := s.Places(addr(a)); !slices.Equal(got, want) {
			t.Errorf("Places(%s) = %v, want %v", a, got, want)
		}
	}
	if got, want := s.Changed(corp), []Range{tb.Members[1].Ranges[0], tb.Members[1].Ranges[2], tb.Members[1].Ranges[3], tb.Members[1].Ranges[4]}; !slices.EqualFunc(got, want, sameAddrs) {
		t.Errorf("Changed(corp) = %v, want %v", got, want)
	}
	if got := s.Changed(home); got != nil {
		t.Errorf("Changed(home) = %v, want none", got)
	}

	// The /16 without the LAN's /24 in it.
	want := []netip.Prefix{
		prefix("10.0.0.0/22"), prefix("10.0.4.0/23"), prefix("10.0.6.0/24"), prefix("10.0.8.0/21"),
		prefix("10.0.16.0/20"), prefix("10.0.32.0/19"), prefix("10.0.64.0/18"), prefix("10.0.128.0/17"),
		prefix("100.64.0.1/32"), testFakeips,
	}
	if got := s.Routes(); !slices.Equal(got, want) {
		t.Errorf("Routes() = %v, want %v", got, want)
	}
}

func TestSnapshotPanics(t *testing.T) {
	a, b := &Port{Name: "a"}, &Port{Name: "b"}
	self := addr("100.64.0.9")
	for name, members := range map[string][]Member{
		"local address twice": {
			{Port: a, Self: self, Ranges: []Range{host("100.64.0.1", "100.64.0.1")}},
			{Port: b, Self: self, Ranges: []Range{host("100.64.0.1", "100.64.0.1")}},
		},
		"remote address twice": {
			{Port: a, Self: self, Ranges: []Range{host("100.64.0.1", "100.64.0.1"), host("100.64.0.1", "198.19.1.0")}},
		},
		"different lengths": {
			{Port: a, Self: self, Ranges: []Range{{Remote: prefix("10.0.0.0/24"), Local: prefix("198.19.32.0/25")}}},
		},
		"port twice": {{Port: a, Self: self}, {Port: a, Self: self}},
		"IPv6":       {{Port: a, Self: self, Ranges: []Range{host("fd7a::1", "fd7a::1")}}},
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("NewSnapshot did not panic")
				}
			}()
			NewSnapshot(tables(members...))
		})
	}
}

func TestCounters(t *testing.T) {
	var c Counters
	if d := c.Dropped(); len(d) != 0 {
		t.Errorf("Dropped() = %v, want none", d)
	}
	seen := make(map[string]bool)
	for r := range dropReasons {
		if s := r.String(); s == "unknown" || seen[s] {
			t.Errorf("reason %d is called %q", r, s)
		} else {
			seen[s] = true
		}
		c.Drop(r)
	}
	c.Drop(DropNoRoute)
	d := c.Dropped()
	if len(d) != int(dropReasons) || d["no_route"] != 2 || d["queue_full"] != 1 {
		t.Errorf("Dropped() = %v", d)
	}
}

func TestOwns(t *testing.T) {
	a, b := &Port{Name: "a"}, &Port{Name: "b"}
	s := NewSnapshot(tables(
		Member{Port: a, Self: addr("10.1.0.1"), Ranges: []Range{{Remote: prefix("192.168.1.0/24"), Local: prefix("192.168.1.0/24")}}},
		Member{Port: b, Self: addr("10.2.0.1"), Ranges: []Range{{Remote: prefix("192.168.1.0/24"), Local: prefix("198.19.63.0/24")}}},
	))
	for _, tt := range []struct {
		addr string
		want *Port
	}{
		{"192.168.1.10", a},
		{"198.19.63.10", b}, // what b's 192.168.1.10 is here
		{"192.168.2.10", nil},
		{"fd00::1", nil},
	} {
		// The last one is a after a restart, before there is a new snapshot.
		for _, p := range []*Port{a, b, {Name: "a"}} {
			if got := s.Owns(p, addr(tt.addr)); got != (tt.want != nil && p.Name == tt.want.Name) {
				t.Errorf("Owns(%s, %s) = %v", p.Name, tt.addr, got)
			}
		}
	}
}

// TestNowhere checks that nothing gets the address that leads nowhere, not even
// when there is no room for all in the smallest range.
func TestNowhere(t *testing.T) {
	var hosts []string
	for i := range 256 {
		hosts = append(hosts, netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}), 32).String())
	}
	q := request(advertised(hosts...), advertised(hosts...))
	q.Fakeips = prefix("198.19.0.0/24")
	q.Memory = &Memory{Fakeips: q.Fakeips, Mappings: []Mapping{{Network: "b", Remote: prefix("10.0.0.0/32"), Local: prefix("198.19.0.2/32")}}}
	res := Compute(q)
	if len(res.Problems) == 0 {
		t.Fatal("there was room for everything")
	}
	a, ok := res.Snapshot.Nowhere()
	if !ok || a != addr("198.19.0.2").As4() {
		t.Fatalf("Nowhere() = %v, %v", a, ok)
	}
	if got, ok := res.Snapshot.Target(a); ok {
		t.Errorf("Nowhere leads to %v", got)
	}
	if !res.Snapshot.Routed(netip.AddrFrom4(a)) {
		t.Error("the system does not send packets to Nowhere to Polynet")
	}

	if a, ok := NewSnapshot(Tables{Local: testLocal}).Nowhere(); ok {
		t.Errorf("Nowhere() = %v without a range", a)
	}
}
