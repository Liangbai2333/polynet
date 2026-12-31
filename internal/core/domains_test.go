package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// The tests in this file check whose domains are whose through all of core:
// the system asks the DNS server, and Status says what is wrong. home comes
// first in the configuration. The admin of corp is after its names.

// home's resolver answers with its device db. corp's answers every question
// with trap, which is another device than corp's own db.
const (
	homeDB = "100.64.0.1"
	corpDB = "100.64.0.2"
	trap   = "100.64.0.66"
)

var homeStatus = named("100.64.0.9", homeDB, "home-net.ts.net")

// claiming is the status of corp when it says that it has these domains too.
func claiming(domains ...string) network.Status {
	s := joined("100.64.0.8", corpDB, trap)
	s.Peers[0].Name, s.Peers[1].Name = "db", "trap"
	s.DNSDomains = append([]string{"corp-net.ts.net"}, domains...)
	return s
}

// lost is the problem for a domain of network that belongs to winner.
func lost(domain, network, winner string) problem.Problem {
	return problem.Problem{Code: problem.DNSConflict, Params: map[string]string{"domain": domain, "network": network, "winner": winner}}
}

// setTrap makes corp's resolver answer. The function it returns asks for
// names and checks the answers; a pair is like "db.corp 100.64.0.2". It also
// checks that Resolve says the same, that corp's resolver was asked about
// those names that lead to trap and no others, and which domains the system
// has.
func (h *harness) setTrap(dev *fakeTUN) (check func(what string, domains []string, pairs ...string)) {
	h.t.Helper()
	var mu sync.Mutex
	asked := make(map[string]bool)
	h.sender("corp").resolve = func(ctx context.Context, query []byte) ([]byte, error) {
		var m dnsmessage.Message
		if err := m.Unpack(query); err != nil {
			return nil, err
		}
		mu.Lock()
		asked[strings.TrimSuffix(m.Questions[0].Name.String(), ".")] = true
		mu.Unlock()
		return always(trap)(ctx, query)
	}
	return func(what string, domains []string, pairs ...string) {
		h.t.Helper()
		if got := h.c.Status().Forwarding.DNSDomains; !slices.Equal(got, domains) {
			h.t.Errorf("%s: the system has the domains %q, want %q", what, got, domains)
		}
		for _, pair := range pairs {
			name, want, _ := strings.Cut(pair, " ")
			mu.Lock()
			clear(asked)
			mu.Unlock()
			if got := dev.ask(name); got != want {
				h.t.Errorf("%s: the answer for %s is %q, want %q", what, name, got, want)
			}
			found, err := h.c.Resolve(h.t.Context(), name)
			var addrs []string
			for _, d := range found {
				addrs = append(addrs, d.Local.String())
			}
			if got := strings.Join(addrs, " "); got != want && !(got == "" && strings.HasPrefix(want, "RCode")) {
				h.t.Errorf("%s: Resolve(%q) = %v, %v; want %s", what, name, found, err, want)
			}
			mu.Lock()
			if len(asked) > 0 != (want == trap) {
				h.t.Errorf("%s: for %s, corp's resolver was asked about %v", what, name, asked)
			}
			mu.Unlock()
		}
	}
}

// setHome gives home a status and a resolver that works.
func (h *harness) setHome(s network.Status) {
	h.t.Helper()
	h.sender("home").resolve = always(homeDB)
	h.net("home").SetStatus(s)
}

// notConnected are statuses of home when it is not connected, or not quite.
func notConnected() map[string]network.Status {
	still := homeStatus
	still.State = network.Connecting
	return map[string]network.Status{
		"starting":                         {State: network.Starting},
		"connecting":                       {State: network.Connecting},
		"connecting with the last devices": still,
		"needs login":                      {State: network.NeedsLogin},
		"failed":                           {State: network.Failed, Problems: []problem.Problem{{Code: problem.NetworkStartFailed}}},
		"connected without addresses":      {State: network.Connected},
	}
}

