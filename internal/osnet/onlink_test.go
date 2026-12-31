package osnet

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"testing"
)

func interfaceAddrs(t *testing.T, cidrs ...string) []net.Addr {
	t.Helper()
	var list []net.Addr
	for _, cidr := range cidrs {
		ip, n, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		list = append(list, n)
	}
	return list
}

func TestOnLink(t *testing.T) {
	ifaces := []net.Interface{
		{Index: 1, Flags: net.FlagUp | net.FlagLoopback},
		{Index: 2, Flags: net.FlagUp | net.FlagBroadcast},
		{Index: 3, Flags: net.FlagUp | net.FlagPointToPoint},
		{Index: 4},
		{Index: 5, Flags: net.FlagUp | net.FlagPointToPoint},
	}
	addrs := func(iface *net.Interface) ([]net.Addr, error) {
		switch iface.Index {
		case 2:
			return interfaceAddrs(t, "192.0.2.7/24", "10.1.3.4/16", "10.1.0.2/16",
				"169.254.1.1/16", "127.0.0.2/8", "192.0.2.12/32", "2001:db8::2/64"), nil
		case 5:
			return interfaceAddrs(t, "10.1.0.3/16", "10.2.1.1/31"), nil
		}
		t.Fatalf("queried excluded interface %d", iface.Index)
		return nil, nil
	}
	table := fakeTable{routes: []entry{on(prefix("10.2.1.0/31"), 5)}}
	want := []netip.Prefix{prefix("10.1.0.0/16"), prefix("10.2.1.0/31"), prefix("192.0.2.0/24")}
	if got, err := onLink(ifaces, 3, addrs, table.read); err != nil || !slices.Equal(got, want) {
		t.Errorf("onLink = %v, %v, want %v", got, err, want)
	}
	failed := errors.New("no addresses")
	if _, err := onLink(ifaces, 3, func(*net.Interface) ([]net.Addr, error) { return nil, failed }, table.read); !errors.Is(err, failed) {
		t.Errorf("address error = %v", err)
	}
}

func TestOnLinkPointToPoint(t *testing.T) {
	ifaces := []net.Interface{{Index: 2, Flags: net.FlagUp | net.FlagPointToPoint}}
	addrs := func(*net.Interface) ([]net.Addr, error) {
		return interfaceAddrs(t, "10.66.0.2/24"), nil
	}
	dst := prefix("10.66.0.0/24")
	for _, tc := range []struct {
		name  string
		route entry
		want  bool
	}{
		{"peer only", on(prefix("10.66.0.2/32"), 2), false},
		{"broader", on(prefix("10.0.0.0/8"), 2), false},
		{"narrower", on(prefix("10.66.0.0/25"), 2), false},
		{"other interface", on(dst, 3), false},
		{"scoped", entry{dst: dst, index: 2, scoped: true}, false},
		{"exact", on(dst, 2), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			table := fakeTable{routes: []entry{tc.route}}
			got, err := onLink(ifaces, 3, addrs, table.read)
			if err != nil || slices.Contains(got, dst) != tc.want {
				t.Fatalf("onLink = %v, %v, want %v present = %t", got, err, dst, tc.want)
			}
		})
	}
	failed := errors.New("read routes")
	table := fakeTable{readErr: failed}
	if _, err := onLink(ifaces, 3, addrs, table.read); !errors.Is(err, failed) {
		t.Errorf("route error = %v", err)
	}
}

func TestOnLinkRouteReads(t *testing.T) {
	ifaces := []net.Interface{
		{Index: 1, Flags: net.FlagUp | net.FlagBroadcast},
		{Index: 2, Flags: net.FlagUp | net.FlagPointToPoint},
		{Index: 3, Flags: net.FlagUp | net.FlagPointToPoint},
	}
	for _, tc := range []struct {
		name  string
		cidrs []string
		reads int
	}{
		{"no eligible addresses", []string{"10.67.0.1/32", "2001:db8::1/64", "169.254.1.1/16"}, 0},
		{"multiple candidates", []string{"10.67.0.1/8", "198.18.0.1/15"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addrs := func(iface *net.Interface) ([]net.Addr, error) {
				if iface.Index == 1 {
					return interfaceAddrs(t, "192.0.2.7/24"), nil
				}
				return interfaceAddrs(t, tc.cidrs...), nil
			}
			reads := 0
			got, err := onLink(ifaces, 4, addrs, func() ([]entry, error) {
				reads++
				return nil, nil
			})
			if err != nil || !slices.Equal(got, []netip.Prefix{prefix("192.0.2.0/24")}) || reads != tc.reads {
				t.Fatalf("onLink = %v, %v, route reads = %d, want only broadcast prefix and %d reads", got, err, reads, tc.reads)
			}
		})
	}
}
