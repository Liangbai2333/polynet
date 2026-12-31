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

func pageOfDevice(network, device string) state.Page {
	return state.Page{Kind: state.DevicesPage, Item: state.DeviceItem{Device: model.DeviceKey{Network: network, Device: device}}}
}

const searchPrompt = "Search devices by name or address"

func TestPanelSearchWithTheKeyboard(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := openPanel(t, v)
	if !tt.Focused(searchPrompt) {
		t.Fatal("the user has to click the field first")
	}
	selected := func(want string) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Selected && a.Name != want || a.Name == want && a.Role == ui.RoleButton && !a.Selected {
				t.Errorf("%q selected: %v, want %q", a.Name, a.Selected, want)
			}
		}
	}
	tt.Key(0, ui.KeyEnter) // nothing is searched for yet
	tt.Type("na")
	tt.Advance(time.Second)
	selected("nas.home")
	tt.Key(0, ui.KeyDown)
	selected("nas.lab")
	tt.Key(0, ui.KeyDown) // there are only two
	selected("nas.lab")
	// What the daemon says every now and then changes nothing for the user.
	v.daemon.Change(func(s *model.Status) { s.Networks[1].Paused = true })
	v.sync(t)
	tt.Advance(time.Second)
	selected("nas.lab")
	if v.opened != 0 {
		t.Error("the window opened too early")
	}
	tt.Key(0, ui.KeyEnter)
	if v.Page.Peek() != pageOfDevice("lab", "nas") || v.opened != 1 {
		t.Errorf("page %+v, opened %d times", v.Page.Peek(), v.opened)
	}

	// Another search begins at its first device.
	tt.Type("s")
	tt.Advance(time.Second)
	selected("nas.home")
	tt.Key(0, ui.KeyUp)
	selected("nas.home")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(".lab")
	tt.Advance(time.Second)
	tt.Key(0, ui.KeyDown)
	selected("pi.lab")
	tt.Type("x")
	tt.Advance(time.Second)
	if !tt.HasText("No Device Found") {
		t.Errorf("texts %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if v.opened != 1 {
		t.Error("opens something although nothing was found")
	}
}

func TestPanelScrollsToTheSelection(t *testing.T) {
	v := newView(t, fixtures.Status(fixtures.Servers()))
	tt := openPanel(t, v)
	tt.Type("us")
	tt.Advance(time.Second)
	last := "us-east-testing-03.home"
	if a, ok := tt.AccessNamed(last); !ok || !a.Offscreen {
		t.Fatalf("there is room for all: %+v", a)
	}
	for range fixtures.Servers().Devices {
		tt.Key(0, ui.KeyDown)
	}
	tt.Advance(time.Second)
	if a, _ := tt.AccessNamed(last); !a.Selected || a.Bounds != a.UnclippedBounds {
		t.Errorf("the last device %+v", a)
	}
}

// On a low screen the networks scroll, and what is below them stays there.
func TestPanelOnALowScreen(t *testing.T) {
	const height = 300
	v := newView(t, fixtures.Status(fixtures.Many()...))
	tt := openPanel(t, v)
	tt.Resize(PanelWidth, height)
	if a, ok := tt.AccessNamed("Open Main Window"); !ok || a.UnclippedBounds.Y+a.UnclippedBounds.H > height {
		t.Errorf("out of reach: %+v", a.UnclippedBounds)
	}
}

// Esc closes the panel at once. Elsewhere it would clear the field first.
func TestEscClosesThePanel(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := openPanel(t, v)
	tt.Type("na")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if v.closed != 1 || !tt.HasText("nas.lab") {
		t.Errorf("closed %d times, texts %q", v.closed, tt.Texts())
	}
}

