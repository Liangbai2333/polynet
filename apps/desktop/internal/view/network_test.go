package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// openNetwork opens the page of a network, which is there besides those of the
// design.
func openNetwork(t *testing.T, n model.Network) (*testView, *ui.Tester) {
	v := newView(t, with(n))
	onPage(n.Name)(v)
	tt := open(t, v)
	t.Cleanup(tt.Close)
	return v, tt
}

// The header is still the same one when the page shows something else, or else
// its switch would jump instead of moving.
func TestNetworkIsPausedOnItsPage(t *testing.T) {
	v, tt := openNetwork(t, fixtures.Lab())
	name := text.NetworkEnabled("lab")
	before, _ := tt.AccessNamed(name)
	click(t, tt, name)
	v.sync(t)
	tt.Advance(time.Second)
	if !tt.HasText("lab Is Paused") || !tt.HasText("EasyTier · Paused") || tt.HasText("Traffic in the Last Hour") {
		t.Errorf("texts %q", tt.Texts())
	}
	if after, ok := tt.AccessNamed(name); !ok || after.ID != before.ID {
		t.Errorf("another switch: %+v, was %+v", after, before)
	}
	click(t, tt, name)
	v.sync(t)
	tt.Advance(time.Second)
	if !tt.HasText("EasyTier · Connected · ↓ 4 KB/s ↑ 1 KB/s") || !tt.HasText("Traffic in the Last Hour") {
		t.Errorf("texts after it was turned on %q", tt.Texts())
	}
}

func TestNetworkMenu(t *testing.T) {
	const settings, logOut, remove = "Change Settings…", "Log Out", "Remove Network…"
	sheets := map[string]state.SheetKind{settings: state.SettingsSheet, logOut: state.LogoutSheet, remove: state.RemoveSheet}
	for _, test := range []struct {
		name     string
		network  model.Network
		items    []string
		disabled string
	}{
		{"tailnet", fixtures.Home(), []string{settings, logOut, remove}, ""},
		{"paused tailnet", fixtures.Paused(fixtures.Home()), []string{settings, logOut, remove}, logOut},
		{"logged out", fixtures.NeedsLogin(fixtures.Home()), []string{settings, logOut, remove}, logOut},
		{"EasyTier", fixtures.Lab(), []string{settings, remove}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			v, tt := openNetwork(t, test.network)
			click(t, tt, "More")
			var items []string
			for _, a := range tt.AccessAll() {
				if a.Role == ui.RoleMenuItem {
					items = append(items, a.Name)
					if a.Disabled != (a.Name == test.disabled) {
						t.Errorf("%s is disabled: %v", a.Name, a.Disabled)
					}
				}
			}
			if !slices.Equal(items, test.items) {
				t.Fatalf("items %q, want %q", items, test.items)
			}
			tt.Key(0, ui.KeyEscape)
			for _, item := range test.items {
				if item == test.disabled {
					continue
				}
				click(t, tt, "More")
				click(t, tt, item)
				if want := (state.Sheet{Kind: sheets[item], Network: test.network.Name}); v.Sheet.Peek() != want {
					t.Errorf("%s opens %+v, want %+v", item, v.Sheet.Peek(), want)
				}
				v.closeSheet()
				tt.Advance(time.Second)
			}
		})
	}
}

// What can be done about a network that does not connect, also with Enter.
func TestNetworkMessageLeadsOn(t *testing.T) {
	corp, workshop := fixtures.Corp(), fixtures.Workshop()
	for _, test := range []struct {
		name          string
		network       model.Network
		title, button string
		sheet         state.SheetKind
	}{
		{"needs login", fixtures.NeedsLogin(corp), "Login Needed", "Log In in Browser", state.LoginSheet},
		{"login expired", fixtures.LoginExpired(corp), "Login No Longer Valid", "Log In in Browser", state.LoginSheet},
		{"login failed", fixtures.LoginFailed(corp), "Login Failed", "Log In in Browser", state.LoginSheet},
		{"cannot connect", fixtures.CannotConnect(workshop), "Cannot Connect to workshop", "Change Settings…", state.SettingsSheet},
		{"failed", fixtures.Failed(workshop), "workshop Failed to Start", "Change Settings…", state.SettingsSheet},
	} {
		t.Run(test.name, func(t *testing.T) {
			v, tt := openNetwork(t, test.network)
			if !tt.HasExactText(test.title) {
				t.Errorf("no %q in %q", test.title, tt.Texts())
			}
			v.Go = func(func()) {} // what the sheet does then is tested there
			want := state.Sheet{Kind: test.sheet, Network: test.network.Name}
			// Enter comes first: after a click the button has the focus, and would take
			// it anyway.
			tt.Key(0, ui.KeyEnter)
			if v.Sheet.Peek() != want {
				t.Errorf("Enter opens %+v, want %+v", v.Sheet.Peek(), want)
			}
			v.closeSheet()
			tt.Advance(time.Second)
			click(t, tt, test.button)
			if v.Sheet.Peek() != want {
				t.Errorf("a click opens %+v, want %+v", v.Sheet.Peek(), want)
			}
		})
	}
}

