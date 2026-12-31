package easytier

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
	"github.com/easytier/easytier/easytier-go/platform"
)

var errHostClosed = errors.New("easytier: host is closed")

// Host is the easytier-go Host shared by every EasyTier network in the
// process (docs/decisions.md ADR-019). core creates one, passes it to every
// network and closes it after the networks.
//
// Creating a Host is cheap. The embedded EasyTier core is compiled when the
// first network starts, which takes a few seconds of CPU and about 100 MB of
// memory for a moment, so a process without EasyTier networks never pays for
// it. easytier-go keeps the compiled core in memory only; it cannot be cached
// on disk.
type Host struct {
	logger  *slog.Logger
	redact  *redactor
	sockets *sockets

	mu      sync.Mutex
	closed  bool
	host    *corehost.Host
	attempt *hostAttempt // the creation in progress, if any
}

// hostAttempt is one try at creating the easytier-go Host. err is set before
// done is closed.
type hostAttempt struct {
	done chan struct{}
	err  error
}

// System is what EasyTier's own connections need from this device. It is an
// *osnet.TUN.
type System interface {
	// PhysicalInterface returns the index of the physical interface that
	// leads to the internet, or 0 if there is none.
	PhysicalInterface() int

	// PermitOwn lets this process itself connect to exactly these addresses
	// through the local TUN.
	PermitOwn(tcp, udp []netip.AddrPort) error
}

// NewHost returns a Host whose EasyTier logs go to logger. The logs are not
// about any one network. A nil logger discards them.
//
// EasyTier's own traffic uses the system's PhysicalInterface while netmon finds
// no default route, as when a VPN has it, and on Windows always. If system is
// nil, there is no such traffic then.
func NewHost(logger *slog.Logger, system System) *Host {
	return &Host{logger: logger, redact: newRedactor(), sockets: newSockets(system)}
}

// get returns the easytier-go Host, creating it on first use; callers that
// arrive during the creation wait for it. A failed creation is tried again
// by the next call.
func (h *Host) get(ctx context.Context) (*corehost.Host, error) {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil, errHostClosed
	}
	if h.host != nil {
		host := h.host
		h.mu.Unlock()
		return host, nil
	}
	a := h.attempt
	if a == nil {
		a = &hostAttempt{done: make(chan struct{})}
		h.attempt = a
		go h.create(a)
	}
	h.mu.Unlock()

	select {
	case <-a.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if a.err != nil {
		return nil, a.err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.host == nil {
		return nil, errHostClosed
	}
	return h.host, nil
}

// create runs one attempt. If Close was called meanwhile, it closes the new
// Host itself before reporting, so Close only has to wait for it.
func (h *Host) create(a *hostAttempt) {
	defer close(a.done)
	start := time.Now()
	host, err := newCoreHost(h.logger, h.redact, h.sockets)

	h.mu.Lock()
	h.attempt = nil
	closed := h.closed
	if err == nil && !closed {
		h.host = host
	}
	h.mu.Unlock()

	switch {
	case err != nil:
		a.err = err
	case closed:
		ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
		_ = host.Close(ctx)
		cancel()
		a.err = errHostClosed
	default:
		if h.logger != nil {
			h.logger.Info("started the EasyTier core", "took", time.Since(start).Round(time.Millisecond))
		}
	}
}

// Close closes the easytier-go Host, if it was created, and with it any
// instance still running in it. Networks should be closed first. Close waits
// for a creation in progress. Safe to call twice.
func (h *Host) Close(ctx context.Context) error {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	a, host := h.attempt, h.host
	h.host = nil
	h.mu.Unlock()

	if a != nil {
		select {
		case <-a.done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if host == nil {
		return nil
	}
	return host.Close(ctx)
}

func newCoreHost(logger *slog.Logger, r *redactor, s *sockets) (*corehost.Host, error) {
	ctx := context.Background()
	level := guestLevel(logger)
	opts := corehost.Options{Platform: platform.Services{Sockets: s, DNS: s, Environment: s}}
	if level != corehost.LogLevelOff {
		opts.LogWriter = newLogWriter(logger, r)
	}
	host, err := corehost.New(ctx, opts)
	if err != nil {
		return nil, err
	}
	if err := host.SetLogLevel(ctx, level); err != nil {
		_ = host.Close(ctx)
		return nil, err
	}
	return host, nil
}
