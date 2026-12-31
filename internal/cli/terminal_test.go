package cli

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"unicode"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
)

// fakeDaemon answers with any text. ipctest.Backend cannot: its addresses
// and prefixes are netip values.
type fakeDaemon struct {
	rpc.UnimplementedPolynetServiceHandler
	status       *pb.Status
	watch        []*pb.Status
	destinations []*pb.Destination
	entries      []*pb.LogEntry
	reloadErr    error
	logoutErr    error
	logsErr      error // after the entries
}

func (d *fakeDaemon) GetStatus(context.Context, *pb.GetStatusRequest) (*pb.GetStatusResponse, error) {
	return &pb.GetStatusResponse{Status: d.status}, nil
}

func (d *fakeDaemon) WatchStatus(_ context.Context, _ *pb.WatchStatusRequest, stream rpc.PolynetServiceWatchStatusServerStream) error {
	for _, s := range d.watch {
		if err := stream.Send(&pb.WatchStatusResponse{Status: s}); err != nil {
			return err
		}
	}
	return nil
}

func (d *fakeDaemon) Login(context.Context, *pb.LoginRequest) (*pb.LoginResponse, error) {
	return &pb.LoginResponse{}, nil
}

func (d *fakeDaemon) Resolve(context.Context, *pb.ResolveRequest) (*pb.ResolveResponse, error) {
	return &pb.ResolveResponse{Destinations: d.destinations}, nil
}

func (d *fakeDaemon) ReadLogs(_ context.Context, _ *pb.ReadLogsRequest, stream rpc.PolynetServiceReadLogsServerStream) error {
	if d.entries == nil && d.logsErr != nil {
		return d.logsErr // before any response
	}
	if err := stream.Send(&pb.ReadLogsResponse{Entries: d.entries}); err != nil {
		return err
	}
	return d.logsErr
}

func (d *fakeDaemon) Reload(context.Context, *pb.ReloadRequest) (*pb.ReloadResponse, error) {
	return nil, d.reloadErr
}

func (d *fakeDaemon) Logout(context.Context, *pb.LogoutRequest) (*pb.LogoutResponse, error) {
	return nil, d.logoutErr
}

func (d *fakeDaemon) serve(t *testing.T) string {
	t.Helper()
	path := ipctest.SocketPath(t)
	l, err := ipc.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	server := connect.NewServer()
	rpc.RegisterPolynetServiceHandler(server, d)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: mux, Protocols: protocols}
	go srv.Serve(net.Listener(l))
	t.Cleanup(func() { srv.Close() })
	return path
}

// dirt is what text from another network could do to a terminal: clear it,
// forge a line and reverse the text. escaped is how it has to be shown.
const dirt, escaped = "\x1b[2J\n\u202e", `\x1b[2J\n\u202e`

func dirty(tag string) string { return tag + dirt }

