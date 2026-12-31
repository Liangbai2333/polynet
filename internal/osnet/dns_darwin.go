package osnet

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// dnsPort is where to listen for DNS queries. Port 53 of the loopback address
// often belongs to the user's own DNS server (ADR-033).
const dnsPort = 15353

// ListenDNS listens at 127.0.0.1, over UDP and TCP at the same port:
// dnsPort, or any other if one of the two is in use.
func (t *TUN) ListenDNS() (net.PacketConn, net.Listener, error) {
	return t.listenDNS(dnsPort, listenLoopback)
}

func (t *TUN) listenDNS(port int, listen func(port int) (net.PacketConn, net.Listener, error)) (net.PacketConn, net.Listener, error) {
	udp, tcp, err := listen(port)
	for try := 0; err != nil && try < 10; try++ {
		t.logger.Debug("cannot listen for DNS queries at this port; trying another one", "err", err)
		udp, tcp, err = listen(0)
	}
	if err != nil {
		return nil, nil, err
	}
	t.dnsServer = udp.LocalAddr().(*net.UDPAddr).AddrPort()
	// Before the system can have an entry for it.
	t.dnsServers.add(t.dnsServer)
	return udp, tcp, nil
}

// serverSet has the addresses that we have listened at. The watcher reads it
// at the same time.
type serverSet struct {
	mu      sync.Mutex
	servers map[netip.AddrPort]bool
}

func (s *serverSet) add(a netip.AddrPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.servers == nil {
		s.servers = make(map[netip.AddrPort]bool)
	}
	s.servers[a] = true
}

func (s *serverSet) has(a netip.AddrPort) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.servers[a]
}

// listenLoopback listens at a port that is free for both UDP and TCP, port 0
// for any that is free for UDP.
func listenLoopback(port int) (net.PacketConn, net.Listener, error) {
	loopback := net.IPv4(127, 0, 0, 1)
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback, Port: port})
	if err != nil {
		return nil, nil, err
	}
	port = udp.LocalAddr().(*net.UDPAddr).Port
	if err := checkTCPPort(port); err != nil {
		udp.Close()
		return nil, nil, err
	}
	tcp, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: loopback, Port: port})
	if err != nil {
		udp.Close()
		return nil, nil, err
	}
	return udp, tcp, nil
}

// checkTCPPort fails if a program listens at this port of all addresses.
// Listening at 127.0.0.1 would work anyway, because Go sets SO_REUSEADDR for
// TCP, and take that program's local clients away.
func checkTCPPort(port int) error {
	syscall.ForkLock.RLock()
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	// Without it, connections in TIME_WAIT would keep us from our port
	// after a restart.
	if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
		return err
	}
	if err := unix.Bind(fd, &unix.SockaddrInet4{Port: port}); err != nil {
		return fmt.Errorf("TCP port %d: %w", port, err)
	}
	return nil
}

// withdrawTimeout is how long the system gets to drop our entries. It must
// leave time to add the new ones within scutilTimeout.
const withdrawTimeout = time.Second

// FlushDNS empties the system's cache of answers.
func (t *TUN) FlushDNS() error {
	ctx, cancel := context.WithTimeout(context.Background(), scutilTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/killall", "-HUP", "mDNSResponder")
	cmd.Env = []string{}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("signal mDNSResponder: %w", err)
	}
	return nil
}

// dnsSession is the scutil that our entries belong to. When it exits, they
// disappear.
type dnsSession struct {
	*scutilSession
	service string
	server  netip.AddrPort // where the entries point to
	owned   domains
	stale   bool // a command may still take effect; don't reuse it
}

func startDNS(server netip.AddrPort) (*dnsSession, error) {
	s, err := startScutil(nil)
	if err != nil {
		return nil, err
	}
	return &dnsSession{
		scutilSession: s,
		service:       fmt.Sprintf("%s%d-%d", servicePrefix, os.Getpid(), s.process.Pid),
		server:        server,
		owned:         make(domains),
	}, nil
}

func readDNS(ctx context.Context) (dnsConfig, error) {
	out, err := scutilCommand(ctx, "--dns").Output()
	if err != nil {
		return nil, fmt.Errorf("scutil --dns: %w", err)
	}
	return parseDNS(string(out)), nil
}

