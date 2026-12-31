package tailscale

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// backend is what the snapshot is built from: the backend's status, prefs
// and DNS configuration, fetched together, plus what Network remembers
// between fetches.
type backend struct {
	st    *ipnstate.Status
	prefs *ipn.Prefs
	dns   *tailcfg.DNSConfig // nil if there is no network map

	// regions are the names of the DERP regions, by code.
	regions map[string]string

	// routes is whether this device can reach the subnets of its peers.
	routes bool

	// showLoginURL is set after Login was called without an auth key.
	showLoginURL bool

	// loggingIn is set after Login was called, until Logout.
	loggingIn bool

	// errMsg is the last error the backend sent on the IPN bus since the
	// last Login or Logout, with the auth key removed.
	errMsg string
}

// buildStatus maps the backend's view to a network.Status for the network
// called name.
//
// ipn.State → network.State:
//
//	NoState           Starting, or Connecting if there is a node key
//	NeedsLogin        NeedsLogin, with a login_failed problem if the
//	                  backend sent an error after Login, or else with a
//	                  login_expired problem if there is a node key
//	NeedsMachineAuth  Connecting, with a needs_approval problem
//	Starting          Connecting
//	Running           Connected
//	Stopped           NeedsLogin (Polynet only stops a node by logging out)
//
// Whatever the state, if the prefs say "don't run" while the node is logged
// in, the backend has stopped itself (for example, the tailnet requires log
// upload and it is off): Failed, with a network_start_failed problem.
func buildStatus(name string, b backend) network.Status {
	st := b.st
	var s network.Status

	switch {
	case st.HaveNodeKey && !b.prefs.WantRunning && !b.prefs.LoggedOut:
		s.State = network.Failed
		s.Problems = []problem.Problem{startFailed(name, stoppedDetail(b))}
	default:
		switch stateFromString(st.BackendState) {
		case ipn.NoState:
			s.State = network.Starting
			if st.HaveNodeKey {
				s.State = network.Connecting
			}
		case ipn.NeedsLogin, ipn.Stopped:
			s.State = network.NeedsLogin
			// The backend sends an error when the control server rejects
			// a registration, such as a bad auth key. Before Login, an
			// error belongs to the login tsnet starts by itself, which
			// Polynet does not report.
			switch {
			case b.loggingIn && b.errMsg != "":
				s.Problems = []problem.Problem{{
					Code: problem.LoginFailed,
					Params: map[string]string{
						problem.ParamNetwork: name,
						problem.ParamDetail:  b.errMsg,
					},
				}}
			case st.HaveNodeKey && !b.prefs.LoggedOut:
				// A logout deletes the key, and before the first login there
				// is none. This one is no longer good.
				s.Problems = []problem.Problem{{
					Code:   problem.LoginExpired,
					Params: map[string]string{problem.ParamNetwork: name},
				}}
			}
		case ipn.NeedsMachineAuth:
			s.State = network.Connecting
			s.Problems = []problem.Problem{{
				Code:   problem.NeedsApproval,
				Params: map[string]string{problem.ParamNetwork: name},
			}}
		case ipn.Starting:
			s.State = network.Connecting
		case ipn.Running:
			s.State = network.Connected
		default: // InUseOtherUser: Windows only
			s.State = network.Failed
			s.Problems = []problem.Problem{startFailed(name, "backend state "+st.BackendState)}
		}
	}

	if b.showLoginURL {
		s.LoginURL = st.AuthURL
	}

	if st.Self != nil {
		s.Self.Name = firstLabel(st.Self.DNSName)
	}
	s.Self.Addrs = sortedAddrs(st.TailscaleIPs)

	// Otherwise the node is not logged in (any more), and the resolver is
	// not set up, even if there is still a network map.
	if s.State == network.Connecting || s.State == network.Connected {
		s.DNSDomains = dnsDomains(st.CurrentTailnet, b.dns)
		if t := st.CurrentTailnet; t != nil {
			s.MagicDNS = &network.MagicDNS{Enabled: t.MagicDNSEnabled, Suffix: t.MagicDNSSuffix}
		}
	}
	if s.State == network.Connected {
		s.DNSVersion = dnsVersion(b.dns)
	}

	for _, ps := range st.Peer {
		s.Peers = append(s.Peers, peer(ps, b.routes, b.regions))
	}
	slices.SortFunc(s.Peers, func(a, b network.Peer) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return s
}

// peer maps one peer. Its subnets are left out unless routes is set. regions
// is as in backend.
func peer(ps *ipnstate.PeerStatus, routes bool, regions map[string]string) network.Peer {
	p := network.Peer{
		ID:       string(ps.ID),
		Name:     firstLabel(ps.DNSName),
		Addrs:    sortedAddrs(ps.TailscaleIPs),
		Online:   ps.Online,
		Path:     path(ps),
		OS:       ps.OS,
		Endpoint: ps.CurAddr, // empty unless the path is direct
		Relay:    relay(ps, regions),
	}
	// PrimaryRoutes are the advertised subnets that the control server has
	// approved and routes to this peer. Unlike AllowedIPs they exclude the
	// peer's own addresses and exit-node routes, and unlike
	// Hostinfo.RoutableIPs they exclude routes that are not approved.
	if routes && ps.PrimaryRoutes != nil && ps.PrimaryRoutes.Len() > 0 {
		p.Routes = ps.PrimaryRoutes.AsSlice()
		slices.SortFunc(p.Routes, func(a, b netip.Prefix) int {
			return cmp.Or(a.Addr().Compare(b.Addr()), cmp.Compare(a.Bits(), b.Bits()))
		})
	}
	return p
}

// path is how magicsock currently sends to the peer, judged the way
// "tailscale status" does.
func path(ps *ipnstate.PeerStatus) network.Path {
	switch {
	case ps.CurAddr != "":
		return network.PathDirect
	case ps.PeerRelay != "":
		return network.PathRelayed // through another node acting as a relay
	case ps.Active && ps.Relay != "":
		return network.PathRelayed // sending now, with no UDP path: DERP
	}
	return network.PathUnknown // idle: no path chosen yet
}

func stoppedDetail(b backend) string {
	if b.errMsg != "" {
		return b.errMsg
	}
	if len(b.st.Health) > 0 {
		return strings.Join(b.st.Health, "; ")
	}
	return "the Tailscale backend stopped"
}

func startFailed(name, detail string) problem.Problem {
	return problem.Problem{
		Code: problem.NetworkStartFailed,
		Params: map[string]string{
			problem.ParamNetwork: name,
			problem.ParamDetail:  detail,
		},
	}
}

// stateFromString parses ipn.State.String's output.
func stateFromString(s string) ipn.State {
	for st := ipn.NoState; st <= ipn.Running; st++ {
		if st.String() == s {
			return st
		}
	}
	return -1
}

// firstLabel returns the first label of a DNS name: "db" for
// "db.tail1234.ts.net.".
func firstLabel(name string) string {
	label, _, _ := strings.Cut(name, ".")
	return label
}

func sortedAddrs(addrs []netip.Addr) []netip.Addr {
	if len(addrs) == 0 {
		return nil
	}
	addrs = slices.Clone(addrs)
	slices.SortFunc(addrs, netip.Addr.Compare)
	return addrs
}
