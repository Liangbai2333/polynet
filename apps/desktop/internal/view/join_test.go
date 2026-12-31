package view

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/internal/problem"
)

// heardDaemon notes what the user joins or saves. The app hears at once of a
// network that is there.
type heardDaemon struct {
	*fixtures.Daemon
	v        *testView
	network  string
	settings model.Settings
}

func (d *heardDaemon) Add(ctx context.Context, network string, s model.Settings) error {
	d.network, d.settings = network, s
	if err := d.Daemon.Add(ctx, network, s); err != nil {
		return err
	}
	for status := range d.WatchStatus(ctx) {
		d.v.answer(status)
		break
	}
	return nil
}

func (d *heardDaemon) Update(ctx context.Context, network string, s model.Settings) error {
	d.network, d.settings = network, s
	return d.Daemon.Update(ctx, network, s)
}

// openJoin opens the sheet to join a network of this kind.
func openJoin(t *testing.T, k model.Kind) (*testView, *heardDaemon, *ui.Tester) {
	v := newView(t, fixtures.Status())
	d := &heardDaemon{Daemon: v.daemon, v: v}
	v.Daemon = d
	v.Sheet.Set(state.Sheet{Kind: state.JoinSheet, Join: k})
	return v, d, open(t, v)
}

// fill goes to a field with the keyboard, which selects what is in it, and types.
func fill(t *testing.T, tt *ui.Tester, field, value string) {
	t.Helper()
	for range 20 {
		if tt.Focused(field) {
			tt.Command("selectAll")
			tt.Type(value)
			return
		}
		tt.Key(0, ui.KeyTab)
	}
	t.Fatalf("Tab never gets to %q", field)
}

func (v *testView) wantClosed(t *testing.T) {
	t.Helper()
	if v.Sheet.Peek() != (state.Sheet{}) {
		t.Errorf("sheet %+v", v.Sheet.Peek())
	}
}