func TestTerminalControls(t *testing.T) {
	problems := []*pb.Problem{
		{Code: "network_start_failed", Params: map[string]string{"network": "home", "detail": dirty("detail")}},
		{Code: "route_conflict", Params: map[string]string{"route": dirty("conflict"), "interface": dirty("other")}},
		{Code: dirty("code"), Params: map[string]string{dirty("key"): dirty("value")}},
	}
	problemTags := []string{"detail", "conflict", "other", "code", "key", "value"}
	detail := func(p *pb.Problem) error {
		d, err := connectproto.NewErrorDetail(p)
		if err != nil {
			t.Fatal(err)
		}
		return connect.NewError(connect.CodeUnknown, "failed").WithDetail(d)
	}
	login := func(n *pb.NetworkStatus) *pb.Status {
		n.Name = "home"
		return &pb.Status{Networks: []*pb.NetworkStatus{n}}
	}
	waiting := login(&pb.NetworkStatus{State: pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN})
	url := dirty("https://login.example.com/")
	for _, tc := range []struct {
		args   string
		daemon fakeDaemon
		tags   []string // each must be shown, escaped
	}{
		{
			"status",
			fakeDaemon{status: &pb.Status{
				Forwarding: &pb.Forwarding{
					Enabled: true, Interface: dirty("interface"), Address: dirty("address"),
					Dropped: map[string]uint64{dirty("reason"): 1}, DnsDomains: []string{dirty("domain")}, DnsServer: dirty("dnsserver"),
					Problems: problems,
				},
				Networks: []*pb.NetworkStatus{{
					Name:    dirty("network"),
					Self:    &pb.Self{Name: dirty("self"), Addrs: []string{dirty("selfaddr")}},
					Packets: &pb.Packets{Dropped: map[string]uint64{dirty("traffic"): 1}},
					Peers: []*pb.Peer{{
						Name: dirty("peer"), Addrs: []string{dirty("peeraddr")},
						Routes: []string{dirty("route")}, LocalAddrs: []string{dirty("local")},
					}},
					Mappings: []*pb.Mapping{{Remote: dirty("remote"), Local: dirty("mapped")}},
					Problems: problems,
				}},
			}},
			append([]string{"interface", "address", "reason", "domain", "dnsserver", "network", "self", "selfaddr", "traffic",
				"peer", "peeraddr", "route", "local", "remote", "mapped"}, problemTags...),
		},
		{
			"resolve db.home",
			fakeDaemon{destinations: []*pb.Destination{
				{Network: dirty("network"), Peer: dirty("peer"), Address: dirty("address"), LocalAddress: dirty("local")},
			}},
			[]string{"network", "peer", "address", "local"},
		},
		{
			"logs",
			fakeDaemon{entries: []*pb.LogEntry{{
				Time: timestamppb.Now(), Level: dirty("level"), Message: dirty("message"),
				Attrs: map[string]string{dirty("key"): dirty("value")},
			}}},
			[]string{"level", "message", "key", "value"},
		},
		{
			"version",
			fakeDaemon{status: &pb.Status{Daemon: &pb.Daemon{Version: dirty("version")}}},
			[]string{"version"},
		},
		{"reload", fakeDaemon{reloadErr: detail(problems[0])}, []string{"detail"}},
		{"logout home", fakeDaemon{logoutErr: connect.NewError(connect.CodeInternal, dirty("error"))}, []string{"error"}},
		{
			"login home",
			fakeDaemon{watch: []*pb.Status{
				waiting,
				login(&pb.NetworkStatus{State: pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN, LoginUrl: url}),
				login(&pb.NetworkStatus{State: pb.NetworkState_NETWORK_STATE_CONNECTED}),
			}},
			[]string{"https://login.example.com/"},
		},
		{
			"login home",
			fakeDaemon{watch: []*pb.Status{
				waiting,
				login(&pb.NetworkStatus{State: pb.NetworkState_NETWORK_STATE_FAILED, Problems: problems}),
			}},
			problemTags,
		},
	} {
		t.Run(tc.args, func(t *testing.T) {
			var opened string
			o := &options{openURL: func(raw string) error { opened = raw; return nil }}
			r := invoke(t, o, tc.daemon.serve(t), "", strings.Fields(tc.args)...)
			all := r.out + r.stderr
			for _, c := range all {
				if c != '\n' && !unicode.IsPrint(c) {
					t.Fatalf("output has %U:\n%q", c, all)
				}
			}
			for _, tag := range tc.tags {
				if !strings.Contains(all, tag+escaped) {
					t.Errorf("%s is not shown escaped:\n%q", tag, all)
				}
			}
			// The browser gets the link as it is.
			if opened != "" && opened != url {
				t.Errorf("opened %q", opened)
			}
		})
	}
}

func TestPrintable(t *testing.T) {
	for in, want := range map[string]string{
		"客厅的电脑 café Zürich":              "客厅的电脑 café Zürich",
		`a "quoted" \ 'name' �`:          `a "quoted" \ 'name' �`,
		"a\x00\t\r\n\v\fb":               `a\x00\t\r\n\v\fb`,
		"\x1b\x7f\u009b":                 `\x1b\x7f\u009b`,
		"\u202e\u2066\u200b\u2028\ufeff": `\u202e\u2066\u200b\u2028\ufeff`,
		"\U000e0001":                     `\U000e0001`,
		"\u00a0\u3000":                   `\u00a0\u3000`, // spaces that IsPrint rejects
		"ok\xff\xc3":                     `ok\xff\xc3`,
	} {
		if got := printable(in); got != want {
			t.Errorf("printable(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPrintableNames(t *testing.T) {
	d := &fakeDaemon{
		status: &pb.Status{Networks: []*pb.NetworkStatus{{
			Name: "home", Peers: []*pb.Peer{{Name: "客厅的电脑"}},
		}}},
		destinations: []*pb.Destination{{Network: "home", Peer: "客厅的电脑"}},
	}
	path := d.serve(t)
	for _, args := range [][]string{{"status"}, {"resolve", "db.home"}} {
		if r := run(t, path, "", args...); r.code != 0 || !strings.Contains(r.out, "客厅的电脑") {
			t.Errorf("%s: %q%q", args, r.out, r.stderr)
		}
	}
}

// Our own errors may span lines; only the daemon's words are escaped.
func TestOwnErrorLines(t *testing.T) {
	r := run(t, "", "", "statu")
	if r.code == 0 || !strings.Contains(r.stderr, "Did you mean this?\n\tstatus\n") {
		t.Errorf("exit code %d: %q", r.code, r.stderr)
	}
}
