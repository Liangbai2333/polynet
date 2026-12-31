package view

import (
	"slices"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// with has the networks of the design, with one that is added or takes the place
// of the one with its name.
func with(n model.Network) model.Status {
	s := fixtures.Status()
	i := slices.IndexFunc(s.Networks, func(other model.Network) bool { return other.Name == n.Name })
	if i < 0 {
		s.Networks = append(s.Networks, n)
	} else {
		s.Networks[i] = n
	}
	return s
}

func onPage(network string) func(v *testView) {
	return func(v *testView) { v.Page.Set(state.Page{Kind: state.NetworkPage, Network: network}) }
}

func init() {
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	friends, workshop := fixtures.Friends(), fixtures.Workshop()
	page := func(name string, n model.Network) screen { return window(name, with(n), onPage(n.Name)) }
	// As much higher as the page of the Mac app is.
	high := func(height float32, s screen) screen {
		s.height = height + WindowHeight - 520
		return s
	}
	// Change may be nil.
	sheet := func(name string, n model.Network, kind state.SheetKind, change func(v *testView)) screen {
		return window(name, with(n), func(v *testView) {
			onPage(n.Name)(v)
			v.Sheet.Set(state.Sheet{Kind: kind, Network: n.Name})
			if change != nil {
				change(v)
			}
		})
	}
	clicked := func(s screen, what func() string) screen {
		s.after = func(tt *ui.Tester) {
			if err := tt.Click(what()); err != nil {
				panic(err)
			}
		}
		return s
	}
	screens = append(screens,
		page("4.1-home", home),
		high(660, page("4.1-home-whole", home)),
		// The Mac has no pictures of what opens with a click: this, the menu and the
		// details of an error.
		clicked(high(660, page("4.1-home-offline-devices", home)), text.DeviceOffline),
		page("4.2-corp", corp),
		page("4.3-lab", lab),
		high(620, page("4.3-lab-whole", lab)),
		high(760, page("4.3-overlaps", fixtures.Overlaps())),
		high(640, page("4.3-long", fixtures.Long())),
		page("4.3-large", fixtures.Large(200)),
		window("4.3-servers", fixtures.Status(fixtures.Servers()), onPage("home")),
		clicked(page("4.4-menu", home), text.MoreActions),
		page("4.5-paused", fixtures.Paused(lab)),
		page("4.6-login-expired", fixtures.LoginExpired(corp)),
		page("4.6-login-failed", fixtures.LoginFailed(corp)),
		clicked(page("4.6-login-failed-details", fixtures.LoginFailed(corp)), text.ProblemDetails),
		page("4.7-cannot-connect", fixtures.CannotConnect(workshop)),
		page("4.7-cannot-connect-tailnet", fixtures.CannotConnect(friends)),
		page("4.7-fake-ip", fixtures.FakeIP(workshop)),
		page("4.7-servers-lost", fixtures.ServersLost(corp)),
		page("4.7-servers-fake-ip", fixtures.ServersFakeIP(corp)),
		page("4.7-start-failed", fixtures.Failed(workshop)),
		window("4.7-offline", fixtures.Offline(), onPage("workshop")).moving(),
		sheet("4.8-remove", home, state.RemoveSheet, nil),
		sheet("4.8-remove-easytier", lab, state.RemoveSheet, nil),
		sheet("4.8-remove-long", fixtures.Long(), state.RemoveSheet, nil),
		clicked(sheet("4.8-removing", home, state.RemoveSheet, func(v *testView) { v.Go = func(func()) {} }), text.Remove).moving(),
		clicked(sheet("4.8-remove-failed", home, state.RemoveSheet, func(v *testView) { v.daemon.Err = &model.DaemonError{Kind: model.Unreachable} }), text.Remove),
		sheet("4.9-log-out", home, state.LogoutSheet, nil),
		page("4.10-needs-login", fixtures.NeedsLogin(corp)),
		page("5.5-needs-approval", fixtures.NeedsApproval(friends)),
		page("5.6-friends", friends),
		page("5.7-workshop", workshop),
		page("5.8-connecting", fixtures.Connecting(workshop)).moving(),
	)
}
