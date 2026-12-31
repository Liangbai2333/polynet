package ipc

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
)

func TestAllowed(t *testing.T) {
	setAccounts(t, map[string]string{"op": "50"})
	for _, tc := range []struct {
		label     string
		peer      peer
		dev, want bool
	}{
		{"root", peer{id: "0", name: "root", admin: true}, false, true},
		{"admin", peer{id: "51", name: "a", admin: true}, false, true},
		{"operator", peer{id: "50", name: "op"}, false, true},
		{"ordinary", peer{id: "51", name: "a"}, false, false},
		{"unresolved", peer{id: "51"}, false, false},
		{"dev owner", peer{id: "52", name: "a"}, true, true},
		{"dev other", peer{id: "51", name: "a"}, true, false},
		{"dev root", peer{id: "0", name: "root", admin: true}, true, false},
		{"dev operator", peer{id: "50", name: "op"}, true, false},
	} {
		if got := allowed(tc.peer, []string{"nobody", "op", "51", ""}, tc.dev, "52"); got != tc.want {
			t.Errorf("%s: allowed = %v, want %v", tc.label, got, tc.want)
		}
	}
	if allowed(peer{id: "50", name: "op"}, nil, false, "50") {
		t.Error("the daemon's own account is allowed without --dev")
	}
}

