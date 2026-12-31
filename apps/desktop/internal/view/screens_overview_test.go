package view

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
)

func init() {
	f := fixtures.Status
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	screens = append(screens,
		window("2.1-overview", f(), nil),
		window("2.1-overview-one", f(home), nil),
		window("2.1-overview-two", f(home, corp), nil),
		window("2.1-overview-four", f(home, corp, lab, fixtures.Friends()), nil),
		window("2.1-overview-five", f(home, corp, lab, fixtures.Friends(), fixtures.Workshop()), nil),
		window("2.1-overview-many", f(fixtures.Many()...), nil).moving(),
		window("2.1-overview-long", f(home, fixtures.Long()), nil),
		window("2.1-overview-overlaps", f(home, corp, lab, fixtures.Overlaps()), nil),
		window("2.1-overview-one-paused", f(home, fixtures.Paused(corp), lab), nil),
		window("2.1-overview-all-paused", f(fixtures.Paused(home), fixtures.Paused(corp)), nil),
		window("2.1-overview-connecting", f(fixtures.Connecting(home), fixtures.Connecting(lab)), nil).moving(),
		window("2.1-overview-trouble", f(home, fixtures.LoginExpired(corp), lab), nil),
		window("2.1-overview-troubles", f(home, fixtures.CannotConnect(corp), fixtures.Failed(lab)), nil),
		window("2.1-overview-servers-lost", f(home, fixtures.ServersLost(corp), lab), nil),
		window("2.1-overview-offline", fixtures.Offline(), nil).moving(),
	)
}

func open(t *testing.T, v *testView) *ui.Tester {
	return show(t, screen{width: WindowWidth, height: WindowHeight, show: func(*testing.T) func() { return v.Window }}, "en", false)
}

func click(t *testing.T, tt *ui.Tester, what string) {
	t.Helper()
	if err := tt.Click(what); err != nil {
		t.Fatalf("%v; there are %q", err, tt.Texts())
	}
	tt.Advance(time.Second)
}

func TestOverviewFollowsTheDaemon(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := open(t, v)
	if !tt.HasText("3 Networks Connected") || !tt.HasText("11 devices online, 1 offline") {
		t.Errorf("texts %q", tt.Texts())
	}
	v.daemon.Change(func(s *model.Status) { s.Networks[1].Paused = true })
	v.sync(t)
	tt.Advance(time.Second)
	if !tt.HasText("2 Networks Connected") || !tt.HasText("corp is paused") {
		t.Errorf("texts after a pause %q", tt.Texts())
	}
}

func TestCardsLeadToNetworks(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := open(t, v)
	click(t, tt, "3 devices online") // on the card of lab
	if want := (state.Page{Kind: state.NetworkPage, Network: "lab"}); v.Page.Peek() != want {
		t.Errorf("page %+v, want %+v", v.Page.Peek(), want)
	}
	// Somebody removes the network with the command line.
	v.answer(fixtures.Status(fixtures.Home()))
	tt.Advance(time.Second)
	if v.Page.Peek() != (state.Page{}) {
		t.Errorf("page %+v after the network is gone", v.Page.Peek())
	}
}

func TestAttentionLeadsToTheDevice(t *testing.T) {
	v := newView(t, fixtures.Status())
	click(t, open(t, v), "phone.home is connected through a relay")
	if got := v.Page.Peek().Item.Device; got != (model.DeviceKey{Network: "home", Device: "phone"}) {
		t.Errorf("device %+v", got)
	}
}
