package dns

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/router"
)

const (
	// queryTimeout is how long a network's resolver has to answer.
	queryTimeout = 5 * time.Second

	// maxAsks is how many times one query may ask the networks' resolvers.
	// It asks again if a network changes before the answer is out.
	maxAsks = 5

	// idleTimeout is how long a TCP connection may take to send the next
	// query, and to take an answer.
	idleTimeout = 10 * time.Second

	// maxWaiting is how many queries may wait for one network's resolver, so
	// that a slow one gets in nobody else's way. The others get an error at
	// once. tsnet does not take more at a time either.
	maxWaiting = 256

	// Over these limits, queries are dropped and connections closed. Those
	// that wait for a network's resolver do not count.
	maxQueries = 256 // over UDP, at the same time
	maxConns   = 64  // each does one query at a time
)

// Server answers queries. Its methods are safe for concurrent use.
type Server struct {
	log *slog.Logger

	ctx     context.Context // done after Close
	cancel  context.CancelFunc
	serving sync.WaitGroup // calls of Serve

	mu      sync.Mutex // also held for cancel, so that serving does not grow after it
	table   *Table
	said    memory               // all of it comes from table or still agrees with it
	waiting map[*router.Port]int // how many queries wait for each network's resolver
}

// NewServer returns a server that refuses every name until SetTable. It
// answers everybody who can reach the sockets that Serve gets. Peers must not
// be able to, or they would learn the names in other networks (ADR-033).
func NewServer(logger *slog.Logger) *Server {
	s := &Server{log: logger, table: &Table{}, said: make(memory), waiting: make(map[*router.Port]int)}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	return s
}

// SetTable replaces the table. Every answer given after it returns comes
// from t.
//
// It reports whether the system's cache may be stale: whether an answer from
// the last two minutes might be another one now, so that a name may lead to
// the wrong device, or seem to be missing. The caller should empty the cache
// then. The next call does not report the same answers again.
func (s *Server) SetTable(t *Table) (stale bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range t.ignored {
		if !slices.Contains(s.table.ignored, c) {
			s.log.Debug("ignoring a domain that a network may not have", "network", c.network, "domain", c.domain)
		}
	}
	stale = s.said.replace(s.table, t, time.Now())
	s.table = t
	return stale
}

func (s *Server) currentTable() *Table {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.table
}

// remember notes that a, which comes from t, is the answer about name. It
// reports false if there is a new table already. a must not be used then:
// SetTable did not check it.
func (s *Server) remember(t *Table, name string, a answer) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.table != t {
		return false
	}
	s.said.add(t, name, a, time.Now())
	return true
}

// Close ends all calls of Serve and waits for them. Queries that wait for a
// network's resolver are given up. Safe to call twice.
func (s *Server) Close() error {
	s.mu.Lock()
	s.cancel()
	s.mu.Unlock()
	s.serving.Wait()
	return nil
}

// Serve answers queries that arrive at pc and l until Close, and then
// returns nil. It closes both in any case. If something else closes one of
// them, it returns an error.
func (s *Server) Serve(pc net.PacketConn, l net.Listener) error {
	defer pc.Close()
	defer l.Close()
	s.mu.Lock()
	if s.ctx.Err() != nil {
		s.mu.Unlock()
		return nil
	}
	s.serving.Add(1)
	s.mu.Unlock()
	defer s.serving.Done()

	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		pc.Close()
		l.Close()
	})
	defer stop()

	var wg sync.WaitGroup
	var udpErr, tcpErr error
	wg.Go(func() {
		defer cancel()
		udpErr = s.serveUDP(ctx, pc, &wg)
	})
	wg.Go(func() {
		defer cancel()
		tcpErr = s.serveTCP(ctx, l, &wg)
	})
	wg.Wait()
	if s.ctx.Err() != nil {
		return nil
	}
	return errors.Join(udpErr, tcpErr)
}

// serveUDP answers the queries that arrive at pc until it is closed. It adds
// the goroutines that do so to wg.
func (s *Server) serveUDP(ctx context.Context, pc net.PacketConn, wg *sync.WaitGroup) error {
	var busy atomic.Int32
	buf := make([]byte, 65535)
	var r retry
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if err := r.wait(ctx, s.log, err); err != nil {
				return err
			}
			continue
		}
		r = retry{}
		if busy.Load() >= maxQueries {
			continue
		}
		busy.Add(1)
		raw := bytes.Clone(buf[:n])
		wg.Go(func() {
			defer busy.Add(-1)
			if resp := s.respond(ctx, raw, true, &busy); resp != nil {
				pc.WriteTo(resp, from) // the client asks again if this fails
			}
		})
	}
}