func TestJoinTheFirstNetwork(t *testing.T) {
	v := newView(t, fixtures.NoNetworks())
	tt := open(t, v)
	tt.Key(0, ui.KeyEnter)
	for name, back := range map[string]func(){"Back": func() { click(t, tt, "Back") }, "Esc": func() { tt.Key(0, ui.KeyEscape) }} {
		tt.Advance(time.Second)
		if !tt.HasText("Which Network Do You Want to Join?") {
			t.Fatalf("texts %q", tt.Texts())
		}
		back()
		tt.Advance(time.Second)
		if !tt.HasText("No Networks Yet") {
			t.Errorf("texts after %s %q", name, tt.Texts())
		}
		click(t, tt, "Join Network…")
	}
	click(t, tt, "Join an EasyTier Network…")
	if want := (state.Sheet{Kind: state.JoinSheet, Join: model.EasyTier}); v.Sheet.Peek() != want || !tt.Focused("Local name") {
		t.Errorf("sheet %+v", v.Sheet.Peek())
	}
	if !tt.Checked("EasyTier") || !tt.HasText("Use the same network name and password") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestJoinWithTheKeyboard(t *testing.T) {
	v, d, tt := openJoin(t, model.EasyTier)
	var order []string
	names := []string{"Local name", "Network name", "Password", "Node", "Add Node…", "This PC’s IP", "Cancel", "Join", "EasyTier"}
	fill(t, tt, "Local name", "workshop")
	for range names {
		for _, name := range names {
			if tt.Focused(name) {
				order = append(order, name)
			}
		}
		if len(order) == 6 { // now the button can be used
			fill(t, tt, "Network name", "my-workshop")
			fill(t, tt, "Password", "correct-horse")
			fill(t, tt, "Node", "tcp://node.example.com:11010")
			fill(t, tt, "This PC’s IP", "10.200.0.5/24")
		}
		tt.Key(0, ui.KeyTab)
	}
	if !slices.Equal(order, names) {
		t.Errorf("Tab goes to %q, want %q", order, names)
	}
	fill(t, tt, "This PC’s IP", "10.200.0.6/24")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	want := fixtures.WorkshopSettings()
	want.EasyTier.Secret, want.EasyTier.Address = "correct-horse", "10.200.0.6/24"
	if d.network != "workshop" || !reflect.DeepEqual(d.settings, want) {
		t.Errorf("joined %q; are the settings the same: %v", d.network, reflect.DeepEqual(d.settings, want))
	}
	v.wantClosed(t)
	if v.Page.Peek() != (state.Page{Kind: state.NetworkPage, Network: "workshop"}) || !tt.HasText("Connecting") {
		t.Errorf("page %+v, texts %q", v.Page.Peek(), tt.Texts())
	}
}

// What is wrong shows under the field, once the user leaves it, until they
// change it.
func TestMistakesInTheForm(t *testing.T) {
	const missing, taken = "Fill this in.", "The name corp is already in use."
	v, _, tt := openJoin(t, model.Tailscale)
	fill(t, tt, "Local name", "corp")
	if tt.HasText(taken) || !tt.HasText("for names like nas.corp") {
		t.Errorf("texts while typing %q", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Advance(time.Second)
	field, _ := tt.AccessByRole(ui.RoleTextField, "Local name")
	if !tt.HasExactText(taken) || tt.HasText("for names like") || !disabled(t, tt, "Continue to Login") || field.Description != taken {
		t.Errorf("texts %q, description %q", tt.Texts(), field.Description)
	}
	// Enter goes to what has to change.
	tt.Key(0, ui.KeyEnter)
	if !tt.Focused("Local name") || len(v.daemon.Calls) > 0 {
		t.Errorf("calls %q", v.daemon.Calls)
	}
	tt.Command("selectAll")
	tt.Command("delete")
	tt.Advance(time.Second)
	if tt.HasText(taken) || tt.HasText(missing) || disabled(t, tt, "Continue to Login") {
		t.Errorf("texts after a change %q", tt.Texts())
	}
	click(t, tt, "Continue to Login")
	if !tt.HasExactText(missing) || !tt.Focused("Local name") {
		t.Errorf("texts after sending nothing %q", tt.Texts())
	}
}

func TestMistakeTexts(t *testing.T) {
	seen := map[string]model.MistakeKind{}
	for k := model.Missing; k <= model.UnknownMistake; k++ {
		m := model.Mistake{Kind: k, Limit: 32, Network: "corp", Detail: "too_blue"}
		got := mistakeText(m, model.NameField, "workshop")
		if other, ok := seen[got]; ok || got == "" {
			t.Errorf("%v: %q, as for %v", k, got, other)
		}
		seen[got] = k
		for part, only := range map[string]model.MistakeKind{"32": model.TooLong, "corp": model.InNetwork, "too_blue": model.UnknownMistake} {
			if strings.Contains(got, part) != (k == only) {
				t.Errorf("%v: %q, and %q", k, got, part)
			}
		}
	}
	for field, want := range map[model.FieldKind]string{
		model.ControlURLField: "https://hs.example.com", model.NodeField: "tcp://node.example.com:11010", model.AddressField: "10.200.0.5/24", model.SecretField: "This name",
	} {
		if got := mistakeText(model.Mistake{Kind: model.Malformed}, field, ""); !strings.Contains(got, want) {
			t.Errorf("%v: %q, want %q", field, got, want)
		}
	}
	if got := mistakeText(model.Mistake{Kind: model.Characters}, model.HostNameField, ""); strings.Contains(got, "small") {
		t.Errorf("host names can have capitals: %q", got)
	}
}

func TestNodesInTheForm(t *testing.T) {
	_, d, tt := openJoin(t, model.EasyTier)
	fill(t, tt, "Node", "tcp://a.example.com:1")
	click(t, tt, "Add Node…")
	tt.Type("tcp://b.example.com:1")
	click(t, tt, "Add Node…")
	tt.Type("tcp://c.example.com:1")
	click(t, tt, "Remove This Node") // the first
	fill(t, tt, "Local name", "workshop")
	fill(t, tt, "Network name", "my-workshop")
	fill(t, tt, "Password", "correct-horse")
	fill(t, tt, "This PC’s IP", "10.200.0.5/24")
	click(t, tt, "Join")
	if want := []string{"tcp://b.example.com:1", "tcp://c.example.com:1"}; d.settings.EasyTier == nil || !slices.Equal(d.settings.EasyTier.Nodes, want) {
		t.Errorf("nodes %+v, texts %q", d.settings.EasyTier, tt.Texts())
	}
}

func TestTheOtherKindOfNetwork(t *testing.T) {
	v, _, tt := openJoin(t, model.Tailscale)
	fill(t, tt, "Local name", "workshop")
	fill(t, tt, "Control server", "https://hs.example.com")
	click(t, tt, "EasyTier")
	if !tt.Focused("Local name") {
		t.Error("the next thing to do is to fill in the form")
	}
	if tt.HasText("Control server") || !tt.HasText("Network name") || !tt.HasExactText("Join") {
		t.Errorf("texts %q", tt.Texts())
	}
	click(t, tt, "Tailscale")
	if !tt.HasExactText("workshop") || !tt.HasExactText("https://hs.example.com") || tt.HasText("Network name") {
		t.Errorf("texts %q", tt.Texts())
	}
	v.closeSheet()
}

// The line break that comes from copying a password would become a space.
func TestPasteAPassword(t *testing.T) {
	v, _, tt := openJoin(t, model.EasyTier)
	fill(t, tt, "Password", "old")
	tt.Command("selectAll")
	tt.SetClipboard("correct horse\r\n")
	tt.Command("paste")
	v.Sheet.Set(state.Sheet{Kind: state.JoinSheet, Join: model.EasyTier}) // the same
	all := strings.Join(tt.Texts(), "\n")
	for _, a := range tt.AccessAll() {
		all += a.Name + a.Value + a.Description
	}
	if strings.Contains(all, "correct") {
		t.Error("the password can be read")
	}
	if want := strings.Repeat("•", len("correct horse")); !tt.HasExactText(want) {
		t.Errorf("texts %q, want %q", tt.Texts(), want)
	}
}

// Everything is still there, and the user is where something has to change.
func TestTheDaemonRefusesTheForm(t *testing.T) {
	refuse := func(field string) *model.DaemonError {
		return &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.InvalidConfig,
			Params: map[string]string{problem.ParamField: "networks[3]." + field, problem.ParamReason: problem.ReasonReservedName}}}}
	}
	for _, test := range []struct {
		err  *model.DaemonError
		want string
	}{
		{refuse("name"), "friends is a public domain"}, {&model.DaemonError{Kind: model.Unreachable}, "The background service is not running."},
	} {
		v, d, tt := openJoin(t, model.Tailscale)
		fill(t, tt, "Local name", "friends")
		fill(t, tt, "Control server", "https://hs.example.com")
		tt.Key(0, ui.KeyTab)
		d.Err = test.err
		var join func()
		v.Go = func(f func()) { join = f }
		click(t, tt, "Continue to Login")
		join()
		tt.Advance(time.Second)
		if !tt.HasText(test.want) || !tt.HasExactText("friends") || !tt.HasExactText("https://hs.example.com") {
			t.Errorf("texts %q, want %q", tt.Texts(), test.want)
		}
		if named := test.err.Kind == model.Refused; tt.Focused("Local name") != named || disabled(t, tt, "Continue to Login") != named {
			t.Errorf("%v: focus or button", test.err)
		}
		click(t, tt, "Cancel")
		v.wantClosed(t)
		if v.Joining.Peek() != nil {
			t.Error("the next sheet would have this form")
		}
	}
}