// TestDomainOfDisconnected checks that corp does not get home's MagicDNS
// suffix, whether or not home is connected.
func TestDomainOfDisconnected(t *testing.T) {
	for name, status := range notConnected() {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(file(ts("home"), ts("corp")))
				check := h.setTrap(dev)
				h.net("corp").SetStatus(claiming("home-net.ts.net"))
				connected := func(what string) {
					t.Helper()
					h.setHome(homeStatus)
					settle()
					check(what, []string{"corp", "corp-net.ts.net", "home", "home-net.ts.net"},
						"db.home-net.ts.net "+homeDB, "home-net.ts.net "+homeDB, "db.home "+homeDB,
						"db.corp-net.ts.net "+trap, "db.corp "+corpDB)
					h.checkProblems(lost("home-net.ts.net", "corp", "home"))
				}
				connected("before")
				h.setHome(status)
				settle()
				host := "db.home RCodeServerFailure"
				if name == "connecting with the last devices" {
					host = "db.home " + homeDB // for a while, see TestHostsKept
				}
				for _, what := range []string{"at once", "later"} {
					check(what, []string{"corp", "corp-net.ts.net", "home"},
						"db.home-net.ts.net RCodeServerFailure", "home-net.ts.net RCodeServerFailure", host,
						"db.corp-net.ts.net "+trap, "db.corp "+corpDB)
					host = "db.home RCodeServerFailure"
					h.checkProblems(lost("home-net.ts.net", "corp", "home"))
					time.Sleep(2 * checkInterval)
				}
				connected("again")
			})
		})
	}
}

// TestDomainOfIPv6Network checks the same for a home without IPv4 addresses.
// Polynet cannot forward to it, so its resolver is not asked either.
func TestDomainOfIPv6Network(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), ts("corp")))
		check := h.setTrap(dev)
		h.net("corp").SetStatus(claiming("home-net.ts.net"))
		s := joined("fd7a:115c:a1e0::9")
		s.DNSDomains = []string{"home-net.ts.net"}
		for _, home := range []network.Status{s, {State: network.Connecting}} {
			h.setHome(home)
			settle()
			check(home.State.String(), []string{"corp", "corp-net.ts.net", "home"},
				"db.home-net.ts.net RCodeServerFailure", "db.home RCodeServerFailure", "db.corp-net.ts.net "+trap)
			h.checkProblems(lost("home-net.ts.net", "corp", "home"))
		}
	})
}

// TestDomainAfterRestart checks the same after a restart if corp is the first
// to connect.
func TestDomainAfterRestart(t *testing.T) {
	// start runs the core once with both connected, and then again.
	start := func(t *testing.T, h *harness, newErr error) (*harness, func(what string, domains []string, pairs ...string)) {
		t.Helper()
		h.start(file(ts("home"), ts("corp")))
		h.net("home").SetStatus(homeStatus)
		h.net("corp").SetStatus(claiming("home-net.ts.net"))
		settle()
		h, dev := h.restart()
		h.newErr["home"] = newErr
		h.start(file(ts("home"), ts("corp")))
		return h, h.setTrap(dev)
	}
	for name, status := range notConnected() {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				h, check := start(t, h, nil)
				settle()
				check("neither connected", []string{"corp", "home"},
					"db.home-net.ts.net RCodeServerFailure", "db.corp-net.ts.net RCodeServerFailure")
				h.checkProblems(lost("home-net.ts.net", "corp", "home"))

				h.setHome(status)
				h.net("corp").SetStatus(claiming("home-net.ts.net"))
				settle()
				for _, what := range []string{"corp connected", "later"} {
					check(what, []string{"corp", "corp-net.ts.net", "home"},
						"db.home-net.ts.net RCodeServerFailure", "db.home RCodeServerFailure",
						"db.corp-net.ts.net "+trap, "db.corp "+corpDB)
					h.checkProblems(lost("home-net.ts.net", "corp", "home"))
					time.Sleep(2 * checkInterval)
				}

				h.setHome(homeStatus)
				settle()
				check("both connected", []string{"corp", "corp-net.ts.net", "home", "home-net.ts.net"},
					"db.home-net.ts.net "+homeDB, "db.home "+homeDB, "db.corp-net.ts.net "+trap)
				h.checkProblems(lost("home-net.ts.net", "corp", "home"))
			})
		})
	}
	t.Run("cannot be created", func(t *testing.T) {
		forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
			h, check := start(t, h, errors.New("no such directory"))
			h.net("corp").SetStatus(claiming("home-net.ts.net", "home"))
			settle()
			check("corp connected", []string{"corp", "corp-net.ts.net", "home"},
				"db.home-net.ts.net RCodeServerFailure", "db.home RCodeServerFailure",
				"db.corp-net.ts.net "+trap, "db.corp "+corpDB)
			h.checkProblems(lost("home", "corp", "home"), lost("home-net.ts.net", "corp", "home"))
		})
	})
}