func TestDevicesOfANetwork(t *testing.T) {
	v, tt := openNetwork(t, fixtures.Home())
	tt.Resize(WindowWidth, 700)
	if !tt.HasExactText("nas") || tt.HasText("old-laptop") {
		t.Errorf("texts %q", tt.Texts())
	}
	click(t, tt, "Offline")
	if !tt.HasExactText("old-laptop") {
		t.Errorf("texts after a click on Offline %q", tt.Texts())
	}
	// One of those that were online goes, and they stay open.
	v.daemon.Change(func(s *model.Status) {
		s.Networks[0].Devices = slices.Clone(s.Networks[0].Devices)
		s.Networks[0].Devices[1].Online = false
	})
	v.sync(t)
	tt.Advance(time.Second)
	if row, ok := tt.AccessByRole(ui.RoleButton, "Offline"); !ok || !row.Expanded || !tt.HasExactText("old-laptop") || !tt.HasExactText("nas") {
		t.Errorf("Offline %+v; texts %q", row, tt.Texts())
	}
	click(t, tt, "Offline")
	if tt.HasExactText("nas") {
		t.Errorf("texts after a second click %q", tt.Texts())
	}
	click(t, tt, "phone")
	if want := (state.Page{Kind: state.DevicesPage, Item: state.DeviceItem{Device: model.DeviceKey{Network: "home", Device: "phone"}}}); v.Page.Peek() != want {
		t.Errorf("page %+v, want %+v", v.Page.Peek(), want)
	}
}

func TestNetworkWithoutDevices(t *testing.T) {
	n := fixtures.Workshop()
	n.Devices, n.Addresses = nil, nil
	_, tt := openNetwork(t, n)
	if !tt.HasText("No other devices in this network") || tt.HasText("Copy Address") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestInboundSwitch(t *testing.T) {
	v, tt := openNetwork(t, fixtures.Workshop())
	const name = "Let devices in the network reach this PC"
	if !tt.HasText("No access control: if this is on") {
		t.Errorf("texts %q", tt.Texts())
	}
	if a, _ := tt.AccessByRole(ui.RoleSwitch, name); a.Description == "" {
		t.Error("a screen reader does not say what the switch means")
	}
	click(t, tt, name)
	v.sync(t)
	tt.Advance(time.Second)
	if n, _ := v.Status().Network("workshop"); !n.Inbound || !tt.HasText("EasyTier has no access control") {
		t.Errorf("inbound %v; texts %q", n.Inbound, tt.Texts())
	}
}

// A network that somebody removes is still what the page is about, for the
// moment until it is gone.
func TestFollowKeepsTheLast(t *testing.T) {
	v := newView(t, fixtures.Status())
	var n *ui.Store[model.Network]
	tt := ui.NewTester(func() { n = v.follow("lab") }, 100, 100)
	t.Cleanup(tt.Close)
	v.answer(with(fixtures.ServersLost(fixtures.Lab())))
	tt.Frame()
	if n.Peek().Condition() != model.CannotConnect {
		t.Errorf("network %+v", n.Peek())
	}
	v.answer(fixtures.Status(fixtures.Home()))
	tt.Frame()
	if n.Peek().Name != "lab" || n.Peek().Condition() != model.CannotConnect {
		t.Errorf("network after it is gone %+v", n.Peek())
	}
}

func TestErrorDetailsCanBeCopied(t *testing.T) {
	_, tt := openNetwork(t, fixtures.Failed(fixtures.Workshop()))
	const detail = "easytier: starting the instance: listen tcp 0.0.0.0:11010: bind: address already in use"
	if tt.HasText(detail) {
		t.Errorf("texts %q", tt.Texts())
	}
	click(t, tt, "Details")
	click(t, tt, "Copy Details")
	if !tt.HasText(detail) || tt.Clipboard() != detail {
		t.Errorf("copied %q; texts %q", tt.Clipboard(), tt.Texts())
	}
	// A daemon may say nothing more about it.
	n := fixtures.Failed(fixtures.Workshop())
	n.Problems = nil
	if _, tt := openNetwork(t, n); tt.HasText("Details") {
		t.Errorf("texts without details %q", tt.Texts())
	}
}

func TestFakeIPDomainCanBeCopied(t *testing.T) {
	for _, test := range []struct {
		network model.Network
		want    string
	}{
		{fixtures.FakeIP(fixtures.Workshop()), "node.example.com"},
		{fixtures.ServersFakeIP(fixtures.Corp()), "controlplane.example.com"},
	} {
		_, tt := openNetwork(t, test.network)
		click(t, tt, "Copy Domain")
		if tt.Clipboard() != test.want {
			t.Errorf("copied %q, want %q", tt.Clipboard(), test.want)
		}
	}
}

func TestOverlapText(t *testing.T) {
	ui.NewTester(func() {}, 1, 1).SetLocale("en")
	for _, test := range []struct {
		overlap model.Overlap
		want    string
	}{
		{model.Overlap{Network: "home", Local: "L"}, "home has the same LAN range. On this PC it is L; access by name is not affected."},
		{model.Overlap{Network: "home"}, "home has the same LAN range, and there is no room to map this one. It is out of reach."},
		{model.Overlap{Part: "P", Network: "home", Local: "L"}, "P is also in the LAN of home. On this PC it is L."},
		{model.Overlap{Part: "P", Network: "home"}, "P is also in the LAN of home, and there is no room to map it. It is out of reach."},
		{model.Overlap{Local: "L"}, "This PC's LAN has the same range. On this PC it is L; access by name is not affected."},
		{model.Overlap{}, "This PC's LAN has the same range, and there is no room to map this one. It is out of reach."},
		{model.Overlap{Part: "P", Local: "L"}, "P is also this PC's LAN. On this PC it is L."},
		{model.Overlap{Part: "P"}, "P is also this PC's LAN, and there is no room to map it. It is out of reach."},
	} {
		if got := overlapText(test.overlap); got != test.want {
			t.Errorf("%+v: %q, want %q", test.overlap, got, test.want)
		}
	}
}
