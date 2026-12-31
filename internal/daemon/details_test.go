package daemon

import (
	"strings"
	"testing"
	"time"

	tsversion "tailscale.com/version"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
)

// TestPeerDetails checks what the GUI shows of the peers in both kinds of
// networks: where they are, over what they are reached, and the latency.
func TestPeerDetails(t *testing.T) {
	t.Parallel()
	home := startEchoPeer(t, "home")
	nas := startDevice(t, "lab", "nas", atNAS, easytiertest.AnyPort)
	box := startDevice(t, "lab", "box", "10.144.144.3/24", nas.URL())
	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(home.config(), etConfig("lab", nas.URL(), atSelf)))
	d := start(t, paths, Options{noSTUN: true})
	c := d.client()

	latency := func(network, id string) time.Duration {
		t.Helper()
		res, err := c.PingPeer(t.Context(), &pb.PingPeerRequest{Network: network, PeerId: id})
		if err != nil {
			t.Fatal(err)
		}
		return res.Latency.AsDuration() // 0 if it is not set
	}
	// waitPeer waits until the peer has the path. If that is a direct one, it
	// also waits for an answer to a ping. A relayed one in an EasyTier network
	// takes up to a minute to have a latency.
	waitPeer := func(what, network, id string, path pb.PeerPath) *pb.Peer {
		t.Helper()
		var got *pb.Peer
		waitFor(t, c, what, func(s *pb.Status) bool {
			for _, p := range find(s, network).GetPeers() {
				if p.Id == id && p.Online && (path != pb.PeerPath_PEER_PATH_DIRECT || latency(network, id) > 0) && p.Path == path {
					got = p
				}
			}
			return got != nil
		})
		return got
	}

	homeID := string(home.ID)
	peer := waitPeer("the tailnet's peer, directly", "home", homeID, pb.PeerPath_PEER_PATH_DIRECT)
	if peer.Os != tsversion.OS() || peer.Endpoint == "" || peer.Relay != nil {
		t.Errorf("the tailnet's peer has the OS %q, Endpoint %q and Relay %v", peer.Os, peer.Endpoint, peer.Relay)
	}
	direct := waitPeer("nas", "lab", nas.PeerID(), pb.PeerPath_PEER_PATH_DIRECT)
	if want := strings.TrimPrefix(nas.URL(), "tcp://"); direct.Os != "" || direct.Endpoint != want || direct.Relay != nil {
		t.Errorf("nas has the OS %q, Endpoint %q and Relay %v; want none, %q and none", direct.Os, direct.Endpoint, direct.Relay, want)
	}
	relayed := waitPeer("box", "lab", box.PeerID(), pb.PeerPath_PEER_PATH_RELAYED)
	if r := relayed.Relay; relayed.Endpoint != "" || r.GetKind() != pb.RelayKind_RELAY_KIND_PEER || r.GetName() != "nas" {
		t.Errorf("box has the Endpoint %q and Relay %v; want none and nas", relayed.Endpoint, r)
	}
	s := status(t, c)
	if m := find(s, "home").MagicDns; m == nil || !m.Enabled || m.Suffix != "home.test" {
		t.Errorf("home has the MagicDNS %v", m)
	}
	if m := find(s, "lab").MagicDns; m != nil {
		t.Errorf("lab has the MagicDNS %v", m)
	}

	for name, id := range map[string]string{"home": homeID, "lab": nas.PeerID()} {
		if d := latency(name, "nobody"); d != 0 {
			t.Errorf("a peer that %s does not have answered after %v", name, d)
		}
		if _, err := c.SetPaused(t.Context(), &pb.SetPausedRequest{Name: name, Paused: true}); err != nil {
			t.Fatal(err)
		}
		if d := latency(name, id); d != 0 {
			t.Errorf("the peer in %s answered after %v while it is paused", name, d)
		}
	}

	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	logged := readLog(t, paths) + d.stderr.String()
	for _, p := range []*pb.Peer{peer, direct} {
		if strings.Contains(logged, p.Endpoint) {
			t.Errorf("the address of %s was logged", p.Name)
		}
	}
}
