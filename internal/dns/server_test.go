package dns

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// running is a Server on sockets at 127.0.0.1.
type running struct {
	*Server
	udp, tcp string // addresses
	served   chan error
}

func serve(t *testing.T, s *Server) *running {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r := &running{s, pc.LocalAddr().String(), l.Addr().String(), make(chan error, 1)}
	go func() { r.served <- s.Serve(pc, l) }()
	t.Cleanup(func() { s.Close() })
	return r
}

// dial connects to the server. The connection breaks after a while, so that
// tests cannot hang.
func (r *running) dial(t testing.TB, network string) net.Conn {
	t.Helper()
	addr := r.udp
	if network == "tcp" {
		addr = r.tcp
	}
	c, err := net.Dial(network, addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	c.SetDeadline(time.Now().Add(30 * time.Second))
	return c
}

// client returns the resolver of the standard library, asking r only.
func (r *running) client() *net.Resolver {
	return &net.Resolver{PreferGo: true, StrictErrors: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		addr := r.udp
		if strings.HasPrefix(network, "tcp") {
			addr = r.tcp
		}
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}}
}

func frame(msg []byte) []byte {
	return append(binary.BigEndian.AppendUint16(nil, uint16(len(msg))), msg...)
}

func readFrame(c io.Reader) ([]byte, error) {
	var size [2]byte
	if _, err := io.ReadFull(c, size[:]); err != nil {
		return nil, err
	}
	msg := make([]byte, binary.BigEndian.Uint16(size[:]))
	_, err := io.ReadFull(c, msg)
	return msg, err
}

// TestStandardClient uses the resolver that Go programs use.
func TestStandardClient(t *testing.T) {
	w := newWorld()
	text := make([]string, 20)
	for i := range text {
		text[i] = fmt.Sprintf("%02d%s", i, strings.Repeat("x", 100))
	}
	w.corp.Resolver = respondWith(func(m *dnsmessage.Message) {
		switch q := m.Questions[0]; {
		case q.Type == dnsmessage.TypeTXT:
			for _, s := range text {
				m.Answers = append(m.Answers, record("big.corp.example.com 60 TXT "+s))
			}
		case plain(q.Name) == "www.corp.example.com":
			m.Answers = records("www.corp.example.com 60 CNAME db.corp-net.ts.net", "db.corp-net.ts.net 60 A 100.64.0.1")
		default:
			m.RCode = dnsmessage.RCodeNameError
			m.Authorities = records("corp.example.com 60 SOA 60")
		}
	})
	r := serve(t, w.server()).client()

	for name, want := range map[string]string{
		"db.home.":              "100.64.0.1",
		"db.corp.":              "198.19.1.0",
		"laptop.home.":          "198.19.0.1",
		"www.corp.example.com.": "198.19.1.0",
	} {
		got, err := r.LookupHost(t.Context(), name)
		if err != nil || !slices.Equal(got, []string{want}) {
			t.Errorf("%s: %v, %v; want %s", name, got, err, want)
		}
	}
	for _, name := range []string{"nobody.home.", "x.corp.example.com.", "home."} {
		_, err := r.LookupHost(t.Context(), name)
		var de *net.DNSError
		if !errors.As(err, &de) || !de.IsNotFound {
			t.Errorf("%s: %v, want not found", name, err)
		}
	}
	// home's resolver fails.
	_, err := r.LookupHost(t.Context(), "www.home.example.com.")
	var de *net.DNSError
	if !errors.As(err, &de) || !de.IsTemporary {
		t.Errorf("www.home.example.com: %v, want a temporary error", err)
	}
	// Too long for UDP.
	got, err := r.LookupTXT(t.Context(), "big.corp.example.com.")
	if err != nil || !slices.Equal(got, text) {
		t.Errorf("TXT: %d records, %v; want %d", len(got), err, len(text))
	}
}

