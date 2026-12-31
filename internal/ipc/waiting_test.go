package ipc

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/problem"
)

// everyCall makes each call of the API and gives its error to check.
func everyCall(ctx context.Context, c rpc.PolynetServiceClient, check func(method string, err error)) {
	_, err := c.GetStatus(ctx, &pb.GetStatusRequest{})
	check("GetStatus", err)
	_, err = c.PingPeer(ctx, &pb.PingPeerRequest{})
	check("PingPeer", err)
	_, err = c.AddNetwork(ctx, &pb.AddNetworkRequest{})
	check("AddNetwork", err)
	_, err = c.RemoveNetwork(ctx, &pb.RemoveNetworkRequest{})
	check("RemoveNetwork", err)
	_, err = c.GetNetworkConfig(ctx, &pb.GetNetworkConfigRequest{})
	check("GetNetworkConfig", err)
	_, err = c.UpdateNetwork(ctx, &pb.UpdateNetworkRequest{})
	check("UpdateNetwork", err)
	_, err = c.Login(ctx, &pb.LoginRequest{})
	check("Login", err)
	_, err = c.Logout(ctx, &pb.LogoutRequest{})
	check("Logout", err)
	_, err = c.SetInbound(ctx, &pb.SetInboundRequest{})
	check("SetInbound", err)
	_, err = c.SetPaused(ctx, &pb.SetPausedRequest{})
	check("SetPaused", err)
	_, err = c.Reload(ctx, &pb.ReloadRequest{})
	check("Reload", err)
	_, err = c.Resolve(ctx, &pb.ResolveRequest{})
	check("Resolve", err)
	status, err := c.WatchStatus(ctx, &pb.WatchStatusRequest{})
	if err == nil {
		_, err = status.Receive()
		status.Close()
	}
	check("WatchStatus", err)
	traffic, err := c.WatchTraffic(ctx, &pb.WatchTrafficRequest{})
	if err == nil {
		_, err = traffic.Receive()
		traffic.Close()
	}
	check("WatchTraffic", err)
	logs, err := c.ReadLogs(ctx, &pb.ReadLogsRequest{Follow: true})
	if err == nil {
		_, err = logs.Receive()
		logs.Close()
	}
	check("ReadLogs", err)
	update, err := c.UpdateDaemon(ctx)
	if err == nil {
		update.Send(&pb.UpdateDaemonRequest{Signature: []byte("s")})
		_, err = update.CloseAndReceive()
	}
	check("UpdateDaemon", err)
}

// TestEveryCall keeps everyCall complete.
func TestEveryCall(t *testing.T) {
	client := reflect.TypeFor[rpc.PolynetServiceClient]()
	called := 0
	everyCall(t.Context(), NewClient(testPath(t)), func(string, error) { called++ })
	if called != client.NumMethod() {
		t.Errorf("makes %d calls, and there are %d", called, client.NumMethod())
	}
}

// asPeer has every connection to the server be from p.
func asPeer(ctx context.Context, _ net.Conn, p peer) context.Context {
	return context.WithValue(ctx, peerKey{}, func() peer { return p })
}

