package cli

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/liangbai2333/polynet/internal/config"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

type result struct {
	code        int
	out, stderr string
}

func run(t *testing.T, path, input string, args ...string) result {
	t.Helper()
	o := &options{openURL: func(string) error { t.Error("unexpected browser"); return nil }}
	return invoke(t, o, path, input, args...)
}

func invoke(t *testing.T, o *options, path, input string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out, stderr bytes.Buffer
	root := o.root()
	if path != "" {
		args = append([]string{"--socket", path}, args...)
	}
	root.SetArgs(args)
	root.SetIn(strings.NewReader(input))
	root.SetOut(&out)
	root.SetErr(&stderr)
	code := o.execute(ctx, root)
	return result{code, out.String(), stderr.String()}
}

func serve(t *testing.T, b *ipctest.Backend) string {
	t.Helper()
	return ipctest.Serve(t, b, slog.New(slog.DiscardHandler))
}

func status() ipc.Status {
	return ipc.Status{Version: "test-build", Networks: []ipc.NetworkStatus{{
		Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connected,
			Self: network.Self{Name: "device", Addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1")}},
			Peers: []network.Peer{
				{Name: "neighbor", Path: network.PathDirect, Online: true, Routes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}},
				{Name: "idle", Path: network.PathUnknown},
			},
		},
	}}}
}

func TestCommands(t *testing.T) {
	nameCheck := func(name string) error {
		if name != "home" {
			t.Error("wrong network")
		}
		return nil
	}
	path := serve(t, &ipctest.Backend{StatusFunc: status, RemoveFunc: nameCheck, LogoutFunc: nameCheck, ReloadFunc: func() error { return nil }})
	for _, tc := range []struct {
		cmd   string
		parts []string
	}{
		{"status", []string{"home", "tailscale", "CONNECTED", "device", "192.0.2.1", "neighbor", "DIRECT", "192.0.2.0/24"}},
		{"net list", []string{"home", "tailscale", "CONNECTED"}},
		{"net remove home", []string{"Removed home"}},
		{"logout home", []string{"Logged out of home"}},
		{"reload", []string{"reloaded"}},
		{"version", []string{"Client:", "Daemon: test-build"}},
		{"completion bash", []string{"polynet", "bash"}},
	} {
		r := run(t, path, "", strings.Fields(tc.cmd)...)
		if r.code != 0 {
			t.Errorf("%s: %s", tc.cmd, r.stderr)
		}
		for _, part := range tc.parts {
			if !strings.Contains(r.out, part) {
				t.Errorf("%s missing %q", tc.cmd, part)
			}
		}
		if tc.cmd == "status" && (strings.Contains(r.out, "UNSPECIFIED") || !regexp.MustCompile(`idle\s+false\s+-\s`).MatchString(r.out)) {
			t.Errorf("status shows an unknown path wrongly:\n%s", r.out)
		}
		if tc.cmd == "net list" && strings.Contains(r.out, "neighbor") {
			t.Error("net list exposed peers")
		}
		if tc.cmd == "net list" && (strings.Contains(r.out, "DROPPED") || strings.Contains(r.out, "INBOUND") || strings.Contains(r.out, "orwarding")) {
			t.Errorf("net list shows forwarding:\n%s", r.out)
		}
	}
}

