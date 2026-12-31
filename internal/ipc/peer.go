package ipc

import (
	"context"
	"net"
	"sync"

	"github.com/liangbai2333/polynet/internal/problem"
)

// peer is the account of the program at the other end of a connection. Each
// system has its own way to find out, in peer_unix.go and peer_windows.go; what
// follows from it is the same everywhere, see allowed.
type peer struct {
	id    string // the user ID, or on Windows the security identifier (SID)
	name  string // "" if it is not known; on Unix, operators are compared with it
	admin bool   // root, on Windows the system, or an administrator
}

// allowed says whether p may use Polynet (docs/decisions.md ADR-025, ADR-042).
// self is the ID of the account that this process runs as.
func allowed(p peer, operators []string, dev bool, self string) bool {
	if dev {
		return p.id == self
	}
	return p.admin || isOperator(p, operators)
}

// Account is a user account on this computer, as the API sees it when one of
// its programs connects.
type Account struct {
	// Name is what the configuration's operators have to contain for the
	// account to be one.
	Name string

	// Admin means that the account may use Polynet without being an operator.
	Admin bool
}

// LookupAccount returns the account called name. Its Name can be another one:
// macOS also finds accounts by their full names and ignores case, which Windows
// does too. If there is no such account, the error is a user.UnknownUserError.
func LookupAccount(name string) (Account, error) { return lookupAccount(name) }

type peerKey struct{}

// ConnContext runs in the accept loop. Only ask the kernel here who connects.
// Defer directory lookups to the first request on this connection.
func (s *service) connContext(ctx context.Context, c net.Conn) context.Context {
	p, err := peerOf(c)
	if err != nil {
		return ctx
	}
	return context.WithValue(ctx, peerKey{}, cachedPeer(func() (peer, bool) {
		if (s.dev && p.id == s.self) || (!s.dev && p.admin) {
			return p, true
		}
		return lookupPeer(p, s.dev)
	}))
}

// HTTP/2 calls may share a connection. Serialize their lookups and retry
// an incomplete directory query on the next access to this connection.
func cachedPeer(lookup func() (peer, bool)) func() peer {
	var mu sync.Mutex
	var p peer
	var complete bool
	return func() peer {
		mu.Lock()
		defer mu.Unlock()
		if !complete {
			p, complete = lookup()
		}
		return p
	}
}

func (s *service) authorize(ctx context.Context) error {
	name := "unknown"
	if getPeer, ok := ctx.Value(peerKey{}).(func() peer); ok {
		p := getPeer()
		var operators []string
		if !s.dev && !p.admin && s.backend != nil {
			operators = s.backend.Operators()
		}
		if allowed(p, operators, s.dev, s.self) {
			return nil
		}
		name = nameOf(p)
	}
	return s.rpcError(problem.New(problem.PermissionDenied, map[string]string{problem.ParamUser: name}), false)
}
