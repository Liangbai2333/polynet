package osnet

import (
	"errors"
	"fmt"
	"net/netip"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

func readState() (state, error) {
	s := state{names: make(map[int]string), local: make(map[netip.Addr]int)}
	ifaces, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return state{}, fmt.Errorf("list the interfaces: %w", err)
	}
	for i := range ifaces {
		s.names[int(ifaces[i].InterfaceIndex)] = ifaces[i].Alias()
	}
	addrs, err := winipcfg.GetUnicastIPAddressTable(windows.AF_INET)
	if err != nil {
		return state{}, fmt.Errorf("list the addresses: %w", err)
	}
	for i := range addrs {
		s.local[addrs[i].Address.Addr()] = int(addrs[i].InterfaceIndex)
	}
	s.routes, err = readRoutes()
	return s, err
}

func readRoutes() ([]entry, error) {
	rows, err := readForwardRows()
	return entries(rows), err
}

// readForwardRows leaves out the rows for interfaces that are not connected.
// Windows keeps them in the table, but does not use them.
func readForwardRows() ([]forwardRow, error) {
	ifaces, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return nil, fmt.Errorf("list the interfaces: %w", err)
	}
	up := make(map[winipcfg.LUID]bool)
	for i := range ifaces {
		up[ifaces[i].InterfaceLUID] = ifaces[i].OperStatus == winipcfg.IfOperStatusUp
	}
	table, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		return nil, fmt.Errorf("read the IPv4 routes: %w", err)
	}
	rows := make([]forwardRow, 0, len(table))
	for i := range table {
		r := &table[i]
		if !up[r.InterfaceLUID] {
			continue
		}
		rows = append(rows, forwardRow{
			dst: r.DestinationPrefix.Prefix().Masked(), index: int(r.InterfaceIndex), nextHop: r.NextHop.Addr(),
			system: r.Protocol == winipcfg.RouteProtocolLocal, toSelf: r.Loopback,
		})
	}
	return rows, nil
}

// readDefaults returns the default routes. While other routes change, Windows
// sometimes leaves one out, so it looks again before it returns none.
func readDefaults(family winipcfg.AddressFamily) ([]defaultRoute, error) {
	for try := 1; ; try++ {
		table, err := winipcfg.GetIPForwardTable2(family)
		if err != nil {
			return nil, fmt.Errorf("look for the default routes: %w", err)
		}
		var found []defaultRoute
		for i := range table {
			if table[i].DestinationPrefix.PrefixLength != 0 {
				continue
			}
			luid := table[i].InterfaceLUID
			ip, err := luid.IPInterface(family)
			if err != nil {
				continue // it has just gone
			}
			iface, err := luid.Interface()
			if err != nil {
				continue
			}
			found = append(found, defaultRoute{
				index: int(iface.InterfaceIndex), kind: kindOf(iface), metric: table[i].Metric + ip.Metric,
			})
		}
		if len(found) != 0 || try == 3 {
			return found, nil
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// kindOf is about an interface with a default route; see linkKind.
func kindOf(iface *winipcfg.MibIfRow2) linkKind {
	if iface.OperStatus != winipcfg.IfOperStatusUp {
		return notPhysical
	}
	if iface.InterfaceAndOperStatusFlags&winipcfg.IAOSFHardwareInterface != 0 {
		return hardware
	}
	switch iface.Type {
	case winipcfg.IfTypeSoftwareLoopback, winipcfg.IfTypeTunnel, winipcfg.IfTypePropVirtual:
		return notPhysical
	case winipcfg.IfTypePPP:
		return dialUp
	}
	return otherLink
}

// forwardTable changes the routes to the TUN. The table has a row for each
// destination, interface and next hop, so this never touches another
// interface's.
type forwardTable struct{ t *TUN }

func (forwardTable) read() ([]entry, error) { return readRoutes() }

func (f forwardTable) add(dst netip.Prefix) error {
	err := f.t.luid.AddRoute(dst, f.nextHop(dst), 0)
	if errors.Is(err, windows.ERROR_OBJECT_ALREADY_EXISTS) {
		return nil // to the TUN, in the time since readState
	}
	return err
}

// nextHop returns the address to give Windows for a route. There is no router,
// and Wintun does not ask for one, but without an address Windows takes dst for
// a subnet that the TUN is in. It then takes the last address in there for the
// broadcast address, and no program can connect to the device that has it.
func (f forwardTable) nextHop(dst netip.Prefix) netip.Addr {
	if dst.IsSingleIP() {
		return netip.IPv4Unspecified()
	}
	return f.t.addr.Next()
}

func (f forwardTable) remove(dst netip.Prefix) error {
	err := f.t.luid.DeleteRoute(dst, f.nextHop(dst))
	if !errors.Is(err, windows.ERROR_NOT_FOUND) {
		return err
	}
	// Another program has added it with another next hop, or it is gone.
	rows, err := readForwardRows()
	if err != nil {
		return err
	}
	for _, r := range rows {
		if r.dst == dst && r.index == f.t.index && !r.system {
			return f.t.luid.DeleteRoute(dst, r.nextHop)
		}
	}
	return syscall.ESRCH // as apply knows it
}