func TestStatusForwarding(t *testing.T) {
	// The table pads its columns; two spaces stand for any such gap.
	gap := regexp.MustCompile(` {2,}`)
	forwarding := ipc.Forwarding{Enabled: true, Interface: "utun7", Address: netip.MustParseAddr("198.19.0.1")}
	dropping := forwarding
	dropping.Dropped = map[string]uint64{"no_route": 10, "ipv6": 2}
	dropping.Problems = []problem.Problem{{Code: problem.RestartRequired, Params: map[string]string{"field": "fakeipRange"}}}
	peer := network.Peer{Name: "neighbor"}
	for _, tc := range []struct {
		name   string
		status ipc.Status
		want   string
	}{
		{
			"dropping",
			ipc.Status{Forwarding: dropping, Networks: []ipc.NetworkStatus{
				{
					Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connected, Peers: []network.Peer{peer}},
					Packets: &ipc.Packets{Sent: 12, Received: 10, Dropped: map[string]uint64{"queue_full": 2, "bad_source": 1}},
				},
				{
					Name: "lab", Kind: network.KindEasyTier, Status: network.Status{State: network.Failed, Problems: []problem.Problem{
						{Code: problem.NetworkStartFailed, Params: map[string]string{"network": "lab", "detail": "test failure"}},
					}},
				},
			}},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"home  tailscale  CONNECTED  off  12  10  3 (bad_source 1, queue_full 2)\n" +
				"lab  easytier  FAILED  off  -  -  -\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1, dropped 12 (ipv6 2, no_route 10)\n" +
				"\n" +
				"NETWORK  PEER  ONLINE  PATH  LOCAL ADDRESS  ADDRESSES  ROUTES\n" +
				"home  neighbor  false  -  -  \n" +
				`Network "lab" failed to start. test failure` + "\n" +
				"The fakeipRange setting changed, which takes effect only when the daemon starts; restart the daemon to apply it.\n",
		},
		{
			"nothing dropped",
			ipc.Status{Forwarding: forwarding, Networks: []ipc.NetworkStatus{{
				Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connected},
				Packets: &ipc.Packets{},
			}}},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"home  tailscale  CONNECTED  off  0  0  0\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n",
		},
		{
			"not forwarding",
			ipc.Status{Networks: []ipc.NetworkStatus{{Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connected}}}},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"home  tailscale  CONNECTED  off  -  -  -\n" +
				"\n" +
				notForwardingText + "\n",
		},
		{
			"offline",
			ipc.Status{Forwarding: forwarding, Offline: true, Networks: []ipc.NetworkStatus{
				{Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connecting}},
				{Name: "lab", Kind: network.KindEasyTier, Status: network.Status{State: network.Connecting}},
			}},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"home  tailscale  CONNECTING  off  -  -  -\n" +
				"lab  easytier  CONNECTING  off  -  -  -\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n" +
				"This device has no network connection.\n",
		},
		{
			"no networks",
			ipc.Status{Forwarding: forwarding},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n",
		},
		{
			"mapped",
			mappedStatus(),
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"home  tailscale  CONNECTED  off  -  -  -\n" +
				"corp  tailscale  CONNECTED  off  -  -  -\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n" +
				"DNS domains: corp, home, tail1234.ts.net\n" +
				"DNS server: 127.0.0.1:15353\n" +
				"\n" +
				"NETWORK  PEER  ONLINE  PATH  LOCAL ADDRESS  ADDRESSES  ROUTES\n" +
				"home  db  false  -  100.64.0.1  100.64.0.1  \n" +
				"home  tv  false  -  -  10.0.5.9  \n" +
				"corp  nas  false  -  198.19.1.0, 198.19.1.1  100.64.0.1, 100.64.0.2  10.0.5.0/24, 10.8.0.0/16, 10.0.5.9/32, 10.9.0.1/32\n" +
				"corp  printer  false  -  -  100.64.0.3  \n" +
				"\n" +
				"NETWORK  SUBNET  LOCAL SUBNET\n" +
				"corp  10.0.5.0/24  198.19.63.0/24\n" +
				"corp  10.8.0.0/16  unreachable\n" +
				"corp  10.0.5.9/32  198.19.1.4/32\n" +
				"corp  10.9.0.1/32  unreachable\n" +
				`Network "corp" failed to start. test failure` + "\n",
		},
		{
			"EasyTier",
			easyTierStatus(),
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"lab  easytier  CONNECTED  on  laptop  10.0.0.1  3  2  0\n" +
				"attic  easytier  CONNECTED  off  laptop  10.0.0.9  1  1  5 (inbound 4, queue_full 1)\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n" +
				"\n" +
				"NETWORK  PEER  ONLINE  PATH  LOCAL ADDRESS  ADDRESSES  ROUTES\n" +
				"lab  nas  true  DIRECT  10.0.0.2  10.0.0.2  \n" +
				"attic  nas-10-0-0-2  true  RELAYED  198.19.1.0  10.0.0.2  10.0.5.0/24\n" +
				"attic  nas-10-0-0-3  false  -  198.19.1.1  10.0.0.3  \n" +
				"attic  relay  true  -  -  \n" +
				"\n" +
				"NETWORK  SUBNET  LOCAL SUBNET\n" +
				"attic  10.0.5.0/24  198.19.63.0/24\n",
		},
		{
			"IPv6",
			ipc.Status{Forwarding: forwarding, Networks: []ipc.NetworkStatus{{
				Name: "home", Kind: network.KindTailscale, Status: network.Status{
					State: network.Connected,
					Self:  network.Self{Name: "laptop", Addrs: addrs("100.64.0.9", "fd7a:115c:a1e0::9")},
					Peers: []network.Peer{
						{Name: "both", Addrs: addrs("100.64.0.1", "fd7a:115c:a1e0::1")},
						{Name: "only", Addrs: addrs("fd7a:115c:a1e0::2")},
					},
				},
			}}},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"home  tailscale  CONNECTED  off  laptop  100.64.0.9  -  -  -\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n" +
				"\n" +
				"NETWORK  PEER  ONLINE  PATH  LOCAL ADDRESS  ADDRESSES  ROUTES\n" +
				"home  both  false  -  -  100.64.0.1  \n" +
				"home  only  false  -  -  fd7a:115c:a1e0::2  \n",
		},
		{
			"only peers' addresses mapped",
			ipc.Status{Forwarding: forwarding, Networks: []ipc.NetworkStatus{{
				Name: "corp", Kind: network.KindTailscale, Status: network.Status{State: network.Connected, Peers: []network.Peer{{
					Name: "nas", Addrs: []netip.Addr{netip.MustParseAddr("100.64.0.1"), netip.MustParseAddr("100.64.0.2")},
				}}},
				Mappings: []ipc.Mapping{
					{Remote: netip.MustParsePrefix("100.64.0.1/32"), Local: netip.MustParsePrefix("198.19.1.0/32")},
					{Remote: netip.MustParsePrefix("100.64.0.2/32")},
				},
			}}},
			"NETWORK  TYPE  STATE  INBOUND  DEVICE  ADDRESSES  SENT  RECEIVED  DROPPED\n" +
				"corp  tailscale  CONNECTED  off  -  -  -\n" +
				"\n" +
				"Forwarding on utun7, address 198.19.0.1\n" +
				"\n" +
				"NETWORK  PEER  ONLINE  PATH  LOCAL ADDRESS  ADDRESSES  ROUTES\n" +
				"corp  nas  false  -  -  100.64.0.1, 100.64.0.2  \n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := serve(t, &ipctest.Backend{StatusFunc: func() ipc.Status { return tc.status }})
			r := run(t, path, "", "status")
			if got := gap.ReplaceAllString(r.out, "  "); r.code != 0 || got != tc.want {
				t.Errorf("status, exit code %d:\n%q\nwant\n%q", r.code, got, tc.want)
			}
		})
	}
}

