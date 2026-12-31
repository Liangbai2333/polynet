// Package networktest provides fake networks for testing code that runs
// networks, like core. The test sets the status; the fake records the calls
// it receives.
package networktest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

// Call is a method call a fake received.
type Call struct {
	Method  string // "Start", "Close", "SystemChanged", "Login" or "Logout"
	AuthKey string // Login's auth key
	Slept   bool   // SystemChanged's argument
}

// Network is a fake network.Network. It does not implement
// network.Authenticator; see LoginNetwork.
//
// Like the real networks, Close sets the state to Stopped, and Changed
// receives nothing after Close.
type Network struct {
	name    string
	changed chan struct{}

	mu       sync.Mutex
	status   network.Status
	calls    []Call
	startErr error
	onCall   func(Call)
	onPing   func(ctx context.Context, peerID string) (time.Duration, bool)
	started  bool
	closed   bool
}

var _ network.Network = (*Network)(nil)

// New returns a stopped fake network called name.
func New(name string) *Network {
	return &Network{name: name, changed: make(chan struct{}, 1)}
}

// Name returns the name passed to New.
func (n *Network) Name() string { return n.name }

// Start records the call and returns the error set by SetStartError. It
// does not change the status. As with the real networks, Start fails if
// ctx is done, on a second call and after Close.
func (n *Network) Start(ctx context.Context) error {
	n.mu.Lock()
	err := n.startErr
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case n.closed:
		err = errors.New("networktest: closed")
	case n.started:
		err = errors.New("networktest: already started")
	}
	n.started = true
	n.mu.Unlock()
	n.record(Call{Method: "Start"})
	return err
}

// Close records the call and sets the state to Stopped. Safe to call twice;
// only the first call is recorded.
func (n *Network) Close() error {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		return nil
	}
	n.closed = true
	n.status = network.Status{State: network.Stopped}
	n.mu.Unlock()
	// Drop a pending signal: none is received after Close.
	select {
	case <-n.changed:
	default:
	}
	n.record(Call{Method: "Close"})
	return nil
}

// Status returns the status set by SetStatus.
func (n *Network) Status() network.Status {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.status
}

// Changed receives a value after SetStatus.
func (n *Network) Changed() <-chan struct{} { return n.changed }

// SystemChanged records the call.
func (n *Network) SystemChanged(slept bool) {
	n.record(Call{Method: "SystemChanged", Slept: slept})
}

// SetStatus replaces the status and signals Changed, unless the network is
// closed. The caller must not modify s afterwards.
func (n *Network) SetStatus(s network.Status) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed {
		return
	}
	n.status = s
	select {
	case n.changed <- struct{}{}:
	default:
	}
}

// SetStartError makes Start return err.
func (n *Network) SetStartError(err error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.startErr = err
}

// OnCall makes the fake call f after recording each call, without holding
// any lock, so f may call the fake.
func (n *Network) OnCall(f func(Call)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.onCall = f
}

// OnPing makes Ping return what f does. Without it, no peer answers. Pings are
// not in Calls.
func (n *Network) OnPing(f func(ctx context.Context, peerID string) (time.Duration, bool)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.onPing = f
}

// Ping calls the function set by OnPing.
func (n *Network) Ping(ctx context.Context, peerID string) (time.Duration, bool) {
	n.mu.Lock()
	f := n.onPing
	n.mu.Unlock()
	if f == nil {
		return 0, false
	}
	return f(ctx, peerID)
}

// Calls returns the calls received so far, in order.
func (n *Network) Calls() []Call {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.calls)
}

// Methods returns the methods of the calls received so far, in order.
func (n *Network) Methods() []string {
	var m []string
	for _, c := range n.Calls() {
		m = append(m, c.Method)
	}
	return m
}

// Send drops the packet.
func (n *Network) Send([]byte) bool { return false }

// Closed reports whether Close was called.
func (n *Network) Closed() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.closed
}

func (n *Network) record(c Call) {
	n.mu.Lock()
	n.calls = append(n.calls, c)
	f := n.onCall
	n.mu.Unlock()
	if f != nil {
		f(c)
	}
}

// LoginNetwork is a fake network that also implements
// network.Authenticator, like a tailnet.
type LoginNetwork struct {
	*Network

	authMu    sync.Mutex
	loginErr  error
	logoutErr error
	logout    func(context.Context) error
}

var _ network.Authenticator = (*LoginNetwork)(nil)

// NewLogin returns a stopped fake network called name that accepts logins.
func NewLogin(name string) *LoginNetwork {
	return &LoginNetwork{Network: New(name)}
}

// Login records the call and returns the error set by SetLoginError.
func (n *LoginNetwork) Login(_ context.Context, authKey string) error {
	n.record(Call{Method: "Login", AuthKey: authKey})
	n.authMu.Lock()
	defer n.authMu.Unlock()
	return n.loginErr
}

// Logout records the call. It then runs the function set by SetLogout, if
// any, and returns its error; otherwise it returns the error set by
// SetLogoutError.
func (n *LoginNetwork) Logout(ctx context.Context) error {
	n.record(Call{Method: "Logout"})
	n.authMu.Lock()
	f, err := n.logout, n.logoutErr
	n.authMu.Unlock()
	if f != nil {
		return f(ctx)
	}
	return err
}

// SetLoginError makes Login return err.
func (n *LoginNetwork) SetLoginError(err error) {
	n.authMu.Lock()
	defer n.authMu.Unlock()
	n.loginErr = err
}

// SetLogoutError makes Logout return err.
func (n *LoginNetwork) SetLogoutError(err error) {
	n.authMu.Lock()
	defer n.authMu.Unlock()
	n.logoutErr = err
}

// SetLogout makes Logout run f, for example to wait for the context.
func (n *LoginNetwork) SetLogout(f func(context.Context) error) {
	n.authMu.Lock()
	defer n.authMu.Unlock()
	n.logout = f
}