// TestConnection sends several queries over one TCP connection.
func TestConnection(t *testing.T) {
	c := serve(t, newWorld().server()).dial(t, "tcp")
	names := []string{"db.home", "db.corp", "two.corp", "nobody.home", "laptop.home"}
	want := []string{"[100.64.0.1]", "[198.19.1.0]", "[100.64.0.6 198.19.1.1]", "[]", "[198.19.0.1]"}

	// All at once, in pieces that do not match the queries.
	var all []byte
	for _, name := range names {
		all = append(all, frame(newQuery(name, "A"))...)
	}
	go func() {
		for b := range slices.Chunk(all, 25) {
			c.Write(b)
			time.Sleep(time.Millisecond)
		}
	}()
	for i, name := range names {
		resp, err := readFrame(c)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(addresses(unpack(t, newQuery(name, "A"), resp))); got != want[i] {
			t.Errorf("%s: %s, want %s", name, got, want[i])
		}
	}

	// What is not a query ends the connection.
	c.Write(frame([]byte("GET / HTTP")))
	if b, err := io.ReadAll(c); err != nil && !errors.Is(err, syscall.ECONNRESET) || len(b) > 0 {
		t.Errorf("after garbage: %q, %v; want the end", b, err)
	}
}

// packets is a net.PacketConn that delivers what is sent to in, and has what
// was written in out.
type packets struct {
	in, out chan packet
	closed  chan struct{}
	once    sync.Once
}

type packet struct {
	data []byte
	addr net.Addr
	err  error // instead
}

func newPackets() *packets {
	return &packets{in: make(chan packet), out: make(chan packet, 1000), closed: make(chan struct{})}
}

func (p *packets) ReadFrom(b []byte) (int, net.Addr, error) {
	select {
	case <-p.closed:
		return 0, nil, net.ErrClosed
	case pkt := <-p.in:
		return copy(b, pkt.data), pkt.addr, pkt.err
	}
}

func (p *packets) WriteTo(b []byte, a net.Addr) (int, error) {
	select {
	case <-p.closed:
		return 0, net.ErrClosed
	case p.out <- packet{data: slices.Clone(b), addr: a}:
		return len(b), nil
	}
}

func (p *packets) Close() error                     { p.once.Do(func() { close(p.closed) }); return nil }
func (p *packets) LocalAddr() net.Addr              { return &net.UDPAddr{} }
func (p *packets) SetDeadline(time.Time) error      { return nil }
func (p *packets) SetReadDeadline(time.Time) error  { return nil }
func (p *packets) SetWriteDeadline(time.Time) error { return nil }

// conns is a net.Listener that accepts what is sent to it.
type conns struct {
	in     chan accepted
	closed chan struct{}
	once   sync.Once
}

type accepted struct {
	net.Conn
	addr net.Addr
	err  error // instead
}

func (a accepted) RemoteAddr() net.Addr { return a.addr }

func newConns() *conns { return &conns{in: make(chan accepted), closed: make(chan struct{})} }

func (l *conns) Accept() (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	case c := <-l.in:
		if c.err != nil {
			return nil, c.err
		}
		return c, nil
	}
}

func (l *conns) Close() error   { l.once.Do(func() { close(l.closed) }); return nil }
func (l *conns) Addr() net.Addr { return &net.TCPAddr{} }

// connect makes a connection from addr and returns its other end.
func (l *conns) connect(addr string) net.Conn {
	client, server := net.Pipe()
	l.in <- accepted{Conn: server, addr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort(addr))}
	return client
}

func udpAddr(s string) net.Addr { return net.UDPAddrFromAddrPort(netip.MustParseAddrPort(s)) }