func addrs(list ...string) []netip.Addr {
	out := make([]netip.Addr, len(list))
	for i, s := range list {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

// mappedStatus has DNS domains, peers with none, one and several local
// addresses, and ranges that are mapped and unreachable. Some single
// addresses are peers' own and some are routes; one of those is a peer's
// address only in another network.
func mappedStatus() ipc.Status {
	addr, prefix := netip.MustParseAddr, netip.MustParsePrefix
	return ipc.Status{
		Forwarding: ipc.Forwarding{
			Enabled: true, Interface: "utun7", Address: addr("198.19.0.1"),
			DNSDomains: []string{"corp", "home", "tail1234.ts.net"}, DNSServer: netip.MustParseAddrPort("127.0.0.1:15353"),
		},
		Networks: []ipc.NetworkStatus{
			{
				Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connected,
					Peers: []network.Peer{
						{ID: "1", Name: "db", Addrs: []netip.Addr{addr("100.64.0.1")}},
						{ID: "2", Name: "tv", Addrs: []netip.Addr{addr("10.0.5.9")}},
					},
				},
				LocalAddrs: map[string][]netip.Addr{"1": {addr("100.64.0.1")}},
			},
			{
				Name: "corp", Kind: network.KindTailscale, Status: network.Status{State: network.Connected,
					Peers: []network.Peer{
						{ID: "1", Name: "nas", Addrs: []netip.Addr{addr("100.64.0.1"), addr("100.64.0.2")},
							Routes: []netip.Prefix{prefix("10.0.5.0/24"), prefix("10.8.0.0/16"), prefix("10.0.5.9/32"), prefix("10.9.0.1/32")}},
						{ID: "2", Name: "printer", Addrs: []netip.Addr{addr("100.64.0.3")}},
					},
					Problems: []problem.Problem{{Code: problem.NetworkStartFailed, Params: map[string]string{"network": "corp", "detail": "test failure"}}},
				},
				LocalAddrs: map[string][]netip.Addr{"1": {addr("198.19.1.0"), addr("198.19.1.1")}},
				Mappings: []ipc.Mapping{
					{Remote: prefix("100.64.0.1/32"), Local: prefix("198.19.1.0/32")},
					{Remote: prefix("10.0.5.0/24"), Local: prefix("198.19.63.0/24")},
					{Remote: prefix("10.8.0.0/16")},
					{Remote: prefix("10.0.5.9/32"), Local: prefix("198.19.1.4/32")},
					{Remote: prefix("100.64.0.2/32"), Local: prefix("198.19.1.1/32")},
					{Remote: prefix("10.9.0.1/32")},
				},
			},
		},
	}
}

// easyTierStatus has two EasyTier networks with the same prefix. In the second
// one, two devices have the same hostname, and one of them is offline.
func easyTierStatus() ipc.Status {
	addrs := func(s string) []netip.Addr { return []netip.Addr{netip.MustParseAddr(s)} }
	prefix := netip.MustParsePrefix
	return ipc.Status{
		Forwarding: ipc.Forwarding{Enabled: true, Interface: "utun7", Address: netip.MustParseAddr("198.19.0.1")},
		Networks: []ipc.NetworkStatus{
			{
				Name: "lab", Kind: network.KindEasyTier, Status: network.Status{
					State: network.Connected,
					Self:  network.Self{Name: "laptop", Addrs: addrs("10.0.0.1")},
					Peers: []network.Peer{
						{ID: "2", Name: "nas", Addrs: addrs("10.0.0.2"), Online: true, Path: network.PathDirect},
					},
					Prefix: prefix("10.0.0.0/24"),
				},
				Inbound:    true,
				Packets:    &ipc.Packets{Sent: 3, Received: 2},
				LocalAddrs: map[string][]netip.Addr{"2": addrs("10.0.0.2")},
			},
			{
				Name: "attic", Kind: network.KindEasyTier, Status: network.Status{
					State: network.Connected,
					Self:  network.Self{Name: "laptop", Addrs: addrs("10.0.0.9")},
					Peers: []network.Peer{
						{ID: "2", Name: "nas-10-0-0-2", Addrs: addrs("10.0.0.2"), Routes: []netip.Prefix{prefix("10.0.5.0/24")}, Online: true, Path: network.PathRelayed},
						{ID: "3", Name: "nas-10-0-0-3", Addrs: addrs("10.0.0.3")},
						{ID: "4", Name: "relay", Online: true},
					},
					Prefix: prefix("10.0.0.0/24"),
				},
				Packets:    &ipc.Packets{Sent: 1, Received: 1, Dropped: map[string]uint64{"inbound": 4, "queue_full": 1}},
				LocalAddrs: map[string][]netip.Addr{"2": addrs("198.19.1.0"), "3": addrs("198.19.1.1")},
				Mappings: []ipc.Mapping{
					{Remote: prefix("10.0.0.2/32"), Local: prefix("198.19.1.0/32")},
					{Remote: prefix("10.0.0.3/32"), Local: prefix("198.19.1.1/32")},
					{Remote: prefix("10.0.5.0/24"), Local: prefix("198.19.63.0/24")},
				},
			},
		},
	}
}

func TestStatusJSONAddresses(t *testing.T) {
	path := serve(t, &ipctest.Backend{StatusFunc: mappedStatus})
	r := run(t, path, "", "status", "--json")
	var res pb.GetStatusResponse
	if r.code != 0 || protojson.Unmarshal([]byte(r.out), &res) != nil || len(res.GetStatus().GetNetworks()) != 2 {
		t.Fatalf("invalid status JSON, exit code %d: %s%s", r.code, r.out, r.stderr)
	}
	corp := res.Status.Networks[1]
	if got := res.Status.GetForwarding().GetDnsDomains(); !slices.Equal(got, []string{"corp", "home", "tail1234.ts.net"}) {
		t.Errorf("DNS domains = %q", got)
	}
	if got := corp.Peers[0].LocalAddrs; !slices.Equal(got, []string{"198.19.1.0", "198.19.1.1"}) {
		t.Errorf("local addresses = %q", got)
	}
	want := &pb.NetworkStatus{Mappings: []*pb.Mapping{
		{Remote: "100.64.0.1/32", Local: "198.19.1.0/32"},
		{Remote: "10.0.5.0/24", Local: "198.19.63.0/24"},
		{Remote: "10.8.0.0/16"},
		{Remote: "10.0.5.9/32", Local: "198.19.1.4/32"},
		{Remote: "100.64.0.2/32", Local: "198.19.1.1/32"},
		{Remote: "10.9.0.1/32"},
	}}
	if got := (&pb.NetworkStatus{Mappings: corp.Mappings}); !proto.Equal(got, want) {
		t.Errorf("mappings = %v", corp.Mappings)
	}
}

func TestResolve(t *testing.T) {
	addr := netip.MustParseAddr
	shared := []ipc.Destination{
		{Network: "home", Peer: "db", Address: addr("100.64.0.1"), Local: addr("100.64.0.1")},
		{Network: "corp", Peer: "nas", Address: addr("100.64.0.1"), Local: addr("198.19.1.0")},
	}
	mapped := []ipc.Destination{
		{Network: "corp", Address: addr("10.0.5.3"), Local: addr("198.19.63.3")},
		{Network: "attic", Peer: "gate", Address: addr("10.0.5.3")},
	}
	answers := map[string][]ipc.Destination{
		"db.home":           shared,
		"100.64.0.1":        shared,
		"::ffff:100.64.0.1": shared,
		"10.0.5.3":          mapped,
		"nas.corp":          mapped,
		"db.example":        nil,
		"192.0.2.9":         nil,
	}
	path := serve(t, &ipctest.Backend{ResolveFunc: func(query string) ([]ipc.Destination, error) {
		ds, ok := answers[query]
		if !ok {
			t.Errorf("unexpected query %q", query)
		}
		return ds, nil
	}})
	const sharedTable = "NETWORK  PEER  ADDRESS  LOCAL ADDRESS\n" +
		"home  db  100.64.0.1  100.64.0.1\n" +
		"corp  nas  100.64.0.1  198.19.1.0\n"
	const mappedTable = "NETWORK  PEER  ADDRESS  LOCAL ADDRESS\n" +
		"corp  -  10.0.5.3  198.19.63.3\n" +
		"attic  gate  10.0.5.3  unreachable\n"
	gap := regexp.MustCompile(` {2,}`)
	for _, tc := range []struct{ query, want string }{
		{"db.home", sharedTable},
		{"100.64.0.1", sharedTable},
		{"::ffff:100.64.0.1", sharedTable},
		{"10.0.5.3", mappedTable + "\nOn this device, 10.0.5.3 itself does not lead to any of these networks.\n"},
		{"nas.corp", mappedTable},
		{"db.example", `No network has "db.example".` + "\n"},
		{"192.0.2.9", `No network has "192.0.2.9".` + "\n"},
	} {
		r := run(t, path, "", "resolve", tc.query)
		if got := gap.ReplaceAllString(r.out, "  "); r.code != 0 || got != tc.want {
			t.Errorf("resolve %s, exit code %d:\n%q\nwant\n%q", tc.query, r.code, got, tc.want)
		}
	}

	r := run(t, path, "", "resolve", "10.0.5.3", "--json")
	var res pb.ResolveResponse
	want := &pb.ResolveResponse{Destinations: []*pb.Destination{
		{Network: "corp", Address: "10.0.5.3", LocalAddress: "198.19.63.3"},
		{Network: "attic", Peer: "gate", Address: "10.0.5.3"},
	}}
	if r.code != 0 || protojson.Unmarshal([]byte(r.out), &res) != nil || !proto.Equal(&res, want) {
		t.Errorf("resolve --json, exit code %d: %s%s", r.code, r.out, r.stderr)
	}
}

func TestResolveErrors(t *testing.T) {
	path := ipctest.SocketPath(t) // nothing listens
	r := run(t, path, "", "resolve", "db.home")
	if r.code == 0 || !strings.Contains(r.stderr, "Cannot connect to the Polynet daemon at "+path) {
		t.Errorf("missing hint: %s", r.stderr)
	}
	for _, args := range [][]string{{"resolve"}, {"resolve", "db.home", "nas.corp"}} {
		r := run(t, path, "", args...)
		if r.code == 0 || !strings.Contains(r.stderr, "accepts 1 arg(s)") {
			t.Errorf("%q: exit code %d: %s", args, r.code, r.stderr)
		}
	}
}

// The problems of forwarding say what happened, to what, and what to do.
func TestForwardingProblemText(t *testing.T) {
	for _, tc := range []struct {
		code   problem.Code
		params map[string]string
		want   string
	}{
		{
			problem.FakeipRangeFull, map[string]string{"network": "corp", "route": "10.0.0.0/16", "range": "198.19.0.0/18"},
			`10.0.0.0/16 on "corp" cannot be reached: an earlier network or the local network has the same addresses, and 198.19.0.0/18 has no room for others; set a larger fakeipRange in the configuration file and restart the daemon.`,
		},
		{
			problem.DNSConflict, map[string]string{"domain": "corp.example.com", "network": "corp", "winner": "home"},
			`The DNS domain corp.example.com of "corp" is not used: it belongs to "home", which comes first in the configuration.`,
		},
		{
			problem.DNSConflict, map[string]string{"domain": "x.home", "network": "corp", "winner": "home"},
			`The DNS domain x.home of "corp" is not used: names in it are for the hosts in "home".`,
		},
		{
			problem.DNSConflict, map[string]string{"domain": "home", "network": "home", "winner": "home"},
			`The DNS domain home of "home" is not used: names in it are for the hosts in "home".`,
		},
		{
			// Ending in the name is not enough without the dot.
			problem.DNSConflict, map[string]string{"domain": "athome", "network": "corp", "winner": "home"},
			`The DNS domain athome of "corp" is not used: it belongs to "home", which comes first in the configuration.`,
		},
		{
			problem.DNSConflict, map[string]string{"domain": "corp.example.com", "network": "corp"},
			`Another program has its own DNS server for corp.example.com, so names in it do not go to "corp"; they do once that program removes it.`,
		},
		{
			problem.DNSServerInDomain, map[string]string{"domain": "example.com", "network": "corp", "winner": "home", "server": "hs.example.com"},
			`The DNS domain example.com of "corp" is not used: "home" needs the server hs.example.com in it to connect.`,
		},
		{
			problem.DNSTooManyDomains, map[string]string{"network": "corp", "count": "250", "limit": "100"},
			`"corp" has 250 DNS domains, and Polynet uses only 100 of them, so names in the others do not resolve.`,
		},
		{
			problem.DNSUpdateFailed, map[string]string{"detail": "test failure"},
			"Could not set up DNS, so some names may not resolve; Polynet tries again every 30 seconds. test failure",
		},
		{
			problem.RouteConflict, map[string]string{"route": "100.64.0.1/32", "interface": "utun4"},
			"Another route already sends 100.64.0.1/32 through utun4, so Polynet left it alone; remove that route or quit the program that added it, and Polynet adds its own within 30 seconds.",
		},
		{
			problem.FakeipRangeInUse, map[string]string{"range": "198.19.0.0/18", "interface": "utun4"},
			"The daemon did not start because the address range 198.19.0.0/18 is already in use on utun4; stop what uses it, or set another fakeipRange in the configuration file.",
		},
		{
			problem.RouteUpdateFailed, map[string]string{"detail": "add route 100.64.0.1/32: operation not permitted"},
			"Could not update all routes, so some peers may be unreachable; Polynet tries again every 30 seconds. add route 100.64.0.1/32: operation not permitted",
		},
		{
			problem.RestartRequired, map[string]string{"field": "fakeipRange"},
			"The fakeipRange setting changed, which takes effect only when the daemon starts; restart the daemon to apply it.",
		},
		{
			problem.FakeIP, map[string]string{"network": "corp", "host": "hs.example.com", "address": "198.18.0.5"},
			`Network "corp" may not be able to connect. The name hs.example.com resolves to 198.18.0.5, an address of the kind that proxies make up. In mihomo or Clash, add hs.example.com to fake-ip-filter. In sing-box, add a DNS rule for it that does not use fakeip. The proxy may also run on your router.`,
		},
	} {
		if got := problemText(&pb.Problem{Code: string(tc.code), Params: tc.params}); got != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.code, got, tc.want)
		}
	}
}

