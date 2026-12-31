package tailscale

import (
	"net"

	"tailscale.com/net/netmon"
)

// SystemTUN is what tsnet needs to know about this machine's TUN and the
// system's routes. It is an *osnet.TUN.
type SystemTUN interface {
	// Interface returns the TUN's name.
	Interface() string

	// WaitRoutes returns when the system's routing table is not about to
	// change.
	WaitRoutes()

	// PhysicalInterface returns the index of the physical interface that
	// leads to the internet, or 0 if there is none.
	PhysicalInterface() int
}

// SetTUN tells tsnet about this machine's TUN, through netmon's list of
// interfaces:
//
//   - It leaves the TUN out, and so out of the local addresses that tsnet
//     reports to the control server and to peers. They would otherwise try to
//     reach this device at the TUN's address. net/netns, which on macOS picks
//     the interface for tsnet's own traffic, still sees the TUN.
//   - It has netmon wait while the routes change. netmon makes a list right
//     before it looks for the default route, and takes a failed read for a
//     system without one.
//   - It adds the interface for tsnet's traffic when netmon finds no default
//     route: see withoutDefault.
//
// It affects every tailnet in the process, and replaces what was given
// before. Call it before starting any network: it must not run at the same
// time as a network does.
func SetTUN(tun SystemTUN) {
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		tun.WaitRoutes()
		// Apart from the changes, as netmon does it without a getter.
		all, err := net.Interfaces()
		if err != nil {
			return nil, err
		}
		seen, loopback := make([]netmon.Interface, 0, len(all)+1), 0
		for i := range all {
			if all[i].Name != tun.Interface() {
				seen = append(seen, netmon.Interface{Interface: &all[i]})
			}
			if loopback == 0 && all[i].Flags&net.FlagLoopback != 0 {
				loopback = all[i].Index
			}
		}
		return append(seen, withoutDefault(tun.PhysicalInterface(), loopback)), nil
	})
}

// withoutDefault returns the interface that net/netns binds tsnet's sockets to
// while netmon finds no default route. On macOS it would otherwise leave them
// unbound. They would follow the system's routes, into the TUN too, and a
// control server, which says where the relays are, could make this device
// connect to another network.
//
// There are two such cases. A VPN for all traffic can take the default route
// in a way that netmon does not see. The physical interface still works then.
// Or there really is none, as right after a change of Wi-Fi. The loopback
// interface leads nowhere but to this device's own addresses.
//
// netns looks up the name of the default interface in netmon's list
// (tailscale.com v1.106.7, getInterfaceIndex). Without a default route that
// name is empty, and so is this interface's. It has no addresses, so nothing
// else in tsnet uses it. netmon has tsnet open its sockets again when
// something changes, but only if the default interface is up. So the physical
// one is, and the loopback one is not: there is nothing to open them for.
//
// A tailnet whose control server and peers are all on a LAN without a default
// route does not work because of this. EasyTier's sockets are no different.
func withoutDefault(physical, loopback int) netmon.Interface {
	i := &net.Interface{Index: loopback}
	if physical != 0 {
		i = &net.Interface{Index: physical, Flags: net.FlagUp}
	}
	return netmon.Interface{Interface: i, AltAddrs: []net.Addr{}}
}
