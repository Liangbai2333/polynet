package cli

import (
	"net/netip"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// inboundBackend has the tailnet home, which lets connections in, and the
// EasyTier network lab, which does not. SetInbound changes them.
func inboundBackend(forwarding bool) *ipctest.Backend {
	s := ipc.Status{
		Forwarding: ipc.Forwarding{Enabled: forwarding, Interface: "utun7", Address: netip.MustParseAddr("198.19.0.1")},
		Networks: []ipc.NetworkStatus{
			{Name: "home", Kind: network.KindTailscale, Inbound: true, Status: network.Status{State: network.Connected}},
			{Name: "lab", Kind: network.KindEasyTier, Status: network.Status{State: network.Connected}},
		},
	}
	return &ipctest.Backend{
		StatusFunc: func() ipc.Status { return s },
		InboundFunc: func(name string, inbound bool) error {
			for i := range s.Networks {
				if s.Networks[i].Name == name {
					s.Networks[i].Inbound = inbound
					return nil
				}
			}
			return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
		},
	}
}

func TestInbound(t *testing.T) {
	path := serve(t, inboundBackend(true))
	for _, tc := range []struct{ args, want string }{
		{"home", "Inbound connections from home are on.\n"},
		{"lab", "Inbound connections from lab are off.\n"},
		{"home off", "Devices in home can no longer connect to this device. Connections that are open already stay open.\n"},
		{"home", "Inbound connections from home are off.\n"},
		{"home on", "Devices in home can now connect to this device, as far as the tailnet's access rules allow.\n"},
		{"home", "Inbound connections from home are on.\n"},
		{"lab on", "Every device in lab can now connect to this device. EasyTier has no access rules: anyone who knows the network's password can join.\n"},
		{"lab", "Inbound connections from lab are on.\n"},
	} {
		if r := run(t, path, "", strings.Fields("inbound "+tc.args)...); r.code != 0 || r.out != tc.want || r.stderr != "" {
			t.Errorf("inbound %s: %+v, want %q", tc.args, r, tc.want)
		}
	}
}

func TestInboundNotForwarding(t *testing.T) {
	const notForwarding = notForwardingText + "\n"
	path := serve(t, inboundBackend(false))
	for args, want := range map[string]string{
		"home on":  "rules allow.\n" + notForwarding,
		"lab on":   "can join.\n" + notForwarding,
		"home off": "stay open.\n",
	} {
		if r := run(t, path, "", strings.Fields("inbound "+args)...); r.code != 0 || !strings.HasSuffix(r.out, want) {
			t.Errorf("inbound %s: %+v, want %q at the end", args, r, want)
		}
	}
}

// TestInboundNotConnected checks that the command does not say that devices can
// connect without saying that the network is down.
func TestInboundNotConnected(t *testing.T) {
	const (
		opened        = "Devices in home can now connect to this device, as far as the tailnet's access rules allow.\n"
		notForwarding = notForwardingText + "\n"
	)
	for name, home := range map[string]ipc.NetworkStatus{
		"STOPPED":     {Status: network.Status{State: network.Stopped}},
		"PAUSED":      {Status: network.Status{State: network.Stopped}, Paused: true},
		"STARTING":    {Status: network.Status{State: network.Starting}},
		"NEEDS_LOGIN": {Status: network.Status{State: network.NeedsLogin}},
		"CONNECTING":  {Status: network.Status{State: network.Connecting}},
		"FAILED":      {Status: network.Status{State: network.Failed}},
	} {
		for _, forwarding := range []bool{true, false} {
			b := inboundBackend(forwarding)
			status := b.StatusFunc
			b.StatusFunc = func() ipc.Status {
				s := status()
				s.Networks = slices.Clone(s.Networks)
				s.Networks[0].State, s.Networks[0].Paused = home.State, home.Paused
				return s
			}
			path := serve(t, b)
			want := opened + "This device is not connected to home now: the network's state is " + name + ".\n"
			if !forwarding {
				want += notForwarding
			}
			if r := run(t, path, "", "inbound", "home", "on"); r.code != 0 || r.out != want || r.stderr != "" {
				t.Errorf("%s: %+v, want %q", name, r, want)
			}
			if r := run(t, path, "", "inbound", "lab", "on"); r.code != 0 || strings.Contains(r.out, "not connected") {
				t.Errorf("%s: another network: %+v", name, r)
			}
			if r := run(t, path, "", "inbound", "home", "off"); r.code != 0 || strings.Contains(r.out, "not connected") {
				t.Errorf("%s: off: %+v", name, r)
			}
		}
	}
}

func TestInboundErrors(t *testing.T) {
	path := serve(t, inboundBackend(true))
	for _, tc := range []struct{ args, want string }{
		{"attic", `Network "attic" was not found.`},
		{"attic on", `Network "attic" was not found.`},
		{"attic off", `Network "attic" was not found.`},
		{"attic --json", `{"code":"network_not_found","params":{"network":"attic"}}`},
		{"attic on --json", `{"code":"network_not_found","params":{"network":"attic"}}`},
		{"home yes", `specify on or off, not "yes"`},
		{"home ON", `specify on or off, not "ON"`},
		{"", "accepts between 1 and 2 arg(s), received 0"},
		{"home on off", "accepts between 1 and 2 arg(s), received 3"},
	} {
		// protojson puts spaces in at random.
		r := run(t, path, "", strings.Fields("inbound "+tc.args)...)
		got := strings.TrimSpace(r.stderr)
		if strings.Contains(tc.args, "--json") {
			got = strings.ReplaceAll(got, " ", "")
		}
		if r.code == 0 || r.out != "" || got != tc.want {
			t.Errorf("inbound %s: %+v, want %q", tc.args, r, tc.want)
		}
	}
	if r := run(t, path, "", "inbound", "home"); !strings.HasSuffix(r.out, "on.\n") {
		t.Errorf("then: %+v, want on as before", r)
	}
	if r := run(t, ipctest.SocketPath(t), "", "inbound", "home", "off"); r.code == 0 || !strings.Contains(r.stderr, "Cannot connect to the Polynet daemon") {
		t.Errorf("missing hint: %+v", r)
	}
}

func TestInboundJSON(t *testing.T) {
	path := serve(t, inboundBackend(true))
	// The same message as for `status`, with the one network.
	var got pb.GetStatusResponse
	want := &pb.GetStatusResponse{Status: &pb.Status{Networks: []*pb.NetworkStatus{{
		Name: "home", Kind: pb.NetworkKind_NETWORK_KIND_TAILSCALE, State: pb.NetworkState_NETWORK_STATE_CONNECTED, Self: &pb.Self{}, Inbound: true,
	}}}}
	if r := run(t, path, "", "inbound", "home", "--json"); r.code != 0 || protojson.Unmarshal([]byte(r.out), &got) != nil || !proto.Equal(&got, want) {
		t.Errorf("home: %+v, want %v", r, want)
	}
	for _, setting := range []string{"on", "off"} {
		if r := run(t, path, "", "inbound", "lab", setting, "--json"); r.code != 0 || r.out != "{}\n" {
			t.Errorf("lab %s: %+v", setting, r)
		}
	}
}

func TestInboundCompletion(t *testing.T) {
	path := serve(t, inboundBackend(true))
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{""}, []string{"home", "lab"}},
		{[]string{"lab", ""}, []string{"on", "off"}},
		{[]string{"lab", "on", ""}, nil},
	} {
		r := run(t, path, "", append([]string{"__complete", "inbound"}, tc.args...)...)
		var got []string
		for line := range strings.Lines(r.out) {
			if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, ":") {
				got = append(got, line)
			}
		}
		if r.code != 0 || !slices.Equal(got, tc.want) {
			t.Errorf("inbound %q: %q, want %q", tc.args, got, tc.want)
		}
	}
}