// TestLimits has a network whose resolver does not answer. That may not keep
// other queries from getting answers.
func TestLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		home := &resolver{f: func(ctx context.Context, _ []byte) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		w.home.Resolver = home
		w.corp.Resolver = respondRecords("x.corp.example.com 5 A 203.0.113.5")
		s := w.server()
		pc, l := newPackets(), newConns()
		go s.Serve(pc, l)

		client := udpAddr("127.0.0.1:4242")
		// These ask over UDP or over a new connection, and return the
		// response, which must come at once.
		udp := func(query []byte) dnsmessage.Message {
			t.Helper()
			start := time.Now()
			pc.in <- packet{data: query, addr: client}
			p := <-pc.out
			if d := time.Since(start); d > 0 {
				t.Errorf("UDP: an answer after %v", d)
			}
			return unpack(t, query, p.data)
		}
		tcp := func(query []byte) dnsmessage.Message {
			t.Helper()
			start := time.Now()
			c := l.connect("127.0.0.1:4242")
			defer c.Close()
			c.Write(frame(query))
			resp, err := readFrame(c)
			if d := time.Since(start); err != nil || d > 0 {
				t.Fatalf("TCP: %v after %v", err, d)
			}
			return unpack(t, query, resp)
		}
		slow := newQuery("www.home.example.com", "A")
		others := [][]byte{newQuery("db.home", "A"), newQuery("x.corp.example.com", "A")}
		answered := func(when string) {
			t.Helper()
			for _, q := range others {
				if m := udp(q); len(m.Answers) != 1 {
					t.Errorf("%s, UDP: %s", when, m.GoString())
				}
				if m := tcp(q); len(m.Answers) != 1 {
					t.Errorf("%s, TCP: %s", when, m.GoString())
				}
			}
		}

		// More connections than there may be, but all of them wait.
		var waiting []net.Conn
		for range maxConns + 10 {
			c := l.connect("127.0.0.1:4242")
			c.Write(frame(slow))
			waiting = append(waiting, c)
			synctest.Wait() // it counts until it waits
		}
		for range maxWaiting - len(waiting) - 1 {
			pc.in <- packet{data: slow, addr: client}
		}
		synctest.Wait()
		answered("one query fewer than may wait")
		pc.in <- packet{data: slow, addr: client}
		synctest.Wait()
		if n := home.calls.Load(); n != maxWaiting || len(pc.out) > 0 {
			t.Errorf("%d queries passed on, %d answered; want %d and 0", n, len(pc.out), maxWaiting)
		}
		answered("as many queries as may wait")
		for range 10 {
			if m := udp(slow); m.RCode != dnsmessage.RCodeServerFailure {
				t.Errorf("one more query over UDP: %v", m.RCode)
			}
			if m := tcp(slow); m.RCode != dnsmessage.RCodeServerFailure {
				t.Errorf("one more query over TCP: %v", m.RCode)
			}
		}
		answered("more queries than may wait")
		if n := home.calls.Load(); n != maxWaiting {
			t.Errorf("%d queries passed on, want %d", n, maxWaiting)
		}

		synctest.Wait()
		var idle []net.Conn
		for range maxConns {
			idle = append(idle, l.connect("127.0.0.1:4242"))
		}
		refused := func(when string) {
			t.Helper()
			start := time.Now()
			if _, err := l.connect("127.0.0.1:4242").Read(make([]byte, 1)); err != io.EOF || time.Since(start) > 0 {
				t.Errorf("connection over the limit, %s: %v after %v", when, err, time.Since(start))
			}
		}
		refused("while others wait")

		// The connections that waited count again after their answers.
		time.Sleep(queryTimeout)
		synctest.Wait()
		if want := maxWaiting - len(waiting); len(pc.out) != want {
			t.Errorf("%d answers after the timeout, want %d", len(pc.out), want)
		}
		for len(pc.out) > 0 {
			if m := unpack(t, slow, (<-pc.out).data); m.RCode != dnsmessage.RCodeServerFailure {
				t.Fatalf("%v, want a failure", m.RCode)
			}
		}
		for _, c := range idle {
			c.Close()
		}
		for _, c := range waiting {
			if resp, err := readFrame(c); err != nil || unpack(t, slow, resp).RCode != dnsmessage.RCodeServerFailure {
				t.Fatalf("%x, %v; want a failure", resp, err)
			}
		}
		synctest.Wait()
		refused("after the others waited")
		for _, c := range waiting {
			c.Close()
		}
		synctest.Wait()
		answered("after the timeout")
		if len(s.waiting) > 0 {
			t.Errorf("still waiting: %v", s.waiting)
		}
		pc.in <- packet{data: slow, addr: client}
		synctest.Wait()
		if n := home.calls.Load(); n != maxWaiting+1 {
			t.Errorf("after the timeout, %d queries passed on, want %d", n, maxWaiting+1)
		}
		time.Sleep(queryTimeout)
		<-pc.out

		// Idle connections are closed after a while.
		idle = idle[:0]
		for range maxConns {
			idle = append(idle, l.connect("127.0.0.1:4242"))
		}
		refused("while others are idle")
		time.Sleep(idleTimeout)
		for _, c := range idle {
			if _, err := c.Read(make([]byte, 1)); err != io.EOF {
				t.Fatalf("idle connection: %v", err)
			}
		}
		synctest.Wait()
		answered("after the others were idle")

		// Queries that are not answered as fast as they come are dropped.
		synctest.Wait()
		s.mu.Lock()
		for range maxQueries + 10 {
			pc.in <- packet{data: others[0], addr: client}
		}
		// The server is done with those once it takes another one. This is no
		// query, so it gets no answer.
		pc.in <- packet{data: []byte("x"), addr: client}
		s.mu.Unlock()
		synctest.Wait()
		if len(pc.out) != maxQueries {
			t.Errorf("%d answers at the same time, want %d", len(pc.out), maxQueries)
		}
		s.Close()
	})
}