func TestCompletion(t *testing.T) {
	path := serve(t, &ipctest.Backend{StatusFunc: status})
	r := run(t, path, "", "__complete", "login", "")
	if r.code != 0 || !strings.Contains(r.out, "home") {
		t.Error("no network completion")
	}
}

func TestJSON(t *testing.T) {
	path := serve(t, &ipctest.Backend{
		StatusFunc: status,
		ReloadFunc: func() error { return nil },
		LogsFunc: func(int, bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
			return []ipc.LogEntry{{Message: "ready"}}, nil, func() {}
		},
	})
	for command, msg := range map[string]proto.Message{
		"status":   &pb.GetStatusResponse{},
		"net list": &pb.GetStatusResponse{},
		"reload":   &pb.ReloadResponse{},
		"logs":     &pb.ReadLogsResponse{},
		"version":  &structpb.Struct{},
	} {
		r := run(t, path, "", strings.Fields("--json "+command)...)
		if r.code != 0 || protojson.Unmarshal([]byte(r.out), msg) != nil {
			t.Errorf("invalid %s JSON", command)
			continue
		}
		switch m := msg.(type) {
		case *pb.GetStatusResponse:
			if len(m.GetStatus().GetNetworks()) != 1 || m.Status.Networks[0].Name != "home" {
				t.Error("missing network")
			}
		case *pb.ReadLogsResponse:
			if len(m.Entries) != 1 || m.Entries[0].Message != "ready" {
				t.Error("missing log")
			}
		case *structpb.Struct:
			if m.Fields["daemon"].GetStringValue() != "test-build" || m.Fields["client"].GetStringValue() == "" {
				t.Error("missing versions")
			}
		}
	}
}

