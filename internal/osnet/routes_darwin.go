package osnet

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"syscall"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

// Use the kernel interface indices directly. tailscale.com's routetable.Get
// resolves them through netmon, where we deliberately hide our own utun.
func readState() (state, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return state{}, err
	}
	s := state{names: make(map[int]string), local: make(map[netip.Addr]int)}
	for _, iface := range ifaces {
		s.names[iface.Index] = iface.Name
		addrs, err := iface.Addrs()
		if err != nil {
			return state{}, err
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if ip := n.IP.To4(); ip != nil {
					s.local[netip.AddrFrom4([4]byte(ip))] = iface.Index
				}
			}
		}
	}
	s.routes, err = readRoutes()
	return s, err
}

func readRoutes() ([]entry, error) {
	rib, err := route.FetchRIB(unix.AF_INET, unix.NET_RT_DUMP2, 0)
	if err != nil {
		return nil, fmt.Errorf("fetch IPv4 routes: %w", err)
	}
	return parseRoutes(rib)
}

func parseRoutes(rib []byte) ([]entry, error) {
	msgs, err := route.ParseRIB(unix.NET_RT_DUMP2, rib)
	if err != nil {
		return nil, fmt.Errorf("parse IPv4 routes: %w", err)
	}
	routes := make([]entry, 0, len(msgs))
	for _, m := range msgs {
		rm, ok := m.(*route.RouteMessage)
		if !ok || rm.Type != unix.RTM_GET2 || rm.Flags&unix.RTF_WASCLONED != 0 {
			continue
		}
		dst, ok := rm.Addrs[unix.RTAX_DST].(*route.Inet4Addr)
		if !ok {
			continue
		}
		host := rm.Flags&unix.RTF_HOST != 0
		bits := 32
		if !host {
			if mask, ok := rm.Addrs[unix.RTAX_NETMASK].(*route.Inet4Addr); ok {
				ones, size := net.IPMask(mask.IP[:]).Size()
				if size == 0 {
					continue // not a CIDR route
				}
				bits = ones
			}
		}
		prefix := netip.PrefixFrom(netip.AddrFrom4(dst.IP), bits)
		routes = append(routes, entry{
			dst: prefix.Masked(), index: rm.Index,
			host: host, scoped: rm.Flags&unix.RTF_IFSCOPE != 0,
		})
	}
	return routes, nil
}

// readDefaults returns the interfaces with a default route.
func readDefaults() ([]int, error) {
	var all []int
	for _, family := range []int{unix.AF_INET, unix.AF_INET6} {
		rib, err := route.FetchRIB(family, unix.NET_RT_DUMP2, 0)
		if err != nil {
			return nil, fmt.Errorf("fetch the default routes: %w", err)
		}
		found, err := parseDefaults(rib)
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	return all, nil
}

// parseDefaults returns the interfaces with a default route in rib that goes
// through a router. There are others: on the bridge to virtual machines on
// this computer, and on an interface that has given itself an address because
// there was none to get. They do not lead anywhere.
//
// It does not matter whether a route has a scope. All but one of the
// interfaces have such a route, and a VPN for all traffic takes the other one.
func parseDefaults(rib []byte) ([]int, error) {
	msgs, err := route.ParseRIB(unix.NET_RT_DUMP2, rib)
	if err != nil {
		return nil, fmt.Errorf("parse the default routes: %w", err)
	}
	var found []int
	for _, m := range msgs {
		rm, ok := m.(*route.RouteMessage)
		if !ok || rm.Type != unix.RTM_GET2 || rm.Flags&unix.RTF_GATEWAY == 0 {
			continue
		}
		var dst []byte
		switch a := address(rm, unix.RTAX_DST).(type) {
		case *route.Inet4Addr:
			dst = a.IP[:]
		case *route.Inet6Addr:
			dst = a.IP[:]
		default:
			continue
		}
		if isDefault(rm, dst) {
			found = append(found, rm.Index)
		}
	}
	return found, nil
}

type routeSocket struct {
	fd, index, seq int
}

func openRouteSocket(index int) (*routeSocket, error) {
	fd, err := routingSocket()
	if err != nil {
		return nil, err
	}
	return &routeSocket{fd: fd, index: index}, nil
}

// routingSocket opens a socket for changes to the routes and for messages
// about them.
func routingSocket() (int, error) {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	fd, err := unix.Socket(unix.AF_ROUTE, unix.SOCK_RAW, unix.AF_UNSPEC)
	if err != nil {
		return -1, fmt.Errorf("open routing socket: %w", err)
	}
	unix.CloseOnExec(fd)
	return fd, nil
}

func (*routeSocket) read() ([]entry, error) { return readRoutes() }

func (s *routeSocket) add(dst netip.Prefix) error {
	return s.change(unix.RTM_ADD, dst)
}

func (s *routeSocket) remove(dst netip.Prefix) error {
	return s.change(unix.RTM_DELETE, dst)
}

func (s *routeSocket) change(op int, dst netip.Prefix) error {
	s.seq++
	msg := s.message(op, dst)
	buf, err := msg.Marshal()
	if err != nil {
		return err
	}
	_, err = unix.Write(s.fd, buf)
	return err
}

func (s *routeSocket) message(op int, dst netip.Prefix) route.RouteMessage {
	msg := route.RouteMessage{
		Version: unix.RTM_VERSION, Type: op, Flags: unix.RTF_UP | unix.RTF_STATIC,
		Index: s.index, ID: uintptr(os.Getpid()), Seq: s.seq,
		Addrs: []route.Addr{
			unix.RTAX_DST:     &route.Inet4Addr{IP: dst.Addr().As4()},
			unix.RTAX_GATEWAY: &route.LinkAddr{Index: s.index},
		},
	}
	if dst.IsSingleIP() {
		msg.Flags |= unix.RTF_HOST
	} else {
		msg.Addrs = append(msg.Addrs, &route.Inet4Addr{IP: [4]byte(net.CIDRMask(dst.Bits(), 32))})
	}
	return msg
}
