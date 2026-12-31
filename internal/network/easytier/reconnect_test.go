package easytier_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
)

// Run alone so other tests cannot mask leaks.
func TestSystemChangedRecovery(t *testing.T) {
	for _, transport := range []string{"tcp", "udp"} {
		t.Run(transport, func(t *testing.T) { runRecovery(t, transport, 1) })
	}
}

// With -benchtime=20x, check for leaks across 20 successive recoveries of
// the same two instances. UDP alone takes several minutes.
func BenchmarkSystemChangedRecovery(b *testing.B) {
	for _, transport := range []string{"tcp", "udp"} {
		b.Run(transport, func(b *testing.B) { runRecovery(b, transport, b.N) })
	}
}

func runRecovery(t testing.TB, transport string, rounds int) {
	if transport == "udp" && easytier.RaceDetector() {
		t.Skip("easytier-go races in StartUDPReceive; see TestSocketInstances")
	}
	h := easytier.NewHost(nil, nil)
	t.Cleanup(func() { h.Close(context.Background()) })
	easytier.UseLoopback(t, h)
	hub := node(t, "hub", "10.144.43.1/24", easytiertest.Config{Listen: transport + "://127.0.0.1:0"})
	receive, received := receiver()
	closed := make(chan struct{}, 1)
	logger := slog.New(&onLog{Handler: slog.DiscardHandler, f: func(msg string) {
		if msg == "closed EasyTier sockets" {
			closed <- struct{}{}
		}
	}})
	n, err := easytier.New(config(t, "10.144.43.2/24", "client", hub.URL()), easytier.Options{Host: h, Logger: logger, NoSTUN: true, Receive: receive})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	n.SystemChanged(true)
	start(t, n)
	n.SystemChanged(false)
	want := []network.Peer{{ID: hub.PeerID(), Name: "hub", Addrs: addrs("10.144.43.1"), Online: true, Path: network.PathDirect}}
	connected := func(s network.Status) bool { return s.State == network.Connected && samePeers(s.Peers, want) }
	waitFor(t, n, "the hub", connected)

	files, routines := openFiles(t), runtime.NumGoroutine()
	t.Logf("before: %d files, %d goroutines", files, routines)
	if b, ok := t.(*testing.B); ok {
		b.ResetTimer()
	}
	for i := range rounds {
		began := time.Now()
		n.SystemChanged(true)
		select {
		case <-closed:
		case <-time.After(2 * time.Second):
			t.Fatal("no sockets closed")
		}
		there := udpPacket("10.144.43.2:1", "10.144.43.1:2", []byte{byte(i)})
		back := udpPacket("10.144.43.1:2", "10.144.43.2:1", []byte{byte(i)})
		var sent, got bool
		// After a restart, allow for the remote connection timeout and
		// roster retention. Later rounds may also hit the retry limit.
		limit := 50 * time.Second
		if i > 0 {
			limit += time.Minute
		}
		for !sent || !got || !connected(n.Status()) {
			if time.Since(began) > limit {
				t.Fatalf("recovery %d: sent %t, received %t, state %s", i+1, sent, got, n.Status().State)
			}
			if !sent {
				n.Send(there)
			}
			if !got {
				if err := hub.Send(t.Context(), back); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(20 * time.Millisecond)
			select {
			case pkt := <-hub.Packets():
				sent = sent || bytes.Equal(pkt, there)
			default:
			}
			select {
			case pkt := <-received:
				got = got || bytes.Equal(pkt, back)
			default:
			}
		}
		t.Logf("recovery %d: %v, %d files, %d goroutines", i+1, time.Since(began).Round(time.Millisecond), openFiles(t), runtime.NumGoroutine())
	}
	if b, ok := t.(*testing.B); ok {
		b.StopTimer()
	}
	waitResources(t, files, routines)
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n.SystemChanged(true)
}

func waitResources(t testing.TB, files, routines int) {
	t.Helper()
	for until := time.Now().Add(3 * time.Second); openFiles(t) > files || runtime.NumGoroutine() > routines; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("after recovery: %d files, %d goroutines, want at most %d, %d", openFiles(t), runtime.NumGoroutine(), files, routines)
		}
	}
}