func TestAdd(t *testing.T) {
	got := make(chan config.Network, 1)
	path := serve(t, &ipctest.Backend{AddFunc: func(n config.Network) error { got <- n; return nil }})
	const secret = "  synthetic test value  "
	for _, tc := range []struct {
		cmd  string
		want config.Network
	}{
		{
			"net add home --type tailscale --hostname host --control-url https://control.example.com",
			config.Network{Name: "home", Tailscale: &config.Tailscale{Hostname: "host", ControlURL: "https://control.example.com"}},
		},
		{
			"net add home --type tailscale",
			config.Network{Name: "home", Tailscale: &config.Tailscale{}},
		},
		{
			"net add home --type tailscale --accept-routes=false",
			config.Network{Name: "home", Tailscale: &config.Tailscale{AcceptRoutes: new(false)}},
		},
		{
			"net add home --type tailscale --accept-routes",
			config.Network{Name: "home", Tailscale: &config.Tailscale{AcceptRoutes: new(true)}},
		},
		{
			"net add lab --type easytier --network-name sample --secret-stdin " +
				"--peer tcp://a.example.com:80 --peer tcp://b.example.com:80 --ipv4 192.0.2.1/24 --hostname host",
			config.Network{Name: "lab", EasyTier: &config.EasyTier{
				NetworkName: "sample", NetworkSecret: secret, IPv4: "192.0.2.1/24", Hostname: "host",
				Peers: []string{"tcp://a.example.com:80", "tcp://b.example.com:80"},
			}},
		},
		{
			"net add lab --type easytier --network-name sample --secret-stdin --peer tcp://a.example.com:80 --ipv4 10.0.0.1/24 " +
				"--accept-routes=false --public-route 203.0.113.0/24 --public-route 198.51.100.7/32",
			config.Network{Name: "lab", EasyTier: &config.EasyTier{
				NetworkName: "sample", NetworkSecret: secret, IPv4: "10.0.0.1/24", Peers: []string{"tcp://a.example.com:80"},
				AcceptRoutes: new(false), PublicRoutes: []string{"203.0.113.0/24", "198.51.100.7/32"},
			}},
		},
		{
			"net add lab --type easytier --network-name sample --secret-stdin --peer tcp://a.example.com:80 --ipv4 10.0.0.1/24 --accept-routes",
			config.Network{Name: "lab", EasyTier: &config.EasyTier{
				NetworkName: "sample", NetworkSecret: secret, IPv4: "10.0.0.1/24", Peers: []string{"tcp://a.example.com:80"},
				AcceptRoutes: new(true),
			}},
		},
	} {
		r := run(t, path, secret+"\r\nignored", strings.Fields(tc.cmd)...)
		if r.code != 0 || !strings.Contains(r.out, "Added "+tc.want.Name) || strings.Contains(r.out+r.stderr, "synthetic") {
			t.Fatal("unexpected add result")
		}
		if !reflect.DeepEqual(<-got, tc.want) {
			t.Error("wrong add fields")
		}
	}
}

