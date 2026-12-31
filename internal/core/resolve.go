package core

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// Resolve says which networks a name or an address belongs to, and which
// address to use on this device; see ipc.Backend. For a name, it is the
// answer that the system gets from Polynet. Problems: network_paused,
// network_not_connected.
func (c *Core) Resolve(ctx context.Context, query string) ([]ipc.Destination, error) {
	if c.fwd == nil {
		return nil, nil
	}
	fwd := c.fwd.current.Load()
	var out []ipc.Destination
	if a, err := netip.ParseAddr(query); err == nil {
		if fwd.snapshot == nil {
			return nil, nil
		}
		for _, p := range fwd.snapshot.Places(a.Unmap()) {
			out = append(out, ipc.Destination{
				Network: p.Port.Name, Peer: c.peerAt(p.Port, p.Remote), Address: p.Remote, Local: p.Local,
			})
		}
		return out, nil
	}
	if fwd.names == nil {
		return nil, errors.New("core: the networks are only just starting")
	}
	name := query
	if !strings.Contains(name, ".") {
		name += "." + dns.ShortNames // as the system does
	}
	port, addrs, err := fwd.names.Lookup(ctx, name)
	if errors.Is(err, dns.ErrNotConnected) {
		return nil, c.notConnected(port.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("core: looking up %q in network %s: %w", query, port.Name, err)
	}
	for _, a := range addrs {
		out = append(out, ipc.Destination{
			Network: port.Name, Peer: c.peerAt(port, a.Remote), Address: a.Remote, Local: a.Local,
		})
	}
	return out, nil
}

// notConnected is why the names in the network are not known now.
func (c *Core) notConnected(name string) error {
	code := problem.NetworkNotConnected
	if e := c.find(name); e != nil && e.cfg.Paused {
		code = problem.NetworkPaused
	}
	return problem.New(code, map[string]string{problem.ParamNetwork: name})
}

// peerAt returns the name of the peer in p's network with the address a or,
// if there is none, of the one that advertises the smallest subnet with it.
func (c *Core) peerAt(p *router.Port, a netip.Addr) string {
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	for _, e := range nets {
		if e.port == p {
			return peerAt(e.status().Peers, a)
		}
	}
	return ""
}

// peerAt goes by the same rule as the traffic of each peer.
func peerAt(peers []network.Peer, a netip.Addr) string {
	i, ok := router.Owners(peers).Lookup(a)
	if !ok {
		return ""
	}
	return peers[i].Name
}
