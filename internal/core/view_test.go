package core

import (
	"errors"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
)

// signals returns a function that reports whether the subscribers got a signal
// since the last call.
func (h *harness) signals() func() bool {
	changed, cancel := h.c.SubscribeStatus()
	h.t.Cleanup(cancel)
	return func() bool {
		select {
		case <-changed:
			return true
		default:
			return false
		}
	}
}

// Status has the short names that DNS would answer, and the subscribers hear
// of it when another network changes them.
func TestShortNames(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		dev.listenErr = errors.New("no port")
		h.start(file(ts("home"), et("lab")))
		signaled := h.signals()
		home := joined("100.64.0.9", "100.64.0.1")
		home.Self.Name, home.Peers[0].Name = "Laptop", "nas"
		lab := joined("10.0.0.1", "10.0.0.2", "10.0.0.3")
		lab.Self.Name, lab.Peers[0].Name, lab.Peers[1].Name = "test-mac", "DB", "localhost"
		check := func(what string, signal bool, want ...[]string) {
			t.Helper()
			settle()
			if got := signaled(); got != signal {
				t.Errorf("%s: signaled = %v, want %v", what, got, signal)
			}
			for i, n := range h.c.Status().Networks {
				if got := slices.Sorted(maps.Keys(n.ShortNames)); !slices.Equal(got, want[i]) {
					t.Errorf("%s: %s has %q, want %q", what, n.Name, got, want[i])
				}
			}
		}
		h.net("home").SetStatus(home)
		h.net("lab").SetStatus(lab)
		check("nobody answers", true, nil, nil)
		dev.set(func() { dev.listenErr = nil })
		time.Sleep(checkInterval)
		check("DNS works", true, []string{"Laptop", "nas"}, []string{"DB", "test-mac"})
		dev.checkAnswer(t, "db.polynet.internal", "10.0.0.2")

		// Take the signal of the network itself away: the one that counts comes
		// after the forwarder has looked.
		home.Peers = slices.Clone(home.Peers)
		home.Peers[0].Name = "db"
		h.net("home").SetStatus(home)
		time.Sleep(coalesceDelay / 2)
		if !signaled() {
			t.Error("no signal of the network itself")
		}
		check("the first network has a db, too", true, []string{"Laptop", "db"}, []string{"test-mac"})
		dev.checkAnswer(t, "db.polynet.internal", "100.64.0.1")

		home.State = network.Connecting
		h.net("home").SetStatus(home)
		check("the first network is away", true, []string{"Laptop", "db"}, []string{"test-mac"})
		time.Sleep(keepHostsFor + time.Second) // cannot_connect comes, too
		check("for long", true, []string{"Laptop", "db"}, []string{"test-mac"})
		time.Sleep(2 * checkInterval)
		check("nothing new", false, []string{"Laptop", "db"}, []string{"test-mac"})

		h.setPaused("home", true)
		check("paused", true, nil, []string{"DB", "test-mac"})

		// The system asks nobody about them any more.
		dev.set(func() { dev.listenErr = errors.New("no port") })
		dev.sockets.close()
		check("the DNS server stopped", true, nil, nil)
	})
}

// Status says what comes before a network at the addresses that it has under
// others here, and the subscribers hear when only that changes.
func TestMappingReasons(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), ts("b"), ts("c")))
		h.net("a").SetStatus(joined("100.64.0.9", "10.0.6.5"))
		h.net("c").SetStatus(joined("100.64.0.8", "10.0.6.5"))
		signaled := h.signals()
		check := func(what string, signal, lan bool, networks ...string) {
			t.Helper()
			settle()
			if got := signaled(); got != signal {
				t.Errorf("%s: signaled = %v, want %v", what, got, signal)
			}
			want := []ipc.Mapping{{
				Remote: netip.MustParsePrefix("10.0.6.5/32"), Local: netip.MustParsePrefix("198.19.1.0/32"), LAN: lan, Networks: networks,
			}}
			if got := h.c.Status().Networks[2].Mappings; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: mappings %+v, want %+v", what, got, want)
			}
		}
		check("one network", true, false, "a")
		h.net("b").SetStatus(joined("100.64.0.7", "10.0.6.5"))
		time.Sleep(coalesceDelay / 2)
		signaled() // of b itself
		check("two networks", true, false, "a", "b")
		dev.set(func() { dev.lan = prefixes("10.0.6.0/24") })
		dev.signal()
		check("the LAN", true, true, "a", "b")
		dev.signal()
		check("nothing new", false, true, "a", "b")
		dev.set(func() { dev.lan = nil })
		dev.signal()
		check("another LAN", true, false, "a", "b")

		// The addresses are kept for a network that is away.
		h.net("a").SetStatus(network.Status{State: network.Connecting})
		time.Sleep(coalesceDelay / 2)
		signaled() // of a itself
		check("the first network is away", false, false, "a", "b")
	})
}
