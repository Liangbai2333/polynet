// Package routertest supplies a common workload for router and NAT benchmarks.
package routertest

import (
	"net/netip"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// Large returns two networks with identical sets of 5,000 peers and 200
// subnets each. All 5,200 collisions fit in the default fake IP range.
func Large() router.Request {
	q := router.Request{
		Local: netip.MustParseAddr("198.19.0.1"), Fakeips: netip.MustParsePrefix("198.19.0.0/18"),
		Configured: []string{"a", "b"}, Now: time.Unix(1800000000, 0),
	}
	for j, name := range q.Configured {
		st := network.Status{State: network.Connected}
		st.Self.Addrs = []netip.Addr{netip.AddrFrom4([4]byte{100, 64, 0, byte(j + 1)})}
		for i := range 5000 {
			a := netip.AddrFrom4([4]byte{100, 65, byte(i >> 7), byte(i << 1)})
			p := network.Peer{Addrs: []netip.Addr{a}}
			if i < 200 {
				p.Routes = []netip.Prefix{netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 27)}
			}
			st.Peers = append(st.Peers, p)
		}
		q.Nets = append(q.Nets, router.Input{Port: &router.Port{Name: name}, Status: st})
	}
	return q
}