// waitDNS checks both additions and withdrawals. A competing resolver
// winning for the same domain does not prevent our entry from appearing.
func (t *TUN) waitDNS(ctx context.Context, want, removed domains) (dnsConfig, error) {
	for {
		c, err := readDNS(ctx)
		if err != nil {
			return nil, err
		}
		if len(want) > 0 && t.dns.exited() {
			return nil, errors.New("scutil exited during DNS sync")
		}
		if c.matches(t.dns.server, want, removed) {
			return c, nil
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for DNS configuration: %w", ctx.Err())
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (t *TUN) closeDNS() error {
	if t.dns == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), scutilTimeout)
	defer cancel()
	_, err := t.withdrawDNS(ctx)
	return err
}

func (t *TUN) withdrawDNS(ctx context.Context) (dnsConfig, error) {
	s := t.dns
	// Explicit removals notify configd while the interface is still up.
	// If scutil is stuck or gone, closing the session removes the keys.
	if !s.exited() {
		if err := s.write(dnsCommands(s.service, s.server, "", nil, s.owned), time.Now().Add(300*time.Millisecond)); err != nil {
			s.process.Kill()
		}
	}
	if err := s.stop(ctx); err != nil {
		return nil, err
	}
	c, err := readDNS(ctx)
	if err != nil {
		return nil, err
	}
	// When only scutil dies (utun stays up), the published DNS config
	// can outlive the temporary keys. Ask configd to refresh it.
	if !c.matches(s.server, nil, s.owned) {
		if _, err := scutilShow(ctx, "notify State:/Network/Service/"+s.service+"/DNS\n"); err != nil {
			return nil, fmt.Errorf("notify DNS withdrawal: %w", err)
		}
		waiting, cancel := context.WithTimeout(ctx, withdrawTimeout)
		defer cancel()
		if c, err = t.waitDNS(waiting, nil, s.owned); err != nil {
			// Our keys went with scutil. An entry that is still there is
			// another program's, which may have taken our port over.
			t.logger.Warn("DNS entries for the address where Polynet listened remain", "server", s.server)
			if c, err = readDNS(ctx); err != nil {
				return nil, err
			}
		}
	}
	t.dns = nil
	return c, nil
}

// SyncDNS makes the system send queries for these domains, and no others, to
// where the last ListenDNS listens. taken are the domains that another
// program has. Call it serially, before Close.
//
// If there are any domains, the system also gets the search domain given to
// Open: it looks for a name without a dot there, and then in the LAN's domains.
//
// SyncDNS waits for scutil --dns. On macOS 26.5.2 the system resolver
// could still use the old configuration for about 50 ms after return.
// Negative answers during that window did not stay cached after the switch.
func (t *TUN) SyncDNS(input []string) (taken []string, err error) {
	want, invalid := checkedDomains(input)
	if len(want) > 0 && t.search != "" {
		want[t.search] = true
	}
	if len(want) > 0 && !t.dnsServer.IsValid() {
		return nil, errors.Join(invalid, errors.New("not listening for DNS queries yet"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), scutilTimeout)
	defer cancel()
	c, err := t.syncDNS(ctx, want)
	if err != nil {
		return nil, errors.Join(invalid, err)
	}
	taken = c.taken(t.dnsServer, want, t.logger)
	return slices.DeleteFunc(taken, func(d string) bool { return d == t.search }), invalid
}

func (t *TUN) syncDNS(ctx context.Context, want domains) (dnsConfig, error) {
	if len(want) == 0 && t.dns != nil {
		return t.withdrawDNS(ctx)
	}
	c, err := readDNS(ctx)
	if err != nil || len(want) == 0 {
		return c, err
	}
	if t.dns != nil && (t.dns.exited() || t.dns.stale || t.dns.server != t.dnsServer) {
		// Don't mistake stale results from the old session for new ones.
		// If we listen at another port now, all entries are wrong.
		c, err = t.withdrawDNS(ctx)
		if err != nil {
			return nil, err
		}
	}
	if t.dns == nil {
		t.dns, err = startDNS(t.dnsServer)
		if err != nil {
			return nil, err
		}
	}
	s := t.dns
	add, remove := c.changes(s.server, s.owned, want)
	if len(add)+len(remove) == 0 {
		return c, nil
	}
	commands := dnsCommands(s.service, s.server, t.search, add, remove)
	deadline, _ := ctx.Deadline()
	// If a batch fails midway, verify withdrawal of every possible key
	// before using a new session. Retain pending removals for retry too.
	maps.Copy(s.owned, add)
	if err := s.write(commands, deadline); err != nil {
		s.process.Kill()
		return nil, errors.Join(fmt.Errorf("write scutil: %w", err), s.stop(ctx))
	}
	c, err = t.waitDNS(ctx, want, remove)
	if err != nil {
		s.stale = true
		return nil, err
	}
	s.owned = want
	return c, nil
}
