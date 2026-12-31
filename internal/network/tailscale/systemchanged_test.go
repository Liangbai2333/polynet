package tailscale

import (
	"sync"
	"testing"
	"time"

	"tailscale.com/net/netmon"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

func TestSystemChangedTellsTheMonitor(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected)

	mon := n.srv.Sys().NetMon.Get()
	events := make(chan struct{}, 1)
	unregister := mon.RegisterChangeCallback(func(*netmon.ChangeDelta) {
		select {
		case events <- struct{}{}:
		default:
		}
	})
	defer unregister()

	before := mon.InterfaceState()
	n.SystemChanged(false)
	select {
	case <-events:
		// If this machine's network really changed just now, the monitor
		// calls back without being told to.
		if mon.InterfaceState().Equal(before) {
			t.Error("the monitor was told about a change without a sleep")
		}
		select {
		case <-events:
		default:
		}
	case <-time.After(1500 * time.Millisecond): // the monitor waits 1s between events
	}

	n.SystemChanged(true)
	select {
	case <-events:
	case <-time.After(10 * time.Second):
		t.Fatal("the monitor handled no event after a sleep")
	}
}

// SystemChanged waits for nothing and may be called in any state, also while
// Start and Close run.
func TestSystemChangedAnyTime(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	call := func() {
		n.SystemChanged(true)
		n.SystemChanged(false)
	}
	call() // before Start

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Microsecond):
				call()
			}
		}
	}()
	n.start(t)
	n.waitState(t, network.Connected)

	// Start and Close hold the lock, Start for as long as tsnet takes.
	n.mu.Lock()
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		call()
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		t.Error("SystemChanged waited for the network's lock")
	}
	n.mu.Unlock()

	n.Close()
	close(stop)
	wg.Wait()
	call() // after Close
}