// TestWaitingServer: root and administrators hear from every call what is wrong
// with the configuration file, and others only that they may not know.
func TestWaitingServer(t *testing.T) {
	setAccounts(t, map[string]string{"op": "50"})
	problems := []problem.Problem{
		{Code: problem.InvalidConfig, Params: map[string]string{"field": "networks[0].name", "reason": "reserved_name"}},
		{Code: problem.InvalidConfig, Params: map[string]string{"field": "", "reason": "syntax", "detail": "line 1, column 2"}},
	}
	for _, tt := range []struct {
		name string
		peer peer
		dev  bool
		told bool
	}{
		{"root", peer{id: "0", name: "root", admin: true}, false, true},
		{"administrator", peer{id: "51", name: "a", admin: true}, false, true},
		{"operator", peer{id: "50", name: "op"}, false, false}, // nobody knows that they are one
		{"other", peer{id: "52", name: "b"}, false, false},
		{"own account in dev mode", peer{id: ownID(), name: "a"}, true, true},
		{"other in dev mode", peer{id: "none", name: "root", admin: true}, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			l := testSocket(t)
			srv := NewWaitingServer(func() []problem.Problem { return problems }, tt.dev, slog.New(slog.DiscardHandler))
			srv.ConnContext = func(ctx context.Context, c net.Conn) context.Context { return asPeer(ctx, c, tt.peer) }
			go srv.Serve(l)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			for _, opts := range [][]connecthttp.Option{nil, {connecthttp.WithGRPC()}} {
				everyCall(ctx, NewClient(l.Addr().String(), opts...), func(method string, err error) {
					all, config := Problems(err), ConfigProblems(err)
					if !tt.told {
						if connect.CodeOf(err) != connect.CodePermissionDenied || len(all) != 1 || all[0].Code != "permission_denied" || config != nil {
							t.Errorf("%s: %v with %v", method, err, all)
						}
						return
					}
					if connect.CodeOf(err) != connect.CodeFailedPrecondition || len(config) != len(problems) {
						t.Fatalf("%s: %v with %v", method, err, all)
					}
					for i, p := range config {
						if p.Code != "invalid_config" || !reflect.DeepEqual(p.Params, problems[i].Params) {
							t.Errorf("%s: problem %d is %v", method, i, p)
						}
					}
				})
			}
		})
	}
}

// TestConfigProblems: the same problems can be about the call. Then the daemon does
// what it always does.
func TestConfigProblems(t *testing.T) {
	invalid := []problem.Problem{{Code: problem.InvalidConfig, Params: map[string]string{"field": "networks"}}}
	paused := []problem.Problem{{Code: problem.NetworkPaused}}
	s := &service{logger: slog.New(slog.DiscardHandler)}
	for name, err := range map[string]error{
		"wrong settings":   s.rpcError(&problem.Error{Problems: invalid}, false),
		"a paused network": s.rpcError(&problem.Error{Problems: paused}, false),
		"no problems":      connect.NewError(waitingForConfig, "x"),
		"no error":         nil,
	} {
		if ps := ConfigProblems(err); ps != nil {
			t.Errorf("%s: %v", name, ps)
		}
	}
	if ps := ConfigProblems(problemError(waitingForConfig, invalid)); len(ps) != 1 || ps[0].Params["field"] != "networks" {
		t.Errorf("waiting: %v", ps)
	}
}

// TestManyProblems: the answer has as many of them as the Mac app can take. Its
// library counts the headers without compression.
func TestManyProblems(t *testing.T) {
	var problems []problem.Problem
	for i := range 1000 {
		problems = append(problems, problem.Problem{Code: problem.InvalidConfig, Params: map[string]string{
			"field": fmt.Sprintf("networks[%d].easytier.networkSecret", i), "reason": "wrong_type",
		}})
	}
	l := testSocket(t)
	srv := NewWaitingServer(func() []problem.Problem { return problems }, true, slog.New(slog.DiscardHandler))
	size := 0
	handler := srv.Handler
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r)
		size = 0
		for name, values := range w.Header() {
			for _, v := range values {
				size += len(name) + len(v) + 32
			}
		}
	})
	go srv.Serve(l)
	defer srv.Close()
	for _, opts := range [][]connecthttp.Option{nil, {connecthttp.WithGRPC()}} {
		_, err := NewClient(l.Addr().String(), opts...).GetStatus(t.Context(), &pb.GetStatusRequest{})
		if n := len(ConfigProblems(err)); n < 30 || n == len(problems) || size > 15<<10 {
			t.Errorf("%d problems in headers of %d bytes", n, size)
		}
	}

	long := []problem.Problem{{Code: problem.InvalidConfig, Params: map[string]string{"field": strings.Repeat("x", maxProblems)}}, problems[0]}
	if got := firstProblems(long); len(got) != 1 {
		t.Errorf("%d problems, want the first one", len(got))
	}
	if got := firstProblems(problems[:10]); len(got) != 10 {
		t.Errorf("%d problems of 10", len(got))
	}
}