func TestStatusRefusedRoutes(t *testing.T) {
	prefix := netip.MustParsePrefix
	var many []netip.Prefix
	for i := range 3000 {
		many = append(many, netip.PrefixFrom(netip.AddrFrom4([4]byte{20, byte(i >> 8), byte(i), 0}), 24))
	}
	n := func(name string, peers ...network.Peer) ipc.NetworkStatus {
		return ipc.NetworkStatus{Name: name, Kind: network.KindEasyTier, Status: network.Status{State: network.Connected, Peers: peers}}
	}
	const end = " By default, only ranges in 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 and the network's own range are used. To use another, add it to publicRoutes of this network in the configuration file. The largest allowed there is a /8."
	for _, tc := range []struct {
		name string
		nets []ipc.NetworkStatus
		want []string // the lines about them
	}{
		{"none", []ipc.NetworkStatus{n("lab", network.Peer{Name: "nas", Routes: []netip.Prefix{prefix("10.0.5.0/24")}})}, nil},
		{
			"two networks",
			[]ipc.NetworkStatus{
				n("lab",
					network.Peer{Name: "box", RefusedRoutes: []netip.Prefix{prefix("198.51.100.9/32")}},
					network.Peer{Name: "nas", Routes: []netip.Prefix{prefix("10.0.5.0/24")}, RefusedRoutes: []netip.Prefix{prefix("1.1.1.0/24"), prefix("8.8.8.0/24")}}),
				n("shed", network.Peer{Name: "nas"}),
				n("attic", network.Peer{ID: "17", RefusedRoutes: []netip.Prefix{prefix("0.0.0.0/0")}}),
			},
			[]string{
				`Not used in "lab": 198.51.100.9/32 from "box", 1.1.1.0/24 from "nas", 8.8.8.0/24 from "nas".` + end,
				`Not used in "attic": 0.0.0.0/0 from "17".` + end,
			},
		},
		{
			"five", []ipc.NetworkStatus{n("lab", network.Peer{Name: "nas", RefusedRoutes: many[:5]})},
			[]string{`Not used in "lab": 20.0.0.0/24 from "nas", 20.0.1.0/24 from "nas", 20.0.2.0/24 from "nas", 20.0.3.0/24 from "nas", 20.0.4.0/24 from "nas".` + end},
		},
		{
			"thousands",
			[]ipc.NetworkStatus{n("lab", network.Peer{Name: "a", RefusedRoutes: many[:3]}, network.Peer{Name: "b", RefusedRoutes: many[3:]})},
			[]string{`Not used in "lab": 20.0.0.0/24 from "a", 20.0.1.0/24 from "a", 20.0.2.0/24 from "a", 20.0.3.0/24 from "b", 20.0.4.0/24 from "b", and 2995 more.` + end},
		},
		{
			"a name that is not a host's",
			[]ipc.NetworkStatus{n("lab", network.Peer{Name: "x\", 9.9.9.9/32\x1b[2J\nHome", RefusedRoutes: many[:1]})},
			[]string{`Not used in "lab": 20.0.0.0/24 from "x\", 9.9.9.9/32\x1b[2J\nHome".` + end},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := serve(t, &ipctest.Backend{StatusFunc: func() ipc.Status {
				return ipc.Status{Networks: tc.nets, Forwarding: ipc.Forwarding{Problems: []problem.Problem{{Code: "last"}}}}
			}})
			r := run(t, path, "", "status")
			_, got, _ := strings.Cut(r.out, "\nlast\n")
			want := ""
			for _, line := range tc.want {
				want += line + "\n"
			}
			if r.code != 0 || got != want {
				t.Errorf("status ends with\n%s\nwant\n%s", got, want)
			}
			if r := run(t, path, "", "net", "list"); strings.Contains(r.out, "Not used") {
				t.Errorf("net list has them: %s", r.out)
			}
		})
	}
}
