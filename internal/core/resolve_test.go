package core

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"

	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// TestResolve checks where names and addresses lead, and what Status says
// about the addresses on this device.
func TestResolve(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		addr := netip.MustParseAddr
		h.start(file(ts("home"), et("lab"), ts("corp")))
		home := joined("100.64.0.9", "100.64.0.1")
		home.Peers[0].Name = "db"
		h.net("home").SetStatus(home)
		corp := joined("100.64.0.8", "100.64.0.1", "100.64.0.2")
		corp.Peers[0].Name, corp.Peers[1].Name = "db", "nas"
		h.net("corp").SetStatus(corp)
		lab := joined("10.0.0.1", "10.0.0.2")
		lab.Peers[0].Name = "db"
		h.net("lab").SetStatus(lab)
		settle()

		homeDB := ipc.Destination{Network: "home", Peer: "db", Address: addr("100.64.0.1"), Local: addr("100.64.0.1")}
		labDB := ipc.Destination{Network: "lab", Peer: "db", Address: addr("10.0.0.2"), Local: addr("10.0.0.2")}
		corpNAS := ipc.Destination{Network: "corp", Peer: "nas", Address: addr("100.64.0.2"), Local: addr("100.64.0.2")}
		for query, want := range map[string][]ipc.Destination{
			"db.home":     {homeDB},
			"NAS.corp.":   {corpNAS},
			"100.64.0.2":  {corpNAS},
			"nas.home":    nil,
			"db.lab":      {labDB},
			"10.0.0.2":    {labDB},
			"10.0.0.3":    nil, // in lab, but nobody has it
			"lab":         nil,
			"db":          {homeDB}, // home comes first
			"Nas":         {corpNAS},
			"laptop":      nil,
			"example.com": nil,
			"203.0.113.1": nil,
			"fd7a::1":     nil,
			"":            nil,
		} {
			if got, err := h.c.Resolve(t.Context(), query); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Resolve(%q) = %v, %v; want %v", query, got, err, want)
			}
		}
		// Both networks know this address; it leads to the first.
		if got, _ := h.c.Resolve(t.Context(), "100.64.0.1"); len(got) != 2 || got[0] != homeDB || got[1].Network != "corp" || got[1].Peer != "db" {
			t.Errorf("Resolve(100.64.0.1) = %v", got)
		}

		s := h.c.Status()
		if got, want := s.Networks[0].LocalAddrs[home.Peers[0].ID], []netip.Addr{addr("100.64.0.1")}; !reflect.DeepEqual(got, want) || s.Networks[0].Mappings != nil {
			t.Errorf("home: db is at %v, want %v; mappings %v, want none", got, want, s.Networks[0].Mappings)
		}
		if m := s.Networks[2].Mappings; len(m) != 1 || m[0].Remote != netip.MustParsePrefix("100.64.0.1/32") {
			t.Errorf("corp: mappings %v", m)
		}
		if got, want := s.Networks[1].LocalAddrs, map[string][]netip.Addr{"10.0.0.2": {addr("10.0.0.2")}}; !reflect.DeepEqual(got, want) || s.Networks[1].Mappings != nil {
			t.Errorf("lab: local addresses %v, want %v; mappings %v, want none", got, want, s.Networks[1].Mappings)
		}
	})
}

// TestResolveNoTUN checks that nothing resolves if no packets are forwarded.
func TestResolveNoTUN(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("home")))
	h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
	if got, err := h.c.Resolve(t.Context(), "100.64.0.1"); got != nil || err != nil {
		t.Errorf("Resolve = %v, %v; want nothing", got, err)
	}
}

// TestResolveNotConnected: nobody knows the names in a network that is not
// connected, and the answer says whether that is because it is paused.
func TestResolveNotConnected(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), et("lab"), paused(ts("attic"))))
		// check returns the code for a query, "" if there is an answer.
		check := func(what, query string, code problem.Code, name string) {
			t.Helper()
			got, err := h.c.Resolve(t.Context(), query)
			pe, _ := errors.AsType[*problem.Error](err)
			want := problem.New(code, map[string]string{problem.ParamNetwork: name})
			if got != nil || !reflect.DeepEqual(pe, want) {
				t.Errorf("%s: Resolve(%q) = %v, %v; want %v", what, query, got, err, want)
			}
		}
		settle()
		check("starting", "nas.home", problem.NetworkNotConnected, "home")
		check("starting", "nas.lab", problem.NetworkNotConnected, "lab")
		check("paused from the start", "NAS.attic.", problem.NetworkPaused, "attic")

		h.net("home").SetStatus(network.Status{State: network.NeedsLogin})
		h.net("lab").SetStatus(named("10.0.0.1", "10.0.0.2"))
		settle()
		check("without a login", "nas.home", problem.NetworkNotConnected, "home")
		if got, err := h.c.Resolve(t.Context(), "db.lab"); err != nil || len(got) != 1 {
			t.Errorf("connected: %v, %v", got, err)
		}
		h.setPaused("lab", true)
		settle()
		check("paused", "db.lab", problem.NetworkPaused, "lab")
		// Without the network's name it leads nowhere, and neither does an address.
		for _, query := range []string{"db", "10.0.0.2"} {
			if got, err := h.c.Resolve(t.Context(), query); got != nil || err != nil {
				t.Errorf("paused: Resolve(%q) = %v, %v", query, got, err)
			}
		}
		h.setPaused("lab", false)
		settle()
		check("resumed", "db.lab", problem.NetworkNotConnected, "lab")
	})
}
