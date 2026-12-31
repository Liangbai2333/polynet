package osnet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
	"tailscale.com/net/netstat"
)

// held are the sockets of HoldDNS, until ListenDNS or ReleaseDNS takes them.
var held struct {
	sync.Mutex
	udp net.PacketConn // nil if there are none
	tcp net.Listener
}

// HoldDNS listens where ListenDNS does, but answers nothing. A daemon calls it as
// soon as it starts, before Open, which can take seconds. If the daemon before was
// killed, its rules still have Windows send queries there, and until somebody
// listens, any user of this computer can do so and answer them (ADR-042). The
// queries that come now wait until the first ListenDNS, which takes over from here.
// Close releases the address if nobody has called that.
//
// If somebody else has the address, HoldDNS removes those rules right away, and
// returns an error that says who it is. search is what Open gets.
func HoldDNS(search string) error {
	udp, tcp, err := listenExclusive(listenAddr.String())
	if err != nil {
		var d systemDNS
		d.pending.rules = true // the last daemon may have ended before it told Windows
		return errors.Join(err, d.withdraw(search))
	}
	ReleaseDNS()
	held.Lock()
	defer held.Unlock()
	held.udp, held.tcp = udp, tcp
	return nil
}

// ReleaseDNS gives the address of HoldDNS up, unless ListenDNS has taken it over.
// Close does that too.
func ReleaseDNS() {
	if udp, tcp := takeDNS(); udp != nil {
		udp.Close()
		tcp.Close()
	}
}

func takeDNS() (net.PacketConn, net.Listener) {
	held.Lock()
	defer held.Unlock()
	udp, tcp := held.udp, held.tcp
	held.udp, held.tcp = nil, nil
	return udp, tcp
}

// ListenDNS listens at listenAddr, over UDP and TCP. No other program can listen
// there at the same time.
func (t *TUN) ListenDNS() (net.PacketConn, net.Listener, error) {
	udp, tcp := takeDNS()
	if udp == nil {
		var err error
		if udp, tcp, err = listenExclusive(listenAddr.String()); err != nil {
			return nil, nil, err
		}
	}
	t.dns.mu.Lock()
	defer t.dns.mu.Unlock()
	t.dns.listening = true
	return udp, tcp, nil
}

func listenExclusive(addr string) (net.PacketConn, net.Listener, error) {
	// SO_EXCLUSIVEADDRUSE: no program of any user can listen at the same address
	// and get some of the queries.
	const exclusive = ^windows.SO_REUSEADDR
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var err error
		if e := c.Control(func(fd uintptr) {
			err = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, exclusive, 1)
		}); e != nil {
			return e
		}
		return err
	}}
	udp, err := lc.ListenPacket(context.Background(), "udp4", addr)
	if err != nil {
		return nil, nil, explainListen(err, addr)
	}
	tcp, err := lc.Listen(context.Background(), "tcp4", addr)
	if err != nil {
		udp.Close()
		return nil, nil, explainListen(err, addr)
	}
	return udp, tcp, nil
}

// explainListen adds what Windows means by its errors, and which program is in
// the way.
func explainListen(err error, addr string) error {
	who := "another program"
	if name := listener(addr); name != "" {
		who = name
	}
	switch {
	case errors.Is(err, windows.WSAEADDRINUSE):
		return fmt.Errorf("%s uses this address: %w", who, err)
	case errors.Is(err, windows.WSAEACCES):
		return fmt.Errorf("%s uses this port, and lets nobody share it: %w", who, err)
	}
	return err
}

// listener returns the name of a program that listens at addr, or at its port
// of all addresses, over TCP. A DNS server does so too. It returns "" if there
// is none, or it cannot find out.
func listener(addr string) string {
	at, err := netip.ParseAddrPort(addr)
	if err != nil {
		return ""
	}
	table, err := netstat.Get()
	if err != nil {
		return ""
	}
	for _, e := range table.Entries {
		if a := e.Local.Addr(); e.State == "LISTEN" && e.Local.Port() == at.Port() && (a == at.Addr() || a.IsUnspecified()) {
			if name, err := e.OSMetadata.GetModule(); err == nil {
				return name
			}
		}
	}
	return ""
}
