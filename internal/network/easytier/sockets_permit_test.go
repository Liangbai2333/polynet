package easytier

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/easytier/easytier/easytier-go/platform"
)

// fakeSystem is a System that remembers what it was told.
type fakeSystem struct {
	physical int
	calls    []nodeAddrs // of PermitOwn
	err      error
}

func (s *fakeSystem) PhysicalInterface() int { return s.physical }

func (s *fakeSystem) PermitOwn(tcp, udp []netip.AddrPort) error {
	s.calls = append(s.calls, nodeAddrs{slices.Clone(tcp), slices.Clone(udp)})
	return s.err
}

// TestPermitNodes checks which addresses this process may connect to through the
// TUN: the configured nodes with a private address, each for its transport and
// port, from before the core can connect until the network is removed.
func TestPermitNodes(t *testing.T) {
	system := &fakeSystem{}
	s := newSockets(system)
	addrs := func(ss ...string) (list []netip.AddrPort) {
		for _, a := range ss {
			list = append(list, netip.MustParseAddrPort(a))
		}
		return list
	}
	// check compares the calls since the last check.
	check := func(what string, want ...nodeAddrs) {
		t.Helper()
		if !reflect.DeepEqual(system.calls, want) {
			t.Errorf("%s: permitted %v, want %v", what, system.calls, want)
		}
		system.calls = nil
	}
	resolve := func(mark uint32, host string, ips ...string) {
		t.Helper()
		s.lookupIP = func(context.Context, platform.DNSQuery) ([]netip.Addr, error) {
			var list []netip.Addr
			for _, ip := range ips {
				list = append(list, netip.MustParseAddr(ip))
			}
			return list, nil
		}
		if _, err := s.LookupIP(t.Context(), platform.DNSQuery{Host: host, SocketMark: &mark}); err != nil {
			t.Fatal(err)
		}
	}

	a := s.add(socketConfig(t, "tcp://10.1.0.5:11010", "udp://100.64.0.7:11011", "tcp://203.0.113.4:11010", "udp://[fd00::5]:1", "ws://10.1.0.6:80"))
	first := nodeAddrs{tcp: addrs("10.1.0.5:11010"), udp: addrs("100.64.0.7:11011", "[fd00::5]:1")}
	check("the first network", first)
	b := s.add(socketConfig(t, "tcp://10.1.0.5:11010", "tcp://node.example:443", "udp://node.example:444"))
	check("one with the same node, and a name")
	resolve(b, "other.example", "10.9.9.9")
	check("a name that is no node's")
	resolve(b, "node.example", "198.18.64.3", "203.0.113.5")
	check("the name", nodeAddrs{tcp: addrs("10.1.0.5:11010", "198.18.64.3:443"), udp: addrs("100.64.0.7:11011", "198.18.64.3:444", "[fd00::5]:1")})
	resolve(b, "node.example", "198.18.64.3")
	check("the name again")
	resolve(b, "node.example", "203.0.113.5")
	check("the name with another address", first)

	system.err = errors.New("test failure")
	resolve(b, "node.example", "10.7.0.1")
	system.err = nil
	last := nodeAddrs{tcp: addrs("10.1.0.5:11010", "10.7.0.1:443"), udp: addrs("10.7.0.1:444", "100.64.0.7:11011", "[fd00::5]:1")}
	check("a failure", last)
	resolve(b, "node.example", "10.7.0.1")
	check("another try", last)

	s.remove(a)
	check("without the first network", nodeAddrs{tcp: addrs("10.1.0.5:11010", "10.7.0.1:443"), udp: addrs("10.7.0.1:444")})
	s.remove(b)
	check("without any", nodeAddrs{})
}
