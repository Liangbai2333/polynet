//go:build systest

package daemon_test

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/tailcfg"

	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

const (
	sshPort     = 22
	visitedPort = 80 // of the service on each visitor

	// refusedAfter is how long a visitor waits when nobody should answer. When
	// somebody does, it takes a few milliseconds.
	refusedAfter = time.Second
)

// visitor is a device in a network that connects to this one.
type visitor struct {
	network, name string
	addr          netip.Addr // in the network
	self          netip.Addr // this device in the network
	local         netip.Addr // the visitor on this device

	dial   func(ctx context.Context, network, address string) (net.Conn, error)
	ping   func(ctx context.Context, to netip.Addr) error
	listen func() (net.Listener, net.PacketConn, error) // at visitedPort
}

func (v *visitor) at(port uint16) string { return netip.AddrPortFrom(v.self, port).String() }

// connect opens a TCP connection to a port of this device.
func (v *visitor) connect(t *testing.T, port uint16) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, err := v.dial(ctx, "tcp", v.at(port))
	if err != nil {
		return nil, fmt.Errorf("%s: connecting to port %d: %w", v.network, port, err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn, nil
}

// ssh connects to the SSH server of this device at address and reads its first
// line. That needs no login.
func (v *visitor) ssh(ctx context.Context, address string) error {
	conn, err := v.dial(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("%s: connecting to %s: %w", v.network, address, err)
	}
	defer conn.Close()
	if from := netip.MustParseAddrPort(conn.LocalAddr().String()); from.Addr() != v.addr {
		// Not through the network. The test runs on this device, after all.
		return fmt.Errorf("%s: the connection to %s is from %v, want %v", v.network, address, from, v.addr)
	}
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || !strings.HasPrefix(line, "SSH-2.0-") {
		return fmt.Errorf("%s: the SSH server at %s says %q, %w", v.network, address, line, err)
	}
	return nil
}

// welcome returns an error unless v reaches this device.
func (v *visitor) welcome(t *testing.T) error {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var pinged error
	var wg sync.WaitGroup
	wg.Go(func() { pinged = v.ping(ctx, v.self) })
	err := v.ssh(ctx, v.at(sshPort))
	wg.Wait()
	if pinged != nil {
		pinged = fmt.Errorf("%s: %w", v.network, pinged)
	}
	return errors.Join(err, pinged)
}

// refused returns an error if v reaches this device.
func (v *visitor) refused(t *testing.T) error {
	ctx, cancel := context.WithTimeout(t.Context(), refusedAfter)
	defer cancel()
	var pinged error
	var wg sync.WaitGroup
	wg.Go(func() { pinged = v.ping(ctx, v.self) })
	conn, err := v.dial(ctx, "tcp", v.at(sshPort))
	wg.Wait()
	var problems []error
	if err == nil {
		conn.Close()
		problems = append(problems, fmt.Errorf("%s: a TCP connection to this device succeeded", v.network))
	}
	if pinged == nil {
		problems = append(problems, fmt.Errorf("%s: this device answers a ping", v.network))
	}
	return errors.Join(problems...)
}

// atOnce calls do for all visitors at the same time and reports the errors.
func atOnce(t *testing.T, vs []*visitor, do func(v *visitor) error) {
	t.Helper()
	errs := make([]error, len(vs))
	var wg sync.WaitGroup
	for i, v := range vs {
		wg.Go(func() { errs[i] = do(v) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
}

// say sends a word to a service like daemon.Serve's and returns whom the
// service says that it comes from. Over UDP it tries again, since words can
// get lost.
func say(conn net.Conn, word string) (from netip.AddrPort, err error) {
	tries, wait := 1, 5*time.Second
	if _, ok := conn.(*net.UDPConn); ok {
		tries, wait = 15, 300*time.Millisecond
	}
	buf := make([]byte, 1000)
	for range tries {
		conn.SetDeadline(time.Now().Add(wait))
		if _, err := conn.Write([]byte(word)); err != nil {
			return netip.AddrPort{}, err
		}
		for {
			var n int
			if n, err = conn.Read(buf); err != nil {
				break
			}
			if got, from, _ := strings.Cut(string(buf[:n]), " from "); got == word {
				return netip.ParseAddrPort(from)
			}
			if tries == 1 {
				return netip.AddrPort{}, fmt.Errorf("the answer to %q is %q", word, buf[:n])
			}
		}
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
	}
	return netip.AddrPort{}, err
}

// chat is a connection that is always in use.
type chat struct {
	what string
	conn net.Conn
	stop chan struct{}
	done chan struct{}

	// Set when done is closed.
	words   int
	longest time.Duration // for one answer
	err     error
}

func startChat(t *testing.T, what string, conn net.Conn) *chat {
	c := &chat{what: what, conn: conn, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(c.done)
		for c.err == nil {
			select {
			case <-c.stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
			began := time.Now()
			_, c.err = say(conn, fmt.Sprintf("word %d", c.words))
			c.words++
			c.longest = max(c.longest, time.Since(began))
		}
	}()
	t.Cleanup(func() { conn.Close() })
	return c
}

// end checks that the connection worked all the time.
func (c *chat) end(t *testing.T) {
	t.Helper()
	close(c.stop)
	<-c.done
	t.Logf("%s: %d answers, the slowest after %v", c.what, c.words, c.longest)
	if c.err != nil || c.longest > time.Second {
		t.Errorf("%s: %v after %d answers, the slowest after %v", c.what, c.err, c.words, c.longest)
	}
}

// polynet runs the command line tool.
func polynet(t *testing.T, args ...string) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, append(args, "--dev")...)
	cmd.Env = append(os.Environ(), runCLI+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("polynet %q: %v\n%s", args, err, out)
	}
	return string(out)
}

// TestSystemInbound connects to this device from a tailnet and two EasyTier
// networks with the same prefix, while `polynet inbound` switches them on and
// off. It needs the system's SSH server ("Remote Login") to be on.
func TestSystemInbound(t *testing.T) {
	requireSystem(t)
	if conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", sshPort), 5*time.Second); err != nil {
		t.Fatalf("this test needs the system's SSH server: %v", err)
	} else {
		conn.Close()
	}

	control := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "home.test"})
	phone := control.StartPeer(t, "phone")
	lc, err := phone.Server.LocalClient()
	if err != nil {
		t.Fatal(err)
	}
	home := &visitor{
		network: "home", name: "phone", addr: phone.Addrs[0], dial: phone.Server.Dial,
		ping: func(ctx context.Context, to netip.Addr) error {
			r, err := lc.Ping(ctx, to, tailcfg.PingICMP)
			if err == nil && r.Err != "" {
				err = errors.New(r.Err)
			}
			return err
		},
		listen: func() (net.Listener, net.PacketConn, error) {
			l, err := phone.Server.Listen("tcp", fmt.Sprintf(":%d", visitedPort))
			if err != nil {
				return nil, nil, err
			}
			u, err := phone.Server.ListenPacket("udp", netip.AddrPortFrom(phone.Addrs[0], visitedPort).String())
			return l, u, err
		},
	}
	nets := make(map[string]*etNetwork)
	easytier := func(name string) *visitor {
		n := &etNetwork{name: name, prefix: netip.MustParsePrefix("10.144.144.0/24"), url: easytiertest.FreeURL(t)}
		nets[name] = n
		cfg := n.device(2, "nas")
		cfg.Echo, cfg.Listen = "", n.url
		n.node = easytiertest.Start(t, cfg)
		stack := n.node.Stack(t)
		return &visitor{
			network: name, name: "nas", addr: n.addr(2), dial: stack.DialContext, ping: n.node.Ping,
			listen: func() (net.Listener, net.PacketConn, error) {
				at := netip.AddrPortFrom(n.addr(2), visitedPort)
				l, err := stack.ListenTCPAddrPort(at)
				if err != nil {
					return nil, nil, err
				}
				u, err := stack.ListenUDPAddrPort(at)
				return l, u, err
			},
		}
	}
	lab, attic := easytier("lab"), easytier("attic")
	all := []*visitor{home, lab, attic}

	files := newHome(t, `{"networks": [`+strings.Join([]string{
		fmt.Sprintf(`{"name": "home", "tailscale": {"controlUrl": %q, "hostname": "polynet"}}`, control.URL),
		nets["lab"].config(), nets["attic"].config(),
	}, ", ")+`]}`)
	d := files.start(t)
	// ready waits until every visitor can be reached and fills in where it is.
	ready := func(t *testing.T) {
		t.Helper()
		s := daemon.WaitFor(t, d.client, "all networks", func(s *pb.Status) bool {
			seen := make(map[string]bool)
			for i, v := range all {
				n := s.Networks[i]
				if n.State != pb.NetworkState_NETWORK_STATE_CONNECTED || len(n.Peers) != 1 || len(n.Peers[0].LocalAddrs) != 1 {
					return false
				}
				v.self, v.local = netip.MustParseAddr(n.Self.Addrs[0]), netip.MustParseAddr(n.Peers[0].LocalAddrs[0])
				seen[v.local.String()] = true
			}
			return len(seen) == len(all)
		})
		d.iface = s.Forwarding.Interface
		for _, v := range all {
			name := v.name + "." + v.network
			d.waitName(t, name)
			res, err := d.client.Resolve(t.Context(), &pb.ResolveRequest{Query: name})
			if err != nil || res.Destinations[0].LocalAddress != v.local.String() {
				t.Errorf("polynet resolve %s: %v, %v; want %v", name, res, err, v.local)
			}
			for began := time.Now(); routeInterface(t, v.local) != d.iface; time.Sleep(20 * time.Millisecond) {
				if time.Since(began) > 5*time.Second {
					t.Fatalf("%v is routed to %q, want %s", v.local, routeInterface(t, v.local), d.iface)
				}
			}
		}
	}
	ready(t)

	open := make(map[*visitor]bool)
	check := func(t *testing.T) {
		t.Helper()
		atOnce(t, all, func(v *visitor) error {
			if open[v] {
				return v.welcome(t)
			}
			return v.refused(t)
		})
	}
	set := func(t *testing.T, v *visitor, on bool) {
		t.Helper()
		word, want := "off", "can no longer connect"
		if on {
			word, want = "on", "can now connect"
		}
		if out := polynet(t, "inbound", v.network, word); !strings.Contains(out, want) {
			t.Errorf("polynet inbound %s %s says %q", v.network, word, out)
		}
		open[v] = on
	}

	// A service of this device, at all its addresses.
	l, err := net.Listen("tcp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := netip.MustParseAddrPort(l.Addr().String()).Port()
	u, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", port))
	if err != nil {
		t.Fatal(err)
	}
	daemon.Serve(t, l, u)

	// Connections from this device, in use until the daemon is killed.
	var chats []*chat
	for _, v := range all {
		l, u, err := v.listen()
		if err != nil {
			t.Fatal(err)
		}
		daemon.Serve(t, l, u)
		at := netip.AddrPortFrom(v.local, visitedPort).String()
		for _, network := range []string{"tcp4", "udp4"} {
			conn, err := net.DialTimeout(network, at, 10*time.Second)
			if err != nil {
				t.Fatalf("connecting to %s: %v", v.network, err)
			}
			if from, err := say(conn, "hello"); err != nil || from.Addr() != v.self {
				t.Fatalf("%s to %s: the service sees %v, %v; want %v", network, v.network, from, err, v.self)
			}
			chats = append(chats, startChat(t, network+" to "+v.network, conn))
		}
	}

	t.Run("off at first", check)
	for _, v := range []*visitor{home, attic, lab} {
		t.Run(v.network+" on", func(t *testing.T) {
			set(t, v, true)
			check(t)
		})
	}
	if len(open) != len(all) {
		t.Fatal("run all subtests together") // the ones below need the ones above
	}

	t.Run("all on", func(t *testing.T) {
		t.Run("MagicDNS name", func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if err := home.ssh(ctx, fmt.Sprintf("polynet.home.test:%d", sshPort)); err != nil {
				t.Error(err)
			}
		})

		// lab's and attic's devices have the same address.
		t.Run("one service", func(t *testing.T) {
			t.Parallel()
			conns := make(map[*visitor]net.Conn)
			for _, v := range all {
				conn, err := v.connect(t, port)
				if err != nil {
					t.Fatal(err)
				}
				conns[v] = conn
			}
			for range 3 {
				atOnce(t, all, func(v *visitor) error {
					from, err := say(conns[v], "I am "+v.network)
					if err == nil && from.Addr() != v.local {
						err = fmt.Errorf("the service sees it at %v, want %v", from.Addr(), v.local)
					}
					if err != nil {
						return fmt.Errorf("%s: %w", v.network, err)
					}
					return nil
				})
			}
			if lab.local == attic.local {
				t.Errorf("lab's and attic's devices are both at %v", lab.local)
			}
		})

		t.Run("service on 127.0.0.1", func(t *testing.T) {
			t.Parallel()
			l, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			port := netip.MustParseAddrPort(l.Addr().String()).Port()
			if conn, err := net.DialTimeout("tcp4", l.Addr().String(), time.Second); err != nil {
				t.Fatal(err)
			} else {
				conn.Close()
			}
			atOnce(t, all, func(v *visitor) error {
				ctx, cancel := context.WithTimeout(t.Context(), refusedAfter)
				defer cancel()
				conn, err := v.dial(ctx, "tcp", v.at(port))
				if err == nil {
					conn.Close()
					return fmt.Errorf("%s: connected to a service that listens on 127.0.0.1 only", v.network)
				}
				return nil
			})
		})

		t.Run("Polynet's DNS server", func(t *testing.T) {
			t.Parallel()
			names := []string{"phone.home", "nas.lab", "nas.attic"}
			for _, name := range names { // it does answer this device
				if got := daemon.RCode(t, dnsServer.String(), name); got != dnsmessage.RCodeSuccess {
					t.Errorf("%s: %v", name, got)
				}
			}
			var queries [][]byte
			for _, name := range names {
				m := dnsmessage.Message{
					Header:    dnsmessage.Header{ID: 7, RecursionDesired: true},
					Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
				}
				q, err := m.Pack()
				if err != nil {
					t.Fatal(err)
				}
				queries = append(queries, q)
			}
			atOnce(t, all, func(v *visitor) error {
				var problems []error
				for _, network := range []string{"udp", "tcp"} {
					ctx, cancel := context.WithTimeout(t.Context(), refusedAfter)
					conn, err := v.dial(ctx, network, v.at(dnsServer.Port()))
					cancel()
					if err != nil {
						if network == "udp" {
							problems = append(problems, err)
						}
						continue // TCP may be refused
					}
					for _, q := range queries {
						if network == "tcp" {
							q = append(binary.BigEndian.AppendUint16(nil, uint16(len(q))), q...)
						}
						conn.Write(q) // fails if the server has closed the connection
					}
					conn.SetReadDeadline(time.Now().Add(refusedAfter))
					buf := make([]byte, 1000)
					if n, _ := conn.Read(buf); n > 0 {
						problems = append(problems, fmt.Errorf("%s: an answer over %s: %x", v.network, network, buf[:n]))
					}
					conn.Close()
				}
				return errors.Join(problems...)
			})
		})
	})

	for _, v := range []*visitor{home, lab, attic} {
		t.Run(v.network+" off", func(t *testing.T) {
			before, err := v.connect(t, port)
			if err != nil {
				t.Fatal(err)
			}
			use := func(when string) {
				t.Helper()
				if from, err := say(before, when); err != nil || from.Addr() != v.local {
					t.Errorf("%s: %s: the connection from %v: %v", v.network, when, from, err)
				}
			}
			use("before the switch")
			set(t, v, false)
			// First of all, whether something new comes in.
			check(t)
			use("after the switch")
			use("and again")
		})
	}
	t.Run("attic on again", func(t *testing.T) {
		set(t, attic, true)
		check(t)
	})
	t.Run("connections from this device", func(t *testing.T) {
		for _, c := range chats {
			c.end(t)
		}
	})

	t.Run("kill", func(t *testing.T) {
		if err := d.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		d.wait(t)
		if ws := d.cmd.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
			t.Errorf("the daemon ended by itself: %v", d.cmd.ProcessState)
		}
		d = files.start(t)
		ready(t)
		var on []string
		for _, n := range d.status(t).Networks {
			if n.Inbound {
				on = append(on, n.Name)
			}
		}
		if !slices.Equal(on, []string{"attic"}) {
			t.Errorf("after killing the daemon, inbound connections are on for %q, want only attic", on)
		}
		check(t)
	})
}