// TestIdle checks when connections are closed.
func TestIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newWorld().server()
		pc, l := newPackets(), newConns()
		go s.Serve(pc, l)
		query := frame(newQuery("db.home", "A"))
		for _, tt := range []struct {
			name string
			f    func(c net.Conn)
			want time.Duration // until the connection is closed
		}{
			{"nothing", func(net.Conn) {}, idleTimeout},
			{"queries", func(c net.Conn) {
				for range 5 {
					time.Sleep(idleTimeout - time.Second)
					c.Write(query)
					if _, err := readFrame(c); err != nil {
						t.Error(err)
					}
				}
			}, 5*(idleTimeout-time.Second) + idleTimeout},
			{"one byte at a time", func(c net.Conn) {
				go func() {
					for _, b := range query {
						c.Write([]byte{b})
						time.Sleep(700 * time.Millisecond)
					}
				}()
			}, idleTimeout},
			{"a client that does not read", func(c net.Conn) {
				c.Write(query)
				time.Sleep(idleTimeout + time.Second)
			}, idleTimeout + time.Second},
		} {
			start := time.Now()
			c := l.connect("127.0.0.1:4242")
			tt.f(c)
			_, err := c.Read(make([]byte, 1))
			if d := time.Since(start); err != io.EOF || d != tt.want {
				t.Errorf("%s: %v after %v, want the end after %v", tt.name, err, d, tt.want)
			}
		}
		s.Close()
	})
}

// TestConcurrent asks over UDP and TCP while the table changes.
func TestConcurrent(t *testing.T) {
	first := newWorld()
	first.corp.Resolver = respondRecords("x.corp.example.com 5 A 100.64.0.1")
	second := first.clone()
	second.corpRanges[0].Local = prefix("198.19.1.9/32")
	tables := []*Table{first.table(), second.table()}
	s := NewServer(quiet)
	s.SetTable(tables[0])
	r := serve(t, s)

	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Go(func() {
		for i := 1; ; i++ {
			select {
			case <-done:
				return
			case <-time.After(100 * time.Microsecond):
				s.SetTable(tables[i%2])
			}
		}
	})
	locals := []string{"198.19.1.0", "198.19.1.9"}
	var askers sync.WaitGroup
	for i := range 8 {
		network, name := "udp", "db.corp"
		if i%2 == 1 {
			network = "tcp"
		}
		if i%4 > 1 {
			name = "x.corp.example.com"
		}
		c := r.dial(t, network)
		askers.Go(func() {
			q := newQuery(name, "A")
			for range 300 {
				var resp []byte
				var err error
				if network == "udp" {
					c.Write(q)
					resp = make([]byte, 1232)
					var n int
					n, err = c.Read(resp)
					resp = resp[:n]
				} else {
					c.Write(frame(q))
					resp, err = readFrame(c)
				}
				if err != nil {
					t.Errorf("%s over %s: %v", name, network, err)
					return
				}
				if got := addresses(unpack(t, q, resp)); len(got) != 1 || !slices.Contains(locals, got[0]) {
					t.Errorf("%s over %s: %v", name, network, got)
				}
			}
		})
	}
	askers.Wait()
	close(done)
	wg.Wait()
	// Now the table does not change any more.
	for i, table := range tables {
		s.SetTable(table)
		if got := addresses(exchange(t, s, "x.corp.example.com", "A")); !slices.Equal(got, locals[i:i+1]) {
			t.Errorf("table %d: %v", i, got)
		}
	}
}