// Run alone for the file and goroutine counts. Leave the listener closed
// until the old instance is gone, so its own retry cannot make the test pass.
func TestOfflineRestart(t *testing.T) {
	// TestMain's short polling interval could mask a missed wakeup.
	previous := easytier.SetPollInterval(2 * time.Second)
	t.Cleanup(func() { easytier.SetPollInterval(previous) })
	h := easytier.NewHost(nil, nil)
	t.Cleanup(func() { h.Close(context.Background()) })
	easytier.UseLoopback(t, h)
	listen := func(url string) *easytiertest.Node {
		return node(t, "hub", "10.144.45.1/24", easytiertest.Config{Listen: url})
	}
	hub := listen(easytiertest.AnyPort)
	var n *easytier.Network
	var states []network.State
	var warnings int
	log := slog.New(&onLog{Handler: slog.DiscardHandler, f: func(msg string) {
		switch msg {
		case "EasyTier network state", "the EasyTier network failed":
			states = append(states, n.Status().State)
		case "restarting EasyTier instance: no open connections after network change":
			warnings++
		}
	}})
	cfg := config(t, "10.144.45.2/24", "client", hub.URL())
	var err error
	n, err = easytier.New(cfg, easytier.Options{Host: h, Logger: log, NoSTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	ready := easytier.AgeOffline(n)
	start(t, n)
	before := waitFor(t, n, "hub", isConnected(1))
	old := easytier.InstanceID(n)
	files, routines := openFiles(t), runtime.NumGoroutine()
	<-n.Changed()
	starting, release := easytier.HoldRestart(t, n)
	hub.Close()
	select {
	case <-ready:
	case <-time.After(6 * time.Second):
		t.Fatal("no failed retry")
	}
	offline := slices.Clone(before.Peers)
	offline[0].Online, offline[0].Path = false, network.PathUnknown
	if s := n.Status(); s.State != network.Connecting || !samePeers(s.Peers, offline) || len(n.Changed()) != 1 || starting() {
		t.Fatalf("before renewal: %+v", s)
	}
	<-n.Changed()
	began := time.Now()
	n.SystemChanged(true)
	for !starting() {
		if time.Since(began) > time.Second {
			t.Fatal("no restart within one second of wake")
		}
		time.Sleep(time.Millisecond)
	}
	if s := n.Status(); s.State != network.Connecting || !samePeers(s.Peers, offline) || len(n.Changed()) != 0 {
		t.Fatalf("during restart: %+v", s)
	}
	hub = listen(hub.URL())
	release(nil)
	select {
	case <-n.Changed():
	case <-time.After(5 * time.Second):
		t.Fatal("no recovery")
	}
	want := slices.Clone(before.Peers)
	want[0].ID = hub.PeerID()
	if s := n.Status(); s.State != network.Connected || !samePeers(s.Peers, want) || easytier.InstanceID(n) == old {
		t.Fatalf("after restart: %+v", s)
	}
	t.Logf("recovered in %v", time.Since(began).Round(time.Millisecond))
	waitResources(t, files, routines)
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	expected := []network.State{network.Starting, network.Connecting, network.Connected, network.Connecting, network.Connected}
	if !slices.Equal(states, expected) || warnings != 1 {
		t.Fatalf("states %v, warnings %d, want %v and one offline warning", states, warnings, expected)
	}
}

// Run alone for the file and goroutine counts. Simulate route eviction over
// TCP so the entire restart, including packet traffic, runs under -race.
func TestStuckRestart(t *testing.T) {
	for _, outcome := range []string{"recover", "close", "fail"} {
		t.Run(outcome, func(t *testing.T) {
			h := easytier.NewHost(nil, nil)
			t.Cleanup(func() { h.Close(context.Background()) })
			easytier.UseLoopback(t, h)
			hub := node(t, "hub", "10.144.44.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
			receive, received := receiver()
			var n *easytier.Network
			var states []network.State
			var warnings int
			log := slog.New(&onLog{Handler: slog.DiscardHandler, f: func(msg string) {
				if msg == "EasyTier network state" || msg == "the EasyTier network failed" {
					states = append(states, n.Status().State)
				}
				if strings.HasPrefix(msg, "restarting EasyTier instance") {
					warnings++
				}
			}})
			cfg := config(t, "10.144.44.2/24", "client", hub.URL())
			var err error
			n, err = easytier.New(cfg, easytier.Options{Host: h, Logger: log, NoSTUN: true, Receive: receive})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { n.Close() })
			lose := easytier.LoseRoutes(n)
			start(t, n)
			before := waitFor(t, n, "hub", isConnected(1))
			old := easytier.InstanceID(n)
			files, routines := openFiles(t), runtime.NumGoroutine()
			<-n.Changed()
			starting, release := easytier.HoldRestart(t, n)
			pkt := udpPacket("10.144.44.2:1", "10.144.44.1:2", nil)
			stop, done := make(chan struct{}), make(chan struct{})
			go func() {
				defer close(done)
				for {
					select {
					case <-stop:
						return
					default:
					}
					n.Send(pkt)
					n.SystemChanged(false)
					time.Sleep(time.Millisecond)
				}
			}()
			stopTraffic := sync.OnceFunc(func() { close(stop); <-done })
			defer stopTraffic()
			lose()
			offline := slices.Clone(before.Peers)
			offline[0].Online, offline[0].Path = false, network.PathUnknown
			select {
			case <-n.Changed():
			case <-time.After(5 * time.Second):
				t.Fatal("no change on loss of routes")
			}
			for until := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
				if s := n.Status(); s.State != network.Connecting || !samePeers(s.Peers, offline) || len(s.Problems) != 0 {
					t.Fatalf("while restarting: %+v", s)
				}
				if starting() {
					break
				}
				if time.Now().After(until) {
					t.Fatal("no restart")
				}
			}
			if n.Send(pkt) || easytier.InstanceID(n) != "" || len(n.Changed()) != 0 {
				t.Fatal("old instance, send queue or extra change signal during restart")
			}
			want := []network.State{network.Starting, network.Connecting, network.Connected, network.Connecting}
			switch outcome {
			case "close":
				closed := make(chan error, 1)
				go func() { closed <- n.Close() }()
				select {
				case err := <-closed:
					if err != nil {
						t.Fatal(err)
					}
				case <-time.After(3 * time.Second):
					t.Fatal("Close waited for replacement startup")
				}
				if n.Status().State != network.Stopped || n.Send(pkt) || len(n.Changed()) != 0 {
					t.Fatal("still active after Close")
				}
			case "fail":
				release(errors.New("failed to start replacement"))
				s := waitState(t, n, network.Failed)
				checkFailed(t, s, cfg.Name)
				if !samePeers(s.Peers, offline) || n.Send(pkt) {
					t.Fatal("lost offline peers or accepted a packet in Failed")
				}
				want = append(want, network.Failed)
			case "recover":
				release(nil)
				after := waitFor(t, n, "replacement", isConnected(1))
				stopTraffic()
				if id := easytier.InstanceID(n); id == "" || id == old || !samePeers(before.Peers, after.Peers) {
					t.Fatal("instance did not change or peers changed")
				}
				there := udpPacket("10.144.44.2:1", "10.144.44.1:2", []byte("new"))
				back := udpPacket("10.144.44.1:2", "10.144.44.2:1", []byte("back"))
				if !n.Send(there) {
					t.Fatal("new instance refused packet")
				}
				for !bytes.Equal(await(t, hub.Packets(), "packet to hub"), there) {
					// Skip test traffic queued before the restart.
				}
				if err := hub.Send(t.Context(), back); err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(await(t, received, "packet from hub"), back) {
					t.Fatal("wrong reply")
				}
				waitResources(t, files, routines)
				want = append(want, network.Connected)
			}
			if err := n.Close(); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(states, want) || warnings != 1 {
				t.Fatalf("states %v, warnings %d, want %v and one warning", states, warnings, want)
			}
		})
	}
}