func TestAddFlagsForOtherKind(t *testing.T) {
	path := serve(t, &ipctest.Backend{AddFunc: func(config.Network) error {
		t.Error("network added")
		return nil
	}})
	for _, tc := range []struct{ kind, flag, want string }{
		{"easytier", "--control-url=https://control.example.com", "--control-url is only for Tailscale networks"},
		{"tailscale", "--public-route=203.0.113.0/24", "--public-route is only for EasyTier networks"},
		{"tailscale", "--peer=tcp://a.example.com:80", "--peer is only for EasyTier networks"},
	} {
		r := run(t, path, "test value\n", "net", "add", "lab", "--type", tc.kind, tc.flag)
		if r.code == 0 || strings.TrimSpace(r.stderr) != tc.want {
			t.Errorf("%s: exit code %d: %s", tc.flag, r.code, r.stderr)
		}
	}
}

func TestLogin(t *testing.T) {
	for _, kind := range []string{"browser", "no browser", "failed", "key", "JSON"} {
		t.Run(kind, func(t *testing.T) {
			const url = "https://login.example.com/"
			const key = "  synthetic test key  "
			var subscribed, loggedIn atomic.Bool
			var updates atomic.Int32
			changed := make(chan struct{}, 1)
			canceled := make(chan struct{})
			b := &ipctest.Backend{
				SubscribeFunc: func() (<-chan struct{}, func()) {
					subscribed.Store(true)
					return changed, func() { close(canceled) }
				},
				LoginFunc: func(name, authKey string) error {
					if !subscribed.Load() || name != "home" {
						t.Error("login before watch or wrong name")
					}
					if (kind == "key" && authKey != key) || (kind != "key" && authKey != "") {
						t.Error("wrong auth key")
					}
					loggedIn.Store(true)
					changed <- struct{}{}
					return nil
				},
				StatusFunc: func() ipc.Status {
					s := status()
					n := &s.Networks[0]
					switch {
					case !loggedIn.Load():
						n.State = network.NeedsLogin
					case kind == "failed":
						n.State = network.Failed
						n.Problems = []problem.Problem{{Code: problem.NetworkStartFailed, Params: map[string]string{"network": "home", "detail": "test failure"}}}
					case kind != "key" && updates.Add(1) <= 2:
						n.State = network.NeedsLogin
						n.LoginURL = url
						changed <- struct{}{}
					}
					return s
				},
			}
			var opened int
			o := &options{openURL: func(raw string) error {
				if raw != url {
					t.Error("wrong URL")
				}
				opened++
				return nil
			}}
			args := []string{"login", "home"}
			switch kind {
			case "no browser":
				args = append(args, "--no-browser")
			case "JSON":
				args = append(args, "--json", "--no-browser")
			case "key":
				args = append(args, "--auth-key-stdin")
			}
			r := invoke(t, o, serve(t, b), key, args...)
			if strings.Contains(r.out+r.stderr, "synthetic") {
				t.Fatal("leaked auth key")
			}
			if kind == "failed" {
				if r.code == 0 || !strings.Contains(r.stderr, "test failure") {
					t.Error("expected failure with problem")
				}
			} else if kind == "JSON" {
				lines := strings.Split(strings.TrimSpace(r.out), "\n")
				for _, line := range lines {
					var msg pb.WatchStatusResponse
					if protojson.Unmarshal([]byte(line), &msg) != nil {
						t.Error("invalid watch JSON")
					}
				}
				if r.code != 0 || !strings.Contains(lines[len(lines)-1], "CONNECTED") {
					t.Error("no connected JSON")
				}
			} else {
				if r.code != 0 || !strings.Contains(r.out, "Connected to home") {
					t.Error("login did not succeed")
				}
				if kind != "key" && strings.Count(r.out, url) != 1 {
					t.Error("URL should be printed once")
				}
			}
			if (kind == "browser" && opened != 1) || (kind != "browser" && opened != 0) {
				t.Error("wrong browser behavior")
			}
			select {
			case <-canceled:
			case <-time.After(2 * time.Second):
				t.Error("watch left open")
			}
		})
	}
}

