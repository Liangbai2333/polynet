package networktest

import (
	"net"
	"sync"
	"testing"
	"time"
)

// Proxy passes on TCP connections, for tests that need a path that is long or
// that breaks.
type Proxy struct {
	Addr string // where it listens, like "127.0.0.1:49152"

	to    string
	delay time.Duration

	mu    sync.Mutex
	cut   bool
	conns map[net.Conn]bool
}

// StartProxy starts a Proxy to the address to on 127.0.0.1. Everything takes
// delay to get through it, in each direction. It ends with the test.
func StartProxy(t testing.TB, to string, delay time.Duration) *Proxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &Proxy{Addr: l.Addr().String(), to: to, delay: delay, conns: make(map[net.Conn]bool)}
	t.Cleanup(func() {
		l.Close()
		p.Cut()
	})
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go p.serve(c)
		}
	}()
	return p
}

// Cut closes the connections through p, and new ones as soon as they come,
// until Restore.
func (p *Proxy) Cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cut = true
	for c := range p.conns {
		c.Close()
	}
}

// Restore ends Cut.
func (p *Proxy) Restore() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cut = false
}

// add makes Cut close c, and reports false if it already should have.
func (p *Proxy) add(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cut {
		return false
	}
	p.conns[c] = true
	return true
}

func (p *Proxy) remove(c net.Conn) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.conns, c)
}

func (p *Proxy) serve(from net.Conn) {
	defer from.Close()
	if !p.add(from) {
		return
	}
	defer p.remove(from)
	to, err := net.Dial("tcp", p.to)
	if err != nil {
		return
	}
	defer to.Close()
	if !p.add(to) {
		return
	}
	defer p.remove(to)
	var wg sync.WaitGroup
	wg.Go(func() { p.pass(to, from) })
	wg.Go(func() { p.pass(from, to) })
	wg.Wait()
}

// pass copies src to dst, delay later, until either is closed.
func (p *Proxy) pass(dst, src net.Conn) {
	type chunk struct {
		b  []byte
		at time.Time
	}
	chunks := make(chan chunk, 1<<10)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer dst.Close() // ends the read in the other pass
		for c := range chunks {
			time.Sleep(time.Until(c.at))
			if _, err := dst.Write(c.b); err != nil {
				src.Close() // ends the read below
				for range chunks {
				}
				return
			}
		}
	}()
	for {
		b := make([]byte, 32<<10)
		n, err := src.Read(b)
		if n > 0 {
			chunks <- chunk{b[:n], time.Now().Add(p.delay)}
		}
		if err != nil {
			break
		}
	}
	close(chunks)
	<-done
}