func TestTheFormIsGoneWithItsSheet(t *testing.T) {
	v := newView(t, fixtures.Status())
	withForm(checked(withNodes(fixtures.EasyTierForm(), "node.example.com")))(v)
	j := v.Joining.Peek()
	tt := open(t, v)
	v.Joining.Set(nil) // it was not sent
	focused := ""
	for _, a := range tt.AccessAll() {
		if a.Focused {
			focused = a.Name + " " + a.Value
		}
	}
	if focused != "Node node.example.com" {
		t.Errorf("the focus is not where the first mistake is, but on %q", focused)
	}
	if f := j.Form.Peek(); f.Value(one(model.SecretField)) == "" {
		t.Fatal("there is no password")
	}
	click(t, tt, "Cancel")
	if f := j.Form.Peek(); f.Value(one(model.SecretField)) != "" {
		t.Error("the password is still there")
	}
}

func TestLongNameInTheExample(t *testing.T) {
	_, _, tt := openJoin(t, model.Tailscale)
	fill(t, tt, "Local name", longName)
	if !tt.HasText("for names like nas.the-computers-of-everyb….") {
		t.Errorf("texts %q", tt.Texts())
	}
}

// A click next to a form would lose what is in it, so it does nothing. Esc is the
// button to cancel.
func TestOnlyButtonsCloseForms(t *testing.T) {
	outside := func(tt *ui.Tester) { tt.ClickAt(ui.Point{X: 20, Y: 500}); tt.Advance(time.Second) }
	esc := func(tt *ui.Tester) { tt.Key(0, ui.KeyEscape); tt.Advance(time.Second) }

	v, _, tt := openJoin(t, model.EasyTier)
	fill(t, tt, "Password", "correct-horse")
	fill(t, tt, "Local name", "workshop")
	outside(tt)
	if v.Sheet.Peek().Kind != state.JoinSheet || !tt.HasExactText("workshop") {
		t.Errorf("sheet %+v, texts %q", v.Sheet.Peek(), tt.Texts())
	}
	esc(tt)
	v.wantClosed(t)

	v = newView(t, fixtures.Status())
	withSettings("home", model.Settings{Tailscale: &model.TailscaleSettings{}})(v)
	tt = open(t, v)
	outside(tt)
	if v.Sheet.Peek().Kind != state.SettingsSheet {
		t.Errorf("sheet %+v", v.Sheet.Peek())
	}
	esc(tt)
	v.wantClosed(t)

	// A question has nothing to lose.
	v, tt = openSheet(t, fixtures.Home(), state.LogoutSheet)
	outside(tt)
	v.wantClosed(t)
}