func TestProblems(t *testing.T) {
	path := serve(t, &ipctest.Backend{ReloadFunc: func() error {
		return &problem.Error{Problems: []problem.Problem{
			{Code: problem.NetworkNotFound, Params: map[string]string{"network": "home"}},
			{Code: problem.InvalidConfig, Params: map[string]string{"field": "name", "reason": "missing"}},
			{Code: problem.InvalidConfig, Params: map[string]string{"field": "networks[1].easytier.publicRoutes[2]", "reason": problem.ReasonDuplicate}},
			{Code: "unexpected", Params: map[string]string{"attribute": "value"}},
		}}
	}})
	r := run(t, path, "", "reload")
	if r.code == 0 || !strings.Contains(r.stderr, "was not found") ||
		!strings.Contains(r.stderr, "at name: a required value is missing") ||
		!strings.Contains(r.stderr, "at networks[1].easytier.publicRoutes[2]: an earlier entry has the same value\n") ||
		!strings.Contains(r.stderr, "unexpected attribute=value") {
		t.Error("incorrect problem output")
	}
}

func TestUnavailable(t *testing.T) {
	path := ipctest.SocketPath(t)
	r := run(t, path, "", "status")
	if r.code == 0 || !strings.Contains(r.stderr, "Cannot connect to the Polynet daemon at "+path) {
		t.Error("missing hint")
	}
	r = run(t, path, "", "version")
	if r.code != 0 || !strings.Contains(r.out, "Client:") || strings.Contains(r.out, "Daemon:") {
		t.Error("expected client version only")
	}
}

func TestDevSocket(t *testing.T) {
	paths := devHome(t)
	if err := os.MkdirAll(filepath.Dir(paths.Config), 0700); err != nil {
		t.Fatal(err)
	}
	ipctest.ServeAt(t, paths.Socket, &ipctest.Backend{StatusFunc: status}, nil)
	r := run(t, "", "", "--dev", "status")
	if r.code != 0 || !strings.Contains(r.out, "home") {
		t.Error("wrong dev socket")
	}
}

func TestLogs(t *testing.T) {
	path := serve(t, &ipctest.Backend{LogsFunc: func(n int, follow bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
		if n != 5 || follow {
			t.Error("incorrect -n or -f")
		}
		return []ipc.LogEntry{{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Message: "ready", Level: slog.LevelInfo, Attrs: map[string]string{"network": "home"}}}, nil, func() {}
	}})
	// Times are shown in the local time zone, like in the log file.
	o := &options{location: time.FixedZone("test", -8*60*60)}
	r := invoke(t, o, path, "", "logs", "-n", "5")
	if r.code != 0 || !strings.Contains(r.out, "2026-01-01T19:04:05-08:00 INFO") || !strings.Contains(r.out, "ready network=home") {
		t.Errorf("incorrect logs:\n%s", r.out)
	}
}

type stopWriter struct{ bytes.Buffer }

func (w *stopWriter) Write(p []byte) (int, error) {
	w.Buffer.Write(p)
	return 0, errors.New("stop following")
}

func TestFollow(t *testing.T) {
	path := serve(t, &ipctest.Backend{LogsFunc: func(n int, follow bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
		if !follow || n != 7 {
			t.Error("incorrect follow flags")
		}
		next := make(chan ipc.LogEntry, 1)
		next <- ipc.LogEntry{Message: "new entry"}
		return nil, next, func() {}
	}})
	var w stopWriter
	root := (&options{}).root()
	root.SetOut(&w)
	root.SetArgs([]string{"logs", "--socket", path, "-f", "-n", "7"})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := root.ExecuteContext(ctx); err == nil || !strings.Contains(w.String(), "new entry") {
		t.Error("no follow output")
	}
}