func TestPanelSearchWithoutConnectedNetworks(t *testing.T) {
	v := newView(t, fixtures.Status(fixtures.Paused(fixtures.Home())))
	tt := openPanel(t, v)
	tt.Type("nas")
	tt.Advance(time.Second)
	if !tt.HasText("No Network Connected") {
		t.Errorf("texts %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("  ")
	tt.Advance(time.Second)
	if !tt.HasText("home") {
		t.Errorf("texts without a search %q", tt.Texts())
	}
}

func TestPanelLeadsToTheWindow(t *testing.T) {
	status := fixtures.Status(fixtures.Home(), fixtures.LoginExpired(fixtures.Corp()), fixtures.Lab())
	for _, test := range []struct {
		click string
		page  state.Page
		sheet state.Sheet
	}{
		{"home", state.Page{Kind: state.NetworkPage, Network: "home"}, state.Sheet{}},
		{"Log in to corp", state.Page{Kind: state.NetworkPage, Network: "corp"}, state.Sheet{Kind: state.LoginSheet, Network: "corp"}},
		{"Join Network…", state.Page{}, state.Sheet{Kind: state.JoinSheet, Join: model.Tailscale}},
		{"Open Main Window", state.Page{}, state.Sheet{}},
	} {
		v := newView(t, status)
		click(t, openPanel(t, v), test.click)
		if v.Page.Peek() != test.page || v.Sheet.Peek() != test.sheet || v.opened != 1 {
			t.Errorf("%s: page %+v, sheet %+v, opened %d times", test.click, v.Page.Peek(), v.Sheet.Peek(), v.opened)
		}
	}
}

// Everything in the panel can be reached with the Tab key, in the order in which
// it is there.
func TestPanelWithTheTabKey(t *testing.T) {
	v := newView(t, fixtures.Status(fixtures.Home(), fixtures.LoginExpired(fixtures.Corp())))
	tt := openPanel(t, v)
	want := []string{searchPrompt, "home", text.NetworkEnabled("home"), "corp", "Log in to corp", "Join Network…", "Open Main Window"}
	var got []string
	for range want {
		for _, a := range tt.AccessAll() {
			if a.Focused {
				got = append(got, a.Name)
			}
		}
		tt.Key(0, ui.KeyTab)
	}
	if !slices.Equal(got, want) {
		t.Errorf("focus goes to %q, want %q", got, want)
	}
}

func TestPanelDetails(t *testing.T) {
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	for _, test := range []struct {
		networks []model.Network
		want     string
	}{
		{[]model.Network{home, lab}, text.OverviewDevices(6)}, // without those that are offline
		{[]model.Network{home, fixtures.Paused(lab)}, text.OverviewDevicesPaused(3, "lab")},
		{[]model.Network{home, fixtures.LoginExpired(corp)}, text.OverviewLoginExpired("corp")},
		{[]model.Network{fixtures.Connecting(lab)}, ""},
		{[]model.Network{fixtures.Paused(lab)}, text.OverviewAllPausedMessage()},
	} {
		if got := panelDetail(fixtures.Status(test.networks...).Headline()); got != test.want {
			t.Errorf("detail %q, want %q", got, test.want)
		}
	}
	for _, test := range []struct {
		network model.Network
		want    string
	}{
		{home, text.PanelNetworkConnected("Tailscale", 3)}, {fixtures.Paused(home), text.PanelNetworkPaused()},
		{fixtures.NeedsLogin(home), text.ConditionNeedsLogin()}, {fixtures.LoginExpired(home), text.LoginExpired()},
		{fixtures.ServersLost(home), text.ConditionCannotConnect()},
	} {
		if got := panelNetworkText(test.network); got != test.want {
			t.Errorf("network %q, want %q", got, test.want)
		}
	}
}

func TestTrayIcon(t *testing.T) {
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	many := slices.DeleteFunc(fixtures.Many(), func(n model.Network) bool { return n.State != model.Connected })
	networks := func(n ...model.Network) func(*testView) {
		return func(v *testView) { v.answer(fixtures.Status(n...)) }
	}
	attention := func(count, attention int) string {
		return text.MenuBarConnectedAttention{Count: count, Attention: attention}.String()
	}
	for name, test := range map[string]struct {
		is   func(v *testView)
		file string
		text func() string
	}{
		"one":           {networks(home, fixtures.Connecting(corp), fixtures.Paused(lab)), "1.svg", func() string { return text.MenuBarConnected(1) }},
		"five":          {networks(many[:5]...), "5.svg", func() string { return text.MenuBarConnected(5) }},
		"seven":         {networks(many[:7]...), "5.svg", func() string { return text.MenuBarConnected(7) }},
		"trouble":       {networks(fixtures.LoginExpired(corp)), "0-error.svg", func() string { return attention(0, 1) }},
		"troubles":      {networks(fixtures.NeedsApproval(corp), home, fixtures.ServersLost(lab)), "1-error.svg", func() string { return attention(1, 2) }},
		"connecting":    {networks(fixtures.Connecting(home)), "0.svg", text.OverviewConnecting},
		"paused":        {networks(fixtures.Paused(home)), "0.svg", text.OverviewAllPaused},
		"offline":       {func(v *testView) { v.answer(fixtures.Offline()) }, "0.svg", text.OfflineTitle},
		"at first":      {func(v *testView) { v.Connection.Set(model.Connection{}) }, "0.svg", text.AppName},
		"no networks":   {func(v *testView) { v.answer(fixtures.NoNetworks()) }, "0.svg", text.WelcomeTitle},
		"stopped":       {func(v *testView) { v.lose(model.Unreachable) }, "0.svg", text.ServiceStoppedTitle},
		"not installed": {func(v *testView) { v.installed = false; v.lose(model.Unreachable) }, "0.svg", text.ProblemServiceNotInstalled},
		"not allowed":   {func(v *testView) { v.lose(model.NotAllowed) }, "0.svg", text.ServiceNotAllowedTitle},
	} {
		v := newView(t, fixtures.Status())
		test.is(v)
		icon := v.TrayIcon()
		if icon.file() != test.file || icon.Text != test.text() {
			t.Errorf("%s: %s, %q; want %s, %q", name, icon.file(), icon.Text, test.file, test.text())
		}
		if _, err := icon.PNG(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