// Cancel then is for the network and not only for the sheet, which stays until
// that is done.
func TestCancelWhileJoining(t *testing.T) {
	for name, cancel := range map[string]func(t *testing.T, tt *ui.Tester){
		"button": func(t *testing.T, tt *ui.Tester) { click(t, tt, "Cancel") },
		"Esc":    func(_ *testing.T, tt *ui.Tester) { tt.Key(0, ui.KeyEscape); tt.Advance(time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			v, _, tt := openJoin(t, model.Tailscale)
			fill(t, tt, "Local name", "friends")
			var join func()
			v.Go = func(f func()) { join = f }
			click(t, tt, "Continue to Login")
			if !disabled(t, tt, "Continue to Login") || disabled(t, tt, "Cancel") {
				t.Error("the buttons while it is added")
			}
			cancel(t, tt)
			cancel(t, tt)
			if v.Sheet.Peek().Kind != state.JoinSheet || !disabled(t, tt, "Cancel") {
				t.Errorf("sheet %+v", v.Sheet.Peek())
			}
			join()
			tt.Advance(time.Second)
			v.wantClosed(t)
			if want := []string{"Add", "Remove"}; !slices.Equal(v.daemon.Calls, want) {
				t.Errorf("calls %q", v.daemon.Calls)
			}
		})
	}
}

// The window can be closed while a network is joined. The next one goes on with
// it, and with everything that was filled in if the daemon refuses it then.
func TestJoiningGoesOnWithoutTheWindow(t *testing.T) {
	v, d, tt := openJoin(t, model.EasyTier)
	for field, value := range map[string]string{
		"Local name": "workshop", "Network name": "my-workshop", "Password": "correct-horse",
		"Node": "tcp://node.example.com:11010", "This PC’s IP": "10.200.0.5/24",
	} {
		fill(t, tt, field, value)
	}
	tt.Key(0, ui.KeyTab)
	d.Err = &model.DaemonError{Kind: model.Unreachable}
	var join func()
	v.Go = func(f func()) { join = f }
	click(t, tt, "Join")
	tt.Close()
	tt = open(t, v)
	if !disabled(t, tt, "Join") {
		t.Error("it can be joined twice")
	}
	tt.Close()
	join()
	tt = open(t, v)
	if !tt.HasExactText("workshop") || !tt.HasExactText("my-workshop") || !tt.HasText("•••") || !tt.HasText("The background service is not running.") {
		t.Errorf("texts %q", tt.Texts())
	}
	j := v.Joining.Peek()
	click(t, tt, "Cancel")
	if f := j.Form.Peek(); f.Value(one(model.SecretField)) != "" || v.Joining.Peek() != nil {
		t.Error("the password is still there")
	}
}