// TestClose closes a server with work to do.
func TestClose(t *testing.T) {
	w := newWorld()
	asked := make(chan struct{}, 2)
	w.home.Resolver = &resolver{f: func(ctx context.Context, _ []byte) ([]byte, error) {
		asked <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	r := serve(t, w.server())
	u, c, idle := r.dial(t, "udp"), r.dial(t, "tcp"), r.dial(t, "tcp")
	idle.Write(frame(newQuery("db.home", "A")))
	if _, err := readFrame(idle); err != nil {
		t.Fatal(err)
	}
	u.Write(newQuery("www.home.example.com", "A"))
	c.Write(frame(newQuery("www.home.example.com", "A")))
	<-asked
	<-asked

	start := time.Now()
	r.Close()
	if d := time.Since(start); d > queryTimeout/2 {
		t.Errorf("Close took %v", d)
	}
	select {
	case err := <-r.served:
		if err != nil {
			t.Errorf("Serve returned %v", err)
		}
	case <-time.After(time.Second):
		t.Error("Serve is still running")
	}
	left := goroutines()
	for i := 0; left != "" && i < 100; i++ {
		time.Sleep(time.Millisecond) // the functions that close the sockets may still be returning
		left = goroutines()
	}
	if left != "" {
		t.Errorf("still running after Close:\n%s", left)
	}
	for name, c := range map[string]net.Conn{"busy": c, "idle": idle} {
		if n, err := c.Read(make([]byte, 1)); n > 0 || err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("%s connection: read %d, %v", name, n, err)
		}
	}
	if c, err := net.Dial("tcp4", r.tcp); err == nil {
		c.Close()
		t.Error("TCP still accepts connections")
	}
	if pc, err := net.ListenPacket("udp4", r.udp); err != nil {
		t.Errorf("the UDP port is still used: %v", err)
	} else {
		pc.Close()
	}

	r.Close()
	pc, l := newPackets(), newConns()
	if err := r.Serve(pc, l); err != nil {
		t.Errorf("Serve after Close: %v", err)
	}
	<-pc.closed
	<-l.closed
}

// goroutines returns the stacks of goroutines that a Server started.
func goroutines() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var left []string
	for g := range strings.SplitSeq(string(buf), "\n\n") {
		if strings.Contains(g, "dns.(*Server).") && !strings.Contains(g, "testing.tRunner(") {
			left = append(left, g)
		}
	}
	return strings.Join(left, "\n\n")
}

// TestSocketErrors has sockets that fail.
func TestSocketErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log strings.Builder
		s := NewServer(slog.New(slog.NewTextHandler(&log, nil)))
		w := newWorld()
		w.home.Resolver = &resolver{f: func(ctx context.Context, _ []byte) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		s.SetTable(w.table())
		pc, l := newPackets(), newConns()
		served := make(chan error, 1)
		go func() { served <- s.Serve(pc, l) }()

		start := time.Now()
		for range 20 {
			pc.in <- packet{err: syscall.ENOBUFS}
			l.in <- accepted{err: syscall.EMFILE}
		}
		query := newQuery("db.home", "A")
		pc.in <- packet{data: query, addr: udpAddr("127.0.0.1:4242")}
		<-pc.out
		c := l.connect("127.0.0.1:4242")
		c.Write(frame(query))
		if _, err := readFrame(c); err != nil {
			t.Error(err)
		}
		c.Close()
		if d := time.Since(start); d < 10*time.Second || d > 20*time.Second {
			t.Errorf("20 errors took %v", d)
		}
		if n := strings.Count(log.String(), "level=WARN"); n != 2 {
			t.Errorf("%d warnings, want 2:\n%s", n, log.String())
		}

		// Somebody else closes a socket. Serve does not wait for a query.
		pc.in <- packet{data: newQuery("www.home.example.com", "A"), addr: udpAddr("127.0.0.1:4242")}
		start = time.Now()
		pc.Close()
		if err, d := <-served, time.Since(start); !errors.Is(err, net.ErrClosed) || d > 0 {
			t.Errorf("Serve returned %v after %v", err, d)
		}
		<-l.closed
		s.Close()
	})
}

// TestLogs checks that names appear only at debug level.
func TestLogs(t *testing.T) {
	for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
		var log strings.Builder
		s := NewServer(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: level})))
		w := newWorld()
		w.home.Status.DNSDomains = []string{"com", "example.com"}
		s.SetTable(w.table())
		s.SetTable(w.table()) // says nothing new
		exchange(t, s, "secret.example.com", "A")
		exchange(t, s, "secret.home", "A")
		exchange(t, s, "secret.example.org", "A")
		got := log.String()
		if level == slog.LevelInfo {
			if got != "" {
				t.Errorf("logged %s", got)
			}
		} else if strings.Count(got, "domain=com") != 1 || strings.Count(got, "name=secret.example.com") != 1 {
			t.Errorf("at debug level, logged %s", got)
		}
	}
}