// TestDomainIsFree checks that corp does get the domain once home is logged
// out or not in the configuration any more, also after a restart, and that
// home gets it back when it is connected again.
func TestDomainIsFree(t *testing.T) {
	both, corpOnly := file(ts("home"), ts("corp")), file(ts("corp"))
	for _, tt := range []struct {
		name    string
		do      func(h *harness) error
		after   string // the configuration
		domains []string
	}{
		{"logged out", func(h *harness) error {
			h.login("home").SetLogout(func(context.Context) error {
				h.net("home").SetStatus(network.Status{State: network.NeedsLogin})
				return nil
			})
			return h.c.Logout(h.t.Context(), "home")
		}, both, []string{"corp", "corp-net.ts.net", "home", "home-net.ts.net"}},
		{"removed", func(h *harness) error { return h.c.RemoveNetwork(h.t.Context(), "home") },
			corpOnly, []string{"corp", "corp-net.ts.net", "home-net.ts.net"}},
		{"removed from the file", func(h *harness) error { h.reload(corpOnly); return nil },
			corpOnly, []string{"corp", "corp-net.ts.net", "home-net.ts.net"}},
	} {
		for _, first := range []string{"connected", "needs login"} {
			t.Run(tt.name+" when "+first, func(t *testing.T) {
				forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
					h.start(both)
					check := h.setTrap(dev)
					h.net("corp").SetStatus(claiming("home-net.ts.net"))
					h.setHome(homeStatus)
					settle()
					if first == "needs login" {
						h.setHome(network.Status{State: network.NeedsLogin})
						settle()
					}
					h.checkProblems(lost("home-net.ts.net", "corp", "home"))

					if err := tt.do(h); err != nil {
						t.Fatal(err)
					}
					settle()
					check("after it", tt.domains, "db.home-net.ts.net "+trap, "db.corp-net.ts.net "+trap)
					h.checkProblems()

					h, dev = h.restart()
					h.start(tt.after)
					check = h.setTrap(dev)
					h.net("corp").SetStatus(claiming("home-net.ts.net"))
					settle()
					check("after a restart", tt.domains, "db.home-net.ts.net "+trap, "db.corp-net.ts.net "+trap)
					h.checkProblems()

					h.reload(both)
					h.setHome(homeStatus)
					settle()
					check("home is back", []string{"corp", "corp-net.ts.net", "home", "home-net.ts.net"},
						"db.home-net.ts.net "+homeDB, "db.corp-net.ts.net "+trap)
					h.checkProblems(lost("home-net.ts.net", "corp", "home"))
				})
			})
		}
	}
}