func TestCredentialFlags(t *testing.T) {
	path := ipctest.SocketPath(t)
	for _, args := range [][]string{
		{"net", "add", "lab", "--type", "easytier", "--secret-stdin=synthetic"},
		{"net", "add", "lab", "--type", "easytier", "--secret", "synthetic"},
		{"login", "home", "--auth-key-stdin=synthetic"},
		{"login", "home", "--auth-key", "synthetic"},
	} {
		r := run(t, path, "", args...)
		if r.code == 0 || strings.Contains(r.out+r.stderr, "synthetic") || strings.Contains(r.stderr, "Cannot connect") {
			t.Error("credential flag accepted or value echoed")
		}
	}
}

func TestLoginFailed(t *testing.T) {
	rejected := network.Status{
		State: network.NeedsLogin,
		Problems: []problem.Problem{{
			Code:   "login_failed",
			Params: map[string]string{"network": "home", "detail": "Authorization expired."},
		}},
	}
	for _, tc := range []struct {
		name          string
		before, after network.Status
		wantSuccess   bool
	}{
		{"rejected", network.Status{State: network.NeedsLogin}, rejected, false},
		{"retry", rejected, network.Status{State: network.Connected}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var started atomic.Bool
			changed := make(chan struct{}, 1)
			path := serve(t, &ipctest.Backend{
				SubscribeFunc: func() (<-chan struct{}, func()) { return changed, func() {} },
				LoginFunc: func(string, string) error {
					started.Store(true)
					changed <- struct{}{}
					return nil
				},
				StatusFunc: func() ipc.Status {
					s := status()
					if started.Load() {
						s.Networks[0].Status = tc.after
					} else {
						s.Networks[0].Status = tc.before
					}
					return s
				},
			})
			r := run(t, path, "", "login", "home")
			if tc.wantSuccess {
				if r.code != 0 || !strings.Contains(r.out, "Connected to home") || strings.Contains(r.stderr, "Authorization expired.") {
					t.Error("used the previous login failure")
				}
			} else if r.code == 0 || !strings.Contains(r.stderr, `Login to "home" failed. Authorization expired.`) {
				t.Error("expected login failure with network and detail")
			}
		})
	}
}

// A login goes on while the control server cannot be reached or has a fake IP,
// and says so once.
func TestLoginGoesOn(t *testing.T) {
	fake := func(addr string) network.Status {
		return network.Status{State: network.NeedsLogin, Problems: []problem.Problem{{
			Code:   problem.FakeIP,
			Params: map[string]string{"network": "home", "host": "hs.example.com", "address": addr},
		}}}
	}
	needsLogin := network.Status{State: network.NeedsLogin}
	cannot := network.Status{State: network.NeedsLogin, Problems: []problem.Problem{{
		Code: problem.CannotConnect, Params: map[string]string{"network": "home"},
	}}}
	for _, args := range [][]string{{"login", "home"}, {"--json", "login", "home"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var mu sync.Mutex
			started := false
			updates := []network.Status{needsLogin, cannot, cannot, fake("198.18.0.5"), fake("198.18.0.5"), needsLogin, fake("198.18.0.6"), cannot, {State: network.Connected}}
			changed := make(chan struct{}, 1)
			path := serve(t, &ipctest.Backend{
				SubscribeFunc: func() (<-chan struct{}, func()) { return changed, func() {} },
				LoginFunc: func(string, string) error {
					mu.Lock()
					defer mu.Unlock()
					started = true
					changed <- struct{}{}
					return nil
				},
				StatusFunc: func() ipc.Status {
					mu.Lock()
					defer mu.Unlock()
					s := status()
					s.Networks[0].Status = updates[0]
					if started && len(updates) > 1 {
						updates = updates[1:]
						changed <- struct{}{}
					}
					return s
				},
			})
			r := run(t, path, "", args...)
			if r.code != 0 {
				t.Errorf("exit code %d: %s", r.code, r.stderr)
			}
			if args[0] == "--json" {
				if r.stderr != "" || strings.Count(r.out, "fake_ip") != 3 {
					t.Errorf("stderr %q and output %q, want all snapshots in the output", r.stderr, r.out)
				}
				return
			}
			if strings.Count(r.stderr, "hs.example.com resolves to 198.18.0.5") != 1 ||
				strings.Count(r.stderr, `"home" has not been able to connect`) != 1 || strings.Count(r.stderr, "\n") != 2 {
				t.Errorf("stderr %q, want each problem once", r.stderr)
			}
			if r.out != "Connected to home.\n" {
				t.Errorf("output %q", r.out)
			}
		})
	}
}

func TestLoginRetry(t *testing.T) {
	var started atomic.Bool
	path := serve(t, &ipctest.Backend{
		SubscribeFunc: func() (<-chan struct{}, func()) { return nil, func() {} },
		StatusFunc: func() ipc.Status {
			s := status()
			if !started.Load() {
				s.Networks[0].State = network.Failed
			}
			return s
		},
		LoginFunc: func(string, string) error { started.Store(true); return nil },
	})
	r := run(t, path, "", "login", "home")
	if r.code != 0 || !strings.Contains(r.out, "Connected to home") {
		t.Error("used stale failure")
	}
}
