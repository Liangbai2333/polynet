package tailscale

import (
	"context"
	"slices"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"

	"github.com/liangbai2333/polynet/internal/network"
)

// relay is what passes on the packets to the peer, if path says that it is
// relayed. names are those of the DERP regions, by code.
//
// PeerStatus.Relay is always the region that the peer is at home in. That is
// the one in use only if the packets go over DERP: magicsock sends to a peer
// there. PeerRelay has the address of a peer relay, but not whose it is.
func relay(ps *ipnstate.PeerStatus, names map[string]string) network.Relay {
	switch {
	case path(ps) != network.PathRelayed:
		return network.Relay{}
	case ps.PeerRelay != "":
		return network.Relay{Kind: network.RelayPeer}
	}
	return network.Relay{Kind: network.RelayServer, Code: ps.Relay, Name: names[ps.Relay]}
}

// regionNames has the names of the DERP regions, which PeerStatus does not.
// The DERP map that they are in is about 20 kB of JSON, and the backend does
// not say when it changes, so it is only fetched for a region without a name
// here. Only refreshLoop uses it.
type regionNames struct {
	byCode map[string]string
	gen    uint64    // Network.gen at the last fetch
	at     time.Time // of the last fetch, successful or not
}

// regionRetry is how long after a fetch the DERP map is fetched again if a
// region is still missing.
const regionRetry = time.Minute

// update fetches the names if st has a peer that is relayed in a region
// without one, at most once in regionRetry, unless gen has changed: another
// control server can use the same codes for other regions.
func (r *regionNames) update(ctx context.Context, st *ipnstate.Status, gen uint64, now time.Time, fetch func(context.Context) (*tailcfg.DERPMap, error)) error {
	if gen != r.gen {
		*r = regionNames{gen: gen}
	}
	missing := false
	for _, ps := range st.Peer {
		if l := relay(ps, nil); l.Kind == network.RelayServer {
			_, ok := r.byCode[l.Code]
			missing = missing || !ok
		}
	}
	if !missing || !r.at.IsZero() && now.Sub(r.at) < regionRetry {
		return nil
	}
	r.at = now
	m, err := fetch(ctx)
	if err != nil {
		return err
	}
	r.byCode = make(map[string]string, len(m.Regions))
	for _, region := range m.Regions {
		r.byCode[region.RegionCode] = region.RegionName
	}
	return nil
}

// Ping implements network.Network.
//
// It sends a disco ping. The other kind that does not need the peer's
// operating system, a TSMP ping, goes through the WireGuard tunnel, so the
// first one includes the handshake: 210 ms instead of 100 over a slow DERP
// server in a test. magicsock itself answers disco pings, whatever the peer's
// firewall and the access rules say. They go over the path in use if it is
// direct; otherwise over all that there are, and the first answer counts. They
// also make magicsock look for a direct path, as any packet does. So the path
// can change with each one, and the status is read again after it.
func (n *Network) Ping(ctx context.Context, peerID string) (time.Duration, bool) {
	// This comes before taking n.mu, which Start holds until tsnet is up.
	s := n.Status()
	i := slices.IndexFunc(s.Peers, func(p network.Peer) bool { return p.ID == peerID })
	if s.State != network.Connected || i < 0 || !s.Peers[i].Online || len(s.Peers[i].Addrs) == 0 {
		return 0, false
	}
	ctx, done, ok := n.call(ctx)
	if !ok {
		return 0, false
	}
	defer done()
	defer n.poke()

	ping := func() (_ time.Duration, derp, ok bool) {
		r, err := n.sendPing(ctx, s.Peers[i].Addrs[0], tailcfg.PingDisco)
		if err != nil || r.Err != "" {
			return 0, false, false
		}
		return time.Duration(r.LatencySeconds * float64(time.Second)), r.DERPRegionID != 0, true
	}
	latency, derp, ok := ping()
	if derp {
		// magicsock connects to another region than its own only when it has
		// something to send there, and the first ping waits for that.
		if again, _, ok := ping(); ok {
			latency = again
		}
	}
	if ok {
		// Windows's clock goes in steps of up to a millisecond or so, and an
		// answer can come within one. 0 would look like no answer.
		latency = max(latency, time.Microsecond)
	}
	return latency, ok
}
