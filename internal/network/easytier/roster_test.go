package easytier

import (
	"slices"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

func TestRoster(t *testing.T) {
	const (
		connected  = network.Connected
		connecting = network.Connecting
		failed     = network.Failed
	)
	// Devices as EasyTier lists them. hub2 and nas2 are hub and nas
	// after a restart.
	withRoute := func(p network.Peer) network.Peer {
		p.Routes, p.RefusedRoutes = prefixes("192.168.1.0/24"), prefixes("1.1.1.0/24")
		return p
	}
	hub := device("1", "hub", "10.144.144.1")
	hub2 := device("7", "hub", "10.144.144.1")
	nas := withRoute(device("2", "nas", "10.144.144.7"))
	nas2 := withRoute(device("3", "nas", "10.144.144.7"))
	nasMoved := device("2", "nas", "10.144.144.8")
	pc := device("4", "pc", "10.144.144.9")
	relay := device("5", "relay", "")
	relay2 := device("6", "relay", "")
	relayWithAddr := device("5", "relay", "10.144.144.2")
	offline := func(p network.Peer) network.Peer {
		p.Online, p.Path = false, network.PathUnknown
		return p
	}

	type peers = []network.Peer
	type step struct {
		after  time.Duration // since the step before
		state  network.State
		listed peers
		want   peers
	}
	for _, tt := range []struct {
		name  string
		steps []step
	}{
		{"one goes while connected", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{keepTime - 1, connected, peers{hub}, peers{hub, offline(nas)}},
			{1, connected, peers{hub}, peers{hub}},
			{time.Second, connected, nil, peers{offline(hub)}},
			{keepTime, connected, nil, nil},
		}},
		{"goes twice", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{9 * time.Second, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{9 * time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{time.Second, connected, peers{hub}, peers{hub}},
		}},
		// The connection was gone in between, but no update saw it.
		{"the node has restarted", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{2 * time.Second, connected, peers{hub2}, peers{hub2, offline(nas)}},
			{time.Second, connected, peers{hub2, nas}, peers{hub2, nas}},
		}},
		{"disconnected and back", []step{
			{0, connected, peers{hub, nas, relay}, peers{hub, nas, relay}},
			{time.Second, connecting, nil, peers{offline(hub), offline(nas), offline(relay)}},
			{time.Hour, connecting, nil, peers{offline(hub), offline(nas), offline(relay)}},
			{time.Second, connected, peers{hub, nas, relay}, peers{hub, nas, relay}},
		}},
		{"still reaches one directly", []step{
			{0, connected, peers{hub, nas, pc}, peers{hub, nas, pc}},
			{time.Second, connecting, peers{pc}, peers{pc, offline(hub), offline(nas)}},
			{time.Second, connecting, peers{pc, nas}, peers{pc, nas, offline(hub)}},
			{time.Second, connecting, nil, peers{offline(pc), offline(nas), offline(hub)}},
		}},
		{"a new one while disconnected", []step{
			{0, connected, peers{hub}, peers{hub}},
			{time.Second, connecting, peers{pc}, peers{pc, offline(hub)}},
		}},
		{"back but not all listed yet", []step{
			{0, connected, peers{hub, nas, pc}, peers{hub, nas, pc}},
			{time.Second, connecting, nil, peers{offline(hub), offline(nas), offline(pc)}},
			{time.Minute, connected, peers{hub}, peers{hub, offline(nas), offline(pc)}},
			{5 * time.Second, connected, peers{hub, nas}, peers{hub, nas, offline(pc)}},
			{keepTime - 5*time.Second - 1, connected, peers{hub, nas}, peers{hub, nas, offline(pc)}},
			{1, connected, peers{hub, nas}, peers{hub, nas}},
		}},
		{"disconnected again before all are back", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connecting, nil, peers{offline(hub), offline(nas)}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{9 * time.Second, connecting, nil, peers{offline(hub), offline(nas)}},
			{9 * time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{9 * time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{time.Second, connected, peers{hub}, peers{hub}},
		}},
		{"goes just before this device is disconnected", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{9 * time.Second, connecting, nil, peers{offline(hub), offline(nas)}},
			{time.Hour, connecting, nil, peers{offline(hub), offline(nas)}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
			{keepTime - 1, connected, peers{hub}, peers{hub, offline(nas)}},
			{1, connected, peers{hub}, peers{hub}},
		}},
		{"restarted meanwhile", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connecting, nil, peers{offline(hub), offline(nas)}},
			{time.Second, connecting, peers{nas2}, peers{nas2, offline(hub)}},
			{time.Second, connected, peers{hub, nas2}, peers{hub, nas2}},
		}},
		{"another address meanwhile", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connecting, peers{nasMoved}, peers{nasMoved, offline(hub)}},
		}},
		{"without an address", []step{
			{0, connected, peers{relay, nas}, peers{relay, nas}},
			{time.Second, connecting, peers{relay}, peers{relay, offline(nas)}},
			{time.Second, connecting, peers{relay2}, peers{relay2, offline(relay), offline(nas)}},
			{time.Second, connected, peers{relayWithAddr, nas}, peers{relayWithAddr, nas, offline(relay2)}},
		}},
		{"never connected", []step{
			{0, connecting, peers{pc}, peers{pc}},
			{time.Second, connecting, nil, nil},
			{time.Second, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connected, peers{hub}, peers{hub, offline(nas)}},
		}},
		{"never connected, then failed", []step{
			{0, failed, nil, nil},
		}},
		{"failed", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, failed, nil, peers{offline(hub), offline(nas)}},
		}},
		{"failed while disconnected", []step{
			{0, connected, peers{hub, nas}, peers{hub, nas}},
			{time.Second, connecting, peers{nas}, peers{nas, offline(hub)}},
			{time.Second, failed, nil, peers{offline(nas), offline(hub)}},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Now()
			var r roster
			for i, s := range tt.steps {
				now = now.Add(s.after)
				before, listed := r.peers(), slices.Clone(s.listed)
				old := r
				r = r.update(s.state, s.listed, now)
				if got := r.peers(); !slices.EqualFunc(got, s.want, peerEqual) {
					t.Fatalf("step %d:\ngot  %+v\nwant %+v", i, got, s.want)
				}
				if !slices.EqualFunc(old.peers(), before, peerEqual) || !slices.EqualFunc(s.listed, listed, peerEqual) {
					t.Fatalf("step %d changed its arguments", i)
				}
			}
		})
	}
}