// serveTCP answers the queries on connections to l until it is closed. It
// adds the goroutines that do so to wg.
func (s *Server) serveTCP(ctx context.Context, l net.Listener, wg *sync.WaitGroup) error {
	var busy atomic.Int32
	var r retry
	for {
		c, err := l.Accept()
		if err != nil {
			if err := r.wait(ctx, s.log, err); err != nil {
				return err
			}
			continue
		}
		r = retry{}
		if busy.Load() >= maxConns {
			c.Close()
			continue
		}
		busy.Add(1)
		wg.Go(func() {
			defer busy.Add(-1)
			s.serveConn(ctx, c, &busy)
		})
	}
}

// serveConn answers the queries on one connection, one after another. busy
// counts the connection.
func (s *Server) serveConn(ctx context.Context, c net.Conn, busy *atomic.Int32) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	for {
		c.SetReadDeadline(time.Now().Add(idleTimeout))
		var size [2]byte
		if _, err := io.ReadFull(c, size[:]); err != nil {
			return
		}
		raw := make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(c, raw); err != nil {
			return
		}
		resp := s.respond(ctx, raw, false, busy)
		if resp == nil {
			return
		}
		c.SetWriteDeadline(time.Now().Add(idleTimeout))
		if _, err := c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(resp))), resp...)); err != nil {
			return
		}
	}
}

// retry spaces out attempts after errors that may pass, like having too many
// open files.
type retry struct{ delay time.Duration }

// wait waits before the next attempt after err. It returns err if there is
// no point in another one.
func (r *retry) wait(ctx context.Context, logger *slog.Logger, err error) error {
	if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
		return err
	}
	if r.delay == 0 {
		logger.Warn("cannot receive DNS queries, trying again", "error", err)
	}
	r.delay = min(max(2*r.delay, 5*time.Millisecond), time.Second)
	select {
	case <-ctx.Done():
		return err
	case <-time.After(r.delay):
		return nil
	}
}

// respond returns the response to a query, or nil if there must be none.
// busy counts the query, or the connection that it came on. It does not while
// the query waits for a network's resolver.
func (s *Server) respond(ctx context.Context, raw []byte, udp bool, busy *atomic.Int32) []byte {
	q, ok := parseQuery(raw)
	if !ok {
		return nil
	}
	a := answer{rcode: q.rcode}
	if a.rcode == dnsmessage.RCodeSuccess {
		a = s.answer(ctx, q.header.ID, q.questions[0], busy)
		if ctx.Err() != nil {
			return nil // given up, which says nothing about the name
		}
	}
	return q.response(a, udp)
}

// answer answers one question. busy is as for respond.
func (s *Server) answer(ctx context.Context, id uint16, q dnsmessage.Question, busy *atomic.Int32) answer {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	name := canonical(q.Name.String())
	var r reply
	for asks := 0; ; {
		t := s.currentTable()
		a, ask := t.answer(q, r)
		if ask != nil {
			var msg *dnsmessage.Message
			err := errors.New("the networks keep changing")
			if asks < maxAsks {
				asks++
				msg, err = s.ask(ctx, ask, id, q, busy)
			}
			if err != nil {
				s.log.Debug("no answer from the network's resolver", "network", ask.Name, "name", name, "error", err)
			}
			r = reply{ask, msg}
			continue
		}
		if s.remember(t, name, a) {
			return a
		}
	}
}

// ask asks m's resolver q, unless too many queries wait for it already. busy
// is as for respond.
func (s *Server) ask(ctx context.Context, m *member, id uint16, q dnsmessage.Question, busy *atomic.Int32) (*dnsmessage.Message, error) {
	if !s.wait(m.Port) {
		return nil, errors.New("too many queries wait for it")
	}
	busy.Add(-1)
	defer func() {
		busy.Add(1)
		s.waited(m.Port)
	}()
	return m.ask(ctx, id, q)
}

// wait counts a query that is about to wait for p's resolver. It reports
// false if there are too many. Otherwise, waited must be called afterwards.
func (s *Server) wait(p *router.Port) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting[p] >= maxWaiting {
		return false
	}
	s.waiting[p]++
	return true
}

func (s *Server) waited(p *router.Port) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting[p]--; s.waiting[p] == 0 {
		delete(s.waiting, p)
	}
}
