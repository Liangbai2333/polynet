package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// lost is a daemon that does not answer, because of this.
func lost(k model.ErrorKind) func(v *testView) { return func(v *testView) { v.lose(k) } }

// notAllowed is a daemon that does not talk to this account.
func notAllowed(user string) func(v *testView) {
	return func(v *testView) {
		c := v.Connection.Peek()
		c.Kind, c.Err = model.Lost, &model.DaemonError{Kind: model.NotAllowed, Problems: []model.Problem{{Code: problem.PermissionDenied, Params: map[string]string{problem.ParamUser: user}}}}
		v.Connection.Set(c)
	}
}

// misconfigured is a daemon with this many mistakes in its configuration file.
func misconfigured(mistakes int) func(v *testView) {
	return func(v *testView) {
		c := v.Connection.Peek()
		c.Kind, c.Err = model.Lost, &model.DaemonError{Kind: model.Misconfigured, Problems: fixtures.Mistakes()[:mistakes]}
		v.Connection.Set(c)
	}
}

func notInstalled(v *testView) {
	v.installed = false
	v.lose(model.Unreachable)
}

func init() {
	f := fixtures.Status
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	search := func(name string, s model.Status, query string) screen {
		sc := panel(name, s, nil)
		resize := sc.after
		sc.after = func(tt *ui.Tester) { tt.Type(query); resize(tt) }
		return sc
	}
	screens = append(screens,
		panel("1.1-usual", f(), nil),
		panel("1.2-paused", f(home, corp, fixtures.Paused(lab)), nil),
		panel("1.3-cannot-connect", f(home, corp, lab, fixtures.CannotConnect(fixtures.Workshop())), nil),
		panel("1.4-login", f(home, fixtures.LoginExpired(corp), lab), nil),
		panel("1.5-offline", fixtures.Offline(), nil).moving(),
		search("1.6-search", f(), "na"),
		search("1.7-search-nothing", f(), "printer"),
		panel("1.8-many", f(fixtures.Many()...), nil).moving(),
		panel("1.x-servers", f(fixtures.Servers()), nil),
		search("1.x-servers-search", f(fixtures.Servers()), "us"),
		panel("1.10-long", f(home, fixtures.Long()), nil),
		window("7.2-no-networks", fixtures.NoNetworks(), nil),
		panel("7.1-first-use", fixtures.NoNetworks(), nil),
		panel("7.3-stopped-panel", f(), lost(model.Unreachable)),
		window("7.4-stopped", f(), lost(model.Unreachable)),
		panel("7.5-not-allowed-panel", f(), notAllowed(`OFFICE\Alice Smith`)),
		window("7.6-not-allowed", f(), notAllowed("alice")),
		window("7.6-not-allowed-without-command", f(), lost(model.NotAllowed)),
		window("7.10-misconfigured", f(), misconfigured(5)),
		window("7.10-misconfigured-once", f(), misconfigured(1)),
		panel("7.10-misconfigured-panel", f(), misconfigured(5)),
		panel("7.9-not-installed-panel", f(), notInstalled),
		window("7.9-not-installed", f(), notInstalled),
		window("8.10-outdated", f(), lost(model.Outdated)),
		panel("8.12-outdated-panel", f(), lost(model.Outdated)),
		window("8.15-error", f(), lost(model.OtherError)),
		panel("8.15-error-panel", f(), lost(model.OtherError)),
		window("8.16-many", f(fixtures.Many()...), nil).moving(),
		window("8.19-refused", f(), func(v *testView) {
			v.Failure.Set(&model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.NetworkPaused, Params: map[string]string{problem.ParamNetwork: "corp"}}}})
		}),
	)
}

func openPanel(t *testing.T, v *testView) *ui.Tester {
	return show(t, screen{width: PanelWidth, height: 520, show: func(*testing.T) func() { return v.Panel(func() { v.closed++ }) }}, "en", false)
}

func TestPanelPausesNetworks(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := openPanel(t, v)
	click(t, tt, text.NetworkEnabled("lab"))
	v.sync(t)
	tt.Advance(time.Second)
	if n, _ := v.Status().Network("lab"); !n.Paused || !tt.HasText("Paused, settings are kept") {
		t.Errorf("paused: %v; texts %q", n.Paused, tt.Texts())
	}
	// A daemon that refuses: the switch goes back, and the window says why.
	v.daemon.Err = &model.DaemonError{Kind: model.Unreachable}
	click(t, tt, text.NetworkEnabled("home"))
	if v.Failure.Peek() == nil {
		t.Error("nobody says that it did not work")
	}
	if !tt.Checked(text.NetworkEnabled("home")) {
		t.Error("the switch is off, but the network is not paused")
	}
}