func testSocket(t *testing.T) net.Listener {
	t.Helper()
	l, err := Listen(testPath(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestPeerID(t *testing.T) {
	l := testSocket(t)
	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := l.Accept(); err == nil {
			accepted <- conn
		}
		close(accepted)
	}()
	c, err := dial(t.Context(), l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	conn := <-accepted
	if conn == nil {
		t.Fatal("no connection")
	}
	defer conn.Close()
	for _, dev := range []bool{true, false} {
		s := &service{dev: dev, self: ownID()}
		get, ok := s.connContext(t.Context(), conn).Value(peerKey{}).(func() peer)
		if !ok || get().id != ownID() || ownID() == "" {
			t.Fatal("wrong or missing peer ID")
		}
	}
	s := &service{dev: true}
	client, _ := net.Pipe()
	if ctx := s.connContext(t.Context(), client); connect.CodeOf(s.authorize(ctx)) != connect.CodePermissionDenied {
		t.Error("a connection that has no peer is allowed")
	}
}

func TestMissingIdentity(t *testing.T) {
	s := &service{dev: true}
	if connect.CodeOf(s.authorize(t.Context())) != connect.CodePermissionDenied {
		t.Fatal("missing identity allowed")
	}
}

// Only Operators is callable. Any other backend call would panic and
// terminate the RPC instead of returning the required permission error.
type forbiddenBackend struct{ Backend }

func (forbiddenBackend) Operators() []string { return nil }

func TestDeniedAllMethods(t *testing.T) {
	l := testSocket(t)
	s := &service{backend: forbiddenBackend{}, dev: true, self: "somebody else", logger: slog.Default()}
	srv := s.server()
	go srv.Serve(l)
	defer srv.Close()

	want := ownName(t)
	check := func(method string, err error) {
		t.Helper()
		ps := Problems(err)
		if connect.CodeOf(err) != connect.CodePermissionDenied || len(ps) != 1 || ps[0].Code != "permission_denied" || ps[0].Params["user"] != want {
			t.Errorf("%s: got %v or incorrect details", method, connect.CodeOf(err))
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for _, opts := range [][]connecthttp.Option{nil, {connecthttp.WithGRPC()}} {
		everyCall(ctx, NewClient(l.Addr().String(), opts...), check)
	}

	h := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dial(ctx, l.Addr().String())
		},
	}, Timeout: 5 * time.Second}
	defer h.CloseIdleConnections()
	res, err := h.Post("http://localhost"+rpc.PolynetServiceGetStatusProcedure, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Proto != "HTTP/1.1" || res.StatusCode != http.StatusForbidden {
		t.Fatalf("unexpected JSON response: %s %s", res.Proto, res.Status)
	}
	var failure struct{ Code string }
	if err := json.NewDecoder(res.Body).Decode(&failure); err != nil || failure.Code != "permission_denied" {
		t.Errorf("JSON error code = %q, decode error = %v", failure.Code, err)
	}
}

type operatorBackend struct {
	Backend
	revoked atomic.Bool
	changed chan struct{}
	next    chan LogEntry
}

func (b *operatorBackend) Operators() []string {
	if b.revoked.Load() {
		return nil
	}
	return []string{"op"}
}

func (b *operatorBackend) Status() Status { return Status{} }

func (b *operatorBackend) SubscribeStatus() (<-chan struct{}, func()) {
	return b.changed, func() {}
}

func (b *operatorBackend) Logs(int, bool) ([]LogEntry, <-chan LogEntry, func()) {
	return []LogEntry{{Message: "before"}}, b.next, func() {}
}

func TestPeerLookupRetry(t *testing.T) {
	setAccounts(t, map[string]string{"op": "50"})
	for _, tc := range []struct {
		name              string
		partial, resolved peer
	}{
		{"username", peer{id: "51"}, peer{id: "50", name: "op"}},
		{"groups", peer{id: "52", name: "member"}, peer{id: "52", name: "member", admin: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := testSocket(t)
			srv := NewServer(&operatorBackend{}, false, slog.Default())
			var connections, lookups atomic.Int32
			srv.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
				connections.Add(1)
				return context.WithValue(ctx, peerKey{}, cachedPeer(func() (peer, bool) {
					if lookups.Add(1) == 1 {
						return tc.partial, false
					}
					return tc.resolved, true
				}))
			}
			go srv.Serve(l)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			c := NewClient(l.Addr().String())
			if _, err := c.GetStatus(ctx, &pb.GetStatusRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatal("expected denial on incomplete lookup")
			}
			for range 2 {
				if _, err := c.GetStatus(ctx, &pb.GetStatusRequest{}); err != nil {
					t.Fatalf("expected access after directory recovery: %v", err)
				}
			}
			if connections.Load() != 1 || lookups.Load() != 2 {
				t.Errorf("got %d connections and %d lookups, want 1 and 2", connections.Load(), lookups.Load())
			}
		})
	}
}

func TestOperatorRevocation(t *testing.T) {
	setAccounts(t, map[string]string{"op": "50"})
	l := testSocket(t)
	b := &operatorBackend{changed: make(chan struct{}, 1), next: make(chan LogEntry, 1)}
	srv := NewServer(b, false, slog.Default())
	srv.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
		return context.WithValue(ctx, peerKey{}, func() peer { return peer{id: "50", name: "op"} })
	}
	go srv.Serve(l)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c := NewClient(l.Addr().String())
	stream, err := c.WatchStatus(ctx, &pb.WatchStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := stream.Receive(); err != nil {
		t.Fatal(err)
	}
	logs, err := c.ReadLogs(ctx, &pb.ReadLogsRequest{Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	defer logs.Close()
	if _, err := logs.Receive(); err != nil {
		t.Fatal(err)
	}
	b.revoked.Store(true)
	b.changed <- struct{}{}
	b.next <- LogEntry{Message: "after"}
	if _, err := stream.Receive(); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Error("watch continued after revocation")
	}
	if _, err := logs.Receive(); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Error("log stream continued after revocation")
	}
	if _, err := c.GetStatus(ctx, &pb.GetStatusRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Error("new RPC allowed after revocation")
	}
}

// TestOperatorAdded: whoever becomes an operator can use the connection that they
// have already.
func TestOperatorAdded(t *testing.T) {
	setAccounts(t, map[string]string{"op": "50"})
	l := testSocket(t)
	b := new(operatorBackend)
	b.revoked.Store(true)
	srv := NewServer(b, false, slog.Default())
	var connections atomic.Int32
	srv.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
		connections.Add(1)
		return context.WithValue(ctx, peerKey{}, func() peer { return peer{id: "50", name: "op"} })
	}
	go srv.Serve(l)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c := NewClient(l.Addr().String())
	if _, err := c.GetStatus(ctx, &pb.GetStatusRequest{}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("before: %v", err)
	}
	b.revoked.Store(false)
	if _, err := c.GetStatus(ctx, &pb.GetStatusRequest{}); err != nil || connections.Load() != 1 {
		t.Errorf("after: %v, with %d connections", err, connections.Load())
	}
}