// The buttons can always be seen, however small the window is and however long
// the form.
func TestSheetInASmallWindow(t *testing.T) {
	v := newView(t, fixtures.Status())
	withForm(checked(withNodes(fixtures.EasyTierForm(), "a", "b", "c", "d", "e", "f")))(v)
	tt := open(t, v)
	for _, height := range []float32{WindowHeight, 400, 320} {
		tt.Resize(WindowWidth, height)
		tt.Advance(time.Second)
		title, _ := tt.AccessByRole(ui.RoleHeading, "Join a Network")
		b, _ := tt.AccessByRole(ui.RoleButton, "Join")
		if title.Bounds.H < 24 || title.Bounds.Y < 0 || b.Bounds.H < 24 || b.Bounds.Y+b.Bounds.H > height {
			t.Errorf("height %v: title %+v, button %+v", height, title.Bounds, b.Bounds)
		}
	}
	fill(t, tt, "This PC’s IP", "10.200.0.7/24") // scrolls to it
	a, _ := tt.AccessByRole(ui.RoleTextField, "This PC’s IP")
	if a.Offscreen || a.Bounds.H < 20 {
		t.Errorf("the field with the focus is at %+v", a.Bounds)
	}
}

// live is a view whose goroutines run, with a clock that only the test moves.
type live struct {
	*testView
	t      *testing.T
	tt     *ui.Tester
	posts  chan func()
	opened []string // in the browser
}

func liveView(t *testing.T, s model.Status, test func(l *live)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer synctest.Wait()
		defer cancel()
		l := &live{t: t, posts: make(chan func()), testView: &testView{daemon: fixtures.NewDaemon(s)}}
		app := state.New(ctx, l.daemon, func() bool { return true }, func(f func()) {
			done := make(chan struct{})
			select {
			case l.posts <- func() { f(); close(done) }:
				<-done
			case <-ctx.Done():
			}
		})
		app.UsesTraffic = false
		app.OpenPage = func(url string) error { l.opened = append(l.opened, url); return nil }
		l.View = &View{App: app, OpenWindow: func() {}}
		l.Follow()
		l.advance(time.Second)
		l.tt = open(t, l.testView)
		test(l)
		l.tt.Close()
	})
}

// advance lets the time go on for the goroutines and for the window.
func (l *live) advance(d time.Duration) {
	for end := time.After(d); ; {
		synctest.Wait()
		select {
		case f := <-l.posts:
			f()
			continue
		default:
		}
		select {
		case f := <-l.posts:
			f()
		case <-end:
			if l.tt != nil {
				l.tt.Advance(d)
			}
			return
		}
	}
}

func (l *live) click(what string) { l.t.Helper(); click(l.t, l.tt, what); l.advance(time.Second) }

func (l *live) network(name string, change func(n *model.Network)) {
	l.daemon.Change(func(s *model.Status) {
		for i := range s.Networks {
			if s.Networks[i].Name == name {
				change(&s.Networks[i])
			}
		}
	})
	l.advance(100 * time.Millisecond)
}

func (l *live) want(texts ...string) {
	l.t.Helper()
	for _, want := range texts {
		if !l.tt.HasText(want) {
			l.t.Errorf("texts %q, want %q", l.tt.Texts(), want)
		}
	}
}

// From the first page to the network that is there.
func TestJoinATailnet(t *testing.T) {
	liveView(t, fixtures.NoNetworks(), func(l *live) {
		l.click("Join Network…")
		l.click("Join a Tailscale Network…")
		l.tt.Type("friends")
		l.click("Continue to Login")
		l.want("Log In in Your Browser", "Log in on the page that has opened.", "login.example.com/a/1234567890")
		if want := []string{"https://login.example.com/a/1234567890"}; !slices.Equal(l.opened, want) {
			t.Errorf("opened %q", l.opened)
		}
		l.click("Copy Link")
		if got := l.tt.Clipboard(); got != "https://login.example.com/a/1234567890" {
			t.Errorf("copied %q", got)
		}
		l.click("Open Page Again")
		if len(l.opened) != 2 {
			t.Errorf("opened %q", l.opened)
		}
		l.tt.ClickAt(ui.Point{X: 20, Y: 500})
		l.tt.Key(0, ui.KeyEnter) // there is nothing to agree to
		l.network("friends", func(n *model.Network) { *n = fixtures.Connecting(fixtures.Friends()) })
		l.want("Connecting to friends", "You are logged in.")
		l.network("friends", func(n *model.Network) { *n = fixtures.Friends() })
		l.want("Connected to friends")
		l.advance(2 * time.Second)
		l.want("printer")
		l.wantClosed(t)
	})
}

