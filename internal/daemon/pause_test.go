package daemon

import (
	"net/netip"
	"os"
	"slices"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// TestPause pauses a real tailnet, in which this device was logged in by hand,
// and a real EasyTier network, and resumes them: at once, and after a restart
// of the daemon. The tailnet needs no new login and has the same address. In
// the meantime, the device in another tailnet that has the same address is
// reached at it. That tailnet is never disconnected.
func TestPause(t *testing.T) {
	t.Parallel()
	home := startEchoPeerWith(t, "home", tailscaletest.LoginInteractive)
	corp := startEchoPeer(t, "corp")
	if home.addr != corp.addr {
		t.Fatalf("the peers have different addresses, %v and %v", home.addr, corp.addr)
	}
	lab := startDevice(t, "lab", "nas", atNAS, easytiertest.AnyPort)
	paused := []string{"home", "lab"}

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(home.config(), etConfig("lab", lab.URL(), atSelf), corp.config()))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	c, out := d.client(), recordOutput(t, dev)

	port := uint16(41000)
	// reach checks that the network's device is reached by its name, and
	// whether that leads to the address that it has in the network.
	reach := func(when, network string, real bool) {
		t.Helper()
		port += 10
		tailnet := map[string]*echoPeer{"home": home, "corp": corp}[network]
		device, addr := "nas", nasAddr
		if tailnet != nil {
			device, addr = network+"-peer", tailnet.addr
		}
		s := waitFor(t, c, network+", "+when, func(s *pb.Status) bool {
			n := find(s, network)
			i := slices.IndexFunc(n.GetPeers(), func(p *pb.Peer) bool { return p.Name == device && len(p.LocalAddrs) == 1 })
			return n.GetState() == pb.NetworkState_NETWORK_STATE_CONNECTED && i >= 0 && (n.Peers[i].LocalAddrs[0] == addr.String()) == real
		})
		local := dev.lookup(t, device+"."+network)
		if (local == addr) != real {
			t.Errorf("%s: %s.%s is %v", when, device, network, local)
		}
		if tailnet != nil {
			checkEcho(t, dev, out, tailnet, netip.MustParseAddr(find(s, network).Self.Addrs[0]), local, port)
		} else {
			checkReaches(t, dev, out, lab, local, addr, port)
		}
	}
	set := func(on bool) {
		t.Helper()
		for _, name := range paused {
			if _, err := c.SetPaused(t.Context(), &pb.SetPausedRequest{Name: name, Paused: on}); err != nil {
				t.Fatal(err)
			}
		}
	}
	checkPaused := func(when string) {
		t.Helper()
		reach(when, "corp", true)
		for _, name := range []string{"home-peer.home", "nas.lab"} {
			// Names change a moment after SetPaused returns, and reach has only
			// waited for the first of the two networks.
			got := dev.rcode(t, name)
			for until := time.Now().Add(5 * time.Second); got != dnsmessage.RCodeServerFailure && time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
				got = dev.rcode(t, name)
			}
			if got != dnsmessage.RCodeServerFailure {
				t.Errorf("%s: the answer for %s is %v", when, name, got)
			}
		}
		s := status(t, c)
		for _, name := range paused {
			if n := find(s, name); !n.GetPaused() || n.State != pb.NetworkState_NETWORK_STATE_STOPPED || len(n.Self.Addrs)+len(n.Peers) != 0 {
				t.Errorf("%s: %v", when, n)
			}
		}
		if got := s.Forwarding.DnsDomains; !slices.Equal(got, []string{"corp", "corp.test", "home", "lab"}) {
			t.Errorf("%s: the system asks about %q", when, got)
		}
		_, err := c.Login(t.Context(), &pb.LoginRequest{Name: "home"})
		if ps := ipc.Problems(err); len(ps) != 1 || ps[0].Code != string(problem.NetworkPaused) {
			t.Errorf("%s: logging in: %v", when, err)
		}
		if _, err := os.Stat(paths.NetworkState("home")); err != nil {
			t.Errorf("%s: %v", when, err)
		}
	}

	waitFor(t, c, "home needs login", func(s *pb.Status) bool { return state(s, "home") == pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN })
	if _, err := c.Login(t.Context(), &pb.LoginRequest{Name: "home"}); err != nil {
		t.Fatal(err)
	}
	s := waitFor(t, c, "a login URL for home", func(s *pb.Status) bool { return find(s, "home").GetLoginUrl() != "" })
	home.control.CompleteLogin(t, find(s, "home").LoginUrl)
	for _, name := range paused {
		reach("at first", name, true)
	}
	reach("at first", "corp", false)
	self, node := find(status(t, c), "home").Self, home.control.Node("polynet")

	// checkResumed resumes both. stop ends the watch that began before.
	checkResumed := func(when string, stop func() map[string][]pb.NetworkState) {
		t.Helper()
		set(false)
		for _, name := range paused {
			reach(when, name, true)
		}
		reach(when, "corp", false)
		states := stop()
		if got := states["corp"]; !slices.Equal(got, []pb.NetworkState{pb.NetworkState_NETWORK_STATE_CONNECTED}) {
			t.Errorf("%s: corp had the states %v", when, got)
		}
		if got := states["home"]; slices.Contains(got, pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN) {
			t.Errorf("%s: home had the states %v", when, got)
		}
		if got := find(status(t, c), "home").Self; !slices.Equal(got.Addrs, self.Addrs) {
			t.Errorf("%s: this device has the addresses %q, had %q", when, got.Addrs, self.Addrs)
		}
		if got := home.control.Node("polynet"); got.ID != node.ID || got.Key != node.Key {
			t.Errorf("%s: this device is another one for the tailnet: %v, was %v", when, got.ID, node.ID)
		}
	}
	stop := watchStates(t, c)
	set(true)
	checkPaused("paused")
	checkResumed("resumed", stop)

	set(true)
	checkPaused("paused again")
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	dev = newFakeTUN()
	d = start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	c, out = d.client(), recordOutput(t, dev)
	checkPaused("paused, after a restart")
	if got := networksLogging(readLogs(t, c), "starting network"); !slices.Equal(got, []string{"corp"}) {
		t.Errorf("the daemon started %q, want only corp", got)
	}
	checkResumed("resumed after a restart", watchStates(t, c))
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
}