// TestDomainInLargerOne checks that if corp has a domain with home's in it, it
// still does not answer for the names in home's while home is not connected.
func TestDomainInLargerOne(t *testing.T) {
	inside := named("100.64.0.9", homeDB, "home.example.com")
	for name, status := range notConnected() {
		if status.DNSDomains != nil {
			status.DNSDomains = inside.DNSDomains
		}
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(file(ts("home"), ts("corp")))
				check := h.setTrap(dev)
				h.net("corp").SetStatus(claiming("example.com"))
				h.setHome(inside)
				settle()
				check("connected", []string{"corp", "corp-net.ts.net", "example.com", "home", "home.example.com"},
					"db.home.example.com "+homeDB, "www.example.com "+trap)

				h.setHome(status)
				settle()
				disconnected := func(what string) {
					t.Helper()
					check(what, []string{"corp", "corp-net.ts.net", "example.com", "home"},
						"db.home.example.com RCodeServerFailure", "home.example.com RCodeServerFailure",
						"www.example.com "+trap, "example.com "+trap, "db.corp-net.ts.net "+trap, "db.corp "+corpDB)
					h.checkProblems()
				}
				disconnected("not connected")

				h, dev = h.restart()
				h.start(file(ts("home"), ts("corp")))
				check = h.setTrap(dev)
				h.net("corp").SetStatus(claiming("example.com"))
				h.setHome(status)
				settle()
				disconnected("after a restart")
			})
		})
	}
}

// TestDomainWithServer checks that corp does not get a domain with a server in
// it that another network needs to connect, wherever that one is in the
// configuration and whether or not it is connected or paused.
func TestDomainWithServer(t *testing.T) {
	home := `{"name": "home", "tailscale": {"controlUrl": "https://hs.example.com:8443"}}`
	lab := fmt.Sprintf(`{"name": "lab", "easytier": {"networkName": "n", "networkSecret": %q, "ipv4": "10.0.0.1/24",
		"peers": ["tcp://203.0.113.5:11010", "udp://node.example.org:11010"]}}`, testSecret)
	for name, config := range map[string]string{
		"corp last":  file(home, lab, ts("corp")),
		"corp first": file(ts("corp"), home, lab),
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(config)
				check := h.setTrap(dev)
				h.net("corp").SetStatus(claiming("example.com", "node.example.org", "example.net"))
				settle()
				names := []string{"hs.example.com RCodeRefused", "www.example.com RCodeRefused", "node.example.org RCodeRefused",
					"www.example.net " + trap, "db.corp-net.ts.net " + trap}
				check("not connected", []string{"corp", "corp-net.ts.net", "example.net", "home", "lab"}, names...)
				h.setHome(homeStatus)
				h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2"))
				settle()
				check("connected", []string{"corp", "corp-net.ts.net", "example.net", "home", "home-net.ts.net", "lab"}, names...)
				h.setPaused("home", true)
				h.setPaused("lab", true)
				settle()
				check("paused", []string{"corp", "corp-net.ts.net", "example.net", "home", "lab"}, names...)
			})
		})
	}
}

// TestNameOfEasyTierNetwork checks that corp gets neither the name of an
// EasyTier network nor one below it, whether or not that one is connected.
func TestNameOfEasyTierNetwork(t *testing.T) {
	for name, config := range map[string]string{
		"corp last":  file(et("lab"), ts("corp")),
		"corp first": file(ts("corp"), et("lab")),
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(config)
				check := h.setTrap(dev)
				h.net("corp").SetStatus(claiming("db.lab", "lab"))
				for _, tt := range []struct {
					status  network.Status
					db, nas string
				}{
					{network.Status{State: network.Connecting}, "RCodeServerFailure", "RCodeServerFailure"},
					{named("10.0.0.1", "10.0.0.2"), "10.0.0.2", "RCodeNameError"},
				} {
					h.net("lab").SetStatus(tt.status)
					settle()
					check(tt.status.State.String(), []string{"corp", "corp-net.ts.net", "lab"},
						"db.lab "+tt.db, "nas.lab "+tt.nas, "db.corp-net.ts.net "+trap, "db.corp "+corpDB)
					h.checkProblems(lost("db.lab", "corp", "lab"), lost("lab", "corp", "lab"))
				}
			})
		})
	}
}