func TestLoginAgain(t *testing.T) {
	liveView(t, with(fixtures.LoginExpired(fixtures.Corp())), func(l *live) {
		l.Page.Set(state.Page{Kind: state.NetworkPage, Network: "corp"})
		l.advance(time.Second)
		l.click("Log In in Browser")
		l.want("Log in on the page that has opened.")
		l.network("corp", func(n *model.Network) { *n = fixtures.LoginFailed(*n) })
		l.want("Login Failed", "unable to validate API key")
		if l.tt.HasText("Open Page Again") {
			t.Errorf("texts %q", l.tt.Texts())
		}
		l.network("corp", func(n *model.Network) { *n = fixtures.NeedsLogin(*n) })
		l.want("Login Failed")
		l.tt.Key(0, ui.KeyEnter) // Try Again
		l.advance(time.Second)
		l.want("Log in on the page that has opened.")
		l.network("corp", func(n *model.Network) { *n = fixtures.LoginFailed(*n) })
		l.network("corp", func(n *model.Network) { *n = fixtures.NeedsLogin(*n) })
		l.click("Try Again")
		l.want("Log in on the page that has opened.")
		if len(l.opened) != 3 {
			t.Errorf("opened %q", l.opened)
		}
		l.tt.Key(0, ui.KeyEscape)
		l.advance(time.Second)
		l.wantClosed(t)
		// The login is over, so nothing leads anywhere any more, and another daemon is
		// not asked for one.
		l.daemon.Change(func(s *model.Status) { s.StartedAt = s.StartedAt.Add(time.Minute) })
		l.advance(time.Second)
		if n := len(l.daemon.Calls); n != 3 {
			t.Errorf("calls %q", l.daemon.Calls)
		}
		l.Page.Set(state.Page{})
		l.network("corp", func(n *model.Network) { *n = fixtures.Corp() })
		l.advance(time.Minute)
		if l.Page.Peek() != (state.Page{}) {
			t.Errorf("page %+v", l.Page.Peek())
		}
	})
}

func TestLoginPhases(t *testing.T) {
	failed := &model.DaemonError{Kind: model.NotAllowed}
	for step, want := range map[state.LoginStep]struct {
		text    string
		buttons []string // with a "-" if it cannot be used
	}{
		state.LoginPreparing:   {"The login page is about to open.", []string{"Cancel", "-Open Page Again"}},
		state.LoginSlow:        {"has not answered yet", []string{"Cancel", "Try Again"}},
		state.LoginOffline:     {"This PC is offline.", []string{"Cancel", "-Open Page Again"}},
		state.LoginOpened:      {"page that has opened", []string{"Copy Link", "Cancel", "Open Page Again"}},
		state.LoginReplaced:    {"The earlier page has expired.", []string{"Copy Link", "Cancel", "Open Page Again"}},
		state.LoginNotOpened:   {"The browser did not open.", []string{"Copy Link", "Cancel", "Open Page Again"}},
		state.LoginConnecting:  {"You are logged in.", []string{"Cancel"}},
		state.LoginConnected:   {"Connected to friends", nil},
		state.LoginUnsafeLink:  {"does not use https", []string{"Cancel", "Try Again"}},
		state.LoginFailed:      {"This account may not use Polynet", []string{"Cancel", "Try Again"}},
		state.LoginInterrupted: {"to answer again", []string{"Cancel", "-Open Page Again"}},
	} {
		v := newView(t, fixtures.Status())
		withLogin("friends", state.LoginPhase{Step: step, Link: fixtures.LoginPage, Err: failed})(v)
		tt := open(t, v)
		var buttons []string
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton {
				name := a.Name
				if a.Disabled {
					name = "-" + name
				}
				buttons = append(buttons, name)
			}
		}
		if !tt.HasText(want.text) || !slices.Equal(buttons, want.buttons) {
			t.Errorf("step %v: buttons %q, want %+v; texts %q", step, buttons, want, tt.Texts())
		}
	}
}
