package state

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// networks is what the daemon of a computer does with its networks.
type networks struct {
	model.Daemon
	pc        *computer
	calls     []string
	errs      map[string]error // what a call fails with
	held      map[string]chan struct{}
	settings  map[string]model.Settings
	opened    []string // in the browser
	noBrowser bool
	quiet     bool // the daemon says only later what has changed
}

// call does it also if the context ends, but does not say so then.
func (d *networks) call(ctx context.Context, name, network string, change func(s *model.Status)) error {
	d.pc.mu.Lock()
	d.calls = append(d.calls, name+" "+network)
	held, err, runs := d.held[name], d.errs[name], d.pc.runs
	d.pc.mu.Unlock()
	if held != nil {
		<-held
	}
	switch {
	case !runs:
		return unreachable
	case err != nil:
		return err
	}
	do := d.pc.change
	if d.quiet {
		do = func(f func()) { d.pc.mu.Lock(); defer d.pc.mu.Unlock(); f() }
	}
	do(func() {
		d.pc.status.Networks = slices.Clone(d.pc.status.Networks)
		change(&d.pc.status)
	})
	return ctx.Err()
}

func (d *networks) Add(ctx context.Context, network string, s model.Settings) error {
	return d.call(ctx, "add", network, func(status *model.Status) {
		d.settings[network] = s
		n := model.Network{Name: network, Kind: model.EasyTier, State: model.Connecting}
		if s.Tailscale != nil {
			n.Kind, n.State = model.Tailscale, model.NeedsLogin
		}
		status.Networks = append(status.Networks, n)
	})
}

func (d *networks) Remove(ctx context.Context, network string) error {
	return d.call(ctx, "remove", network, func(s *model.Status) {
		s.Networks = slices.DeleteFunc(s.Networks, func(n model.Network) bool { return n.Name == network })
	})
}

func (d *networks) Login(ctx context.Context, network string) error {
	return d.call(ctx, "login", network, func(s *model.Status) {
		for i := range s.Networks {
			if n := &s.Networks[i]; n.Name == network {
				n.LoginURL = ""
				n.Problems = slices.DeleteFunc(slices.Clone(n.Problems), func(p model.Problem) bool { return p.Code == problem.LoginFailed })
			}
		}
	})
}

func (d *networks) Settings(ctx context.Context, network string) (s model.Settings, host string, err error) {
	err = d.call(ctx, "settings", network, func(*model.Status) { s = d.settings[network] })
	return s, "my-pc", err
}

func (d *networks) Update(ctx context.Context, network string, s model.Settings) error {
	return d.call(ctx, "update", network, func(*model.Status) { d.settings[network] = s })
}

// desk is an app whose daemon has networks, and who sits in front of it.
type desk struct {
	*opened
	daemon *networks
}

// sitDown opens the app on a computer with these networks.
func sitDown(t *testing.T, there []model.Network, test func(d *desk)) {
	t.Helper()
	pc := &computer{runs: true, status: model.Status{StartedAt: time.Unix(1000, 0), Networks: there}}
	daemon := &networks{pc: pc, errs: map[string]error{}, held: map[string]chan struct{}{}, settings: map[string]model.Settings{}}
	pc.Daemon = daemon
	openApp(t, pc, func(a *opened) {
		a.OpenPage = func(url string) error {
			daemon.opened = append(daemon.opened, url)
			if held := daemon.held["browser"]; held != nil {
				<-held
			}
			if daemon.noBrowser {
				return errors.New("no browser")
			}
			return nil
		}
		test(&desk{a, daemon})
	})
}

// network changes one, as the daemon does by itself.
func (d *desk) network(name string, change func(n *model.Network)) {
	d.pc.change(func() {
		d.pc.status.Networks = slices.Clone(d.pc.status.Networks)
		for i := range d.pc.status.Networks {
			if n := &d.pc.status.Networks[i]; n.Name == name {
				change(n)
			}
		}
	})
	d.advance(0)
}

func (d *desk) link(name, url string) {
	d.network(name, func(n *model.Network) { n.LoginURL = url })
}

// fail has the calls with this name fail, or not any more.
func (d *desk) fail(call string, err error) { d.pc.change(func() { d.daemon.errs[call] = err }) }

// hold keeps the calls with this name waiting until release.
func (d *desk) hold(call string) (release func()) {
	held := make(chan struct{})
	d.pc.change(func() { d.daemon.held[call] = held })
	return func() {
		d.pc.change(func() { delete(d.daemon.held, call) })
		close(held)
		d.advance(0)
	}
}

// submit opens the sheet, fills in the form and sends it.
func (d *desk) submit(f model.Form) *Joining {
	j := d.NewJoining(f)
	d.Sheet.Set(Sheet{Kind: JoinSheet, Join: f.Kind()})
	j.Submit()
	d.advance(0)
	return j
}

func (d *desk) wantCalls(want ...string) {
	d.t.Helper()
	if !slices.Equal(d.daemon.calls, want) {
		d.t.Errorf("calls %q, want %q", d.daemon.calls, want)
	}
}

// wantJoined: the page of the network is there, and nothing is left of the form.
func (d *desk) wantJoined(j *Joining, name string) {
	d.t.Helper()
	d.wantOver(j)
	if want := (Page{Kind: NetworkPage, Network: name}); d.Page.Peek() != want || d.Sheet.Peek() != (Sheet{}) || d.Failure.Peek() != nil {
		d.t.Errorf("page %+v, want %+v; sheet %+v, failure %v", d.Page.Peek(), want, d.Sheet.Peek(), d.Failure.Peek())
	}
	if _, ok := d.Status().Network(name); !ok {
		d.t.Error("the app does not know the network")
	}
}

func (d *desk) wantCancelled(j *Joining) {
	d.t.Helper()
	d.wantOver(j)
	if d.Page.Peek() != (Page{}) || d.Sheet.Peek() != (Sheet{}) {
		d.t.Errorf("page %+v, sheet %+v", d.Page.Peek(), d.Sheet.Peek())
	}
}

func (d *desk) wantOver(j *Joining) {
	d.t.Helper()
	if d.Joining.Peek() != nil || j.Step.Peek() != Over {
		d.t.Errorf("joining %v, step %v", d.Joining.Peek(), j.Step.Peek())
	}
	d.wantForgotten(j)
}

func (d *desk) wantForgotten(j *Joining) {
	d.t.Helper()
	if f := j.Form.Peek(); f.Value(secretField) != "" {
		d.t.Error("the password is still there")
	}
}

// wantForm: the form is there again, as it was sent, and can be changed.
func (d *desk) wantForm(j *Joining, sent model.Form) {
	d.t.Helper()
	if d.Joining.Peek() != j || j.Step.Peek() != FillIn || d.Sheet.Peek().Kind != JoinSheet {
		d.t.Errorf("joining %p, want %p; step %v, sheet %+v", d.Joining.Peek(), j, j.Step.Peek(), d.Sheet.Peek())
	}
	if f := j.Form.Peek(); f.Changes(sent.Settings()) || f.Network() != sent.Network() {
		d.t.Error("something is not as it was filled in")
	}
}

var secretField = model.Field{Kind: model.SecretField}

func TestJoinTailnet(t *testing.T) {
	sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
		f := fixtures.TailscaleForm("friends")
		f.Set(model.Field{Kind: model.ControlURLField}, "http://hs.example.com")
		j := d.submit(f)
		if j.Step.Peek() != LoggingIn {
			t.Fatalf("step %v", j.Step.Peek())
		}
		d.wantForgotten(j)
		// Only the form says that this one may do without https.
		d.link("friends", "http://hs.example.com/a/1")
		d.network("friends", func(n *model.Network) { n.State = model.Connected })
		if j.Login.Phase.Peek().Step != LoginConnected || d.Sheet.Peek().Kind != JoinSheet {
			t.Errorf("phase %+v, sheet %+v", j.Login.Phase.Peek(), d.Sheet.Peek())
		}
		d.advance(successMoment)
		d.wantJoined(j, "friends")
		d.wantCalls("add friends", "login friends")
		if !slices.Equal(d.daemon.opened, []string{"http://hs.example.com/a/1"}) {
			t.Errorf("opened %q", d.daemon.opened)
		}
		if want := (model.Settings{Tailscale: &model.TailscaleSettings{ControlURL: "http://hs.example.com", AcceptRoutes: true}}); !reflect.DeepEqual(d.daemon.settings["friends"], want) {
			t.Errorf("settings %+v", d.daemon.settings["friends"].Tailscale)
		}
	})
}

func TestJoinEasyTierNetwork(t *testing.T) {
	sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
		release := d.hold("add")
		j := d.submit(fixtures.EasyTierForm())
		if j.Step.Peek() != Adding || d.Joining.Peek() != j {
			t.Errorf("step %v, joining %v", j.Step.Peek(), d.Joining.Peek())
		}
		j.Submit() // does nothing
		release()
		d.wantJoined(j, "workshop")
		d.wantCalls("add workshop")
		want := fixtures.WorkshopSettings()
		want.EasyTier.Secret = "correct-horse"
		if !reflect.DeepEqual(d.daemon.settings["workshop"], want) {
			t.Error("something else was sent")
		}
	})
}

func TestFormWithAMistakeIsNotSent(t *testing.T) {
	sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
		j := d.submit(fixtures.TailscaleForm("home"))
		f := j.Form.Peek()
		if m := f.Mistake(model.Field{Kind: model.NameField}); m.Kind != model.Taken || j.Step.Peek() != FillIn || d.Joining.Peek() != nil {
			t.Errorf("mistake %+v, step %v", m, j.Step.Peek())
		}
		d.wantCalls()
	})
}

// Everything is still there, so the user only has to change what is wrong.
func TestFormThatTheDaemonRefuses(t *testing.T) {
	sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
		d.fail("add", &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.InvalidConfig,
			Params: map[string]string{problem.ParamField: "networks[1].easytier.ipv4", problem.ParamReason: problem.ReasonInvalid}}}})
		j := d.submit(fixtures.EasyTierForm())
		d.wantForm(j, fixtures.EasyTierForm())
		address := model.Field{Kind: model.AddressField}
		if f := j.Form.Peek(); f.Mistake(address).Kind != model.UsedByPolynet {
			t.Errorf("mistake %+v", f.Mistake(address))
		}
		d.fail("add", nil)
		j.Form.Update(func(f *model.Form) { f.Set(address, "10.201.0.5/24") })
		j.Submit()
		d.advance(0)
		d.wantJoined(j, "workshop")
	})
}

func TestNothingIsLeftAfterCancelling(t *testing.T) {
	for name, meanwhile := range map[string]func(d *desk){
		"on the page": func(d *desk) { d.link("friends", fixtures.LoginPage) },
		"before it":   func(*desk) {},
		"offline":     func(d *desk) { d.pc.change(func() { d.pc.status.Offline = true }); d.advance(0) },
	} {
		t.Run(name, func(t *testing.T) {
			sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
				j := d.submit(fixtures.TailscaleForm("friends"))
				meanwhile(d)
				release := d.hold("remove")
				j.Cancel()
				d.advance(0)
				if j.Step.Peek() != Cancelling || d.Sheet.Peek().Kind != JoinSheet {
					t.Errorf("step %v, sheet %+v", j.Step.Peek(), d.Sheet.Peek())
				}
				j.Cancel() // does nothing
				release()
				d.wantCancelled(j)
				d.wantCalls("add friends", "login friends", "remove friends")
				if d.Failure.Peek() != nil {
					t.Errorf("failure %v", d.Failure.Peek())
				}
			})
		})
	}
}

// The daemon is still adding the network, so there is nothing to remove yet.
func TestCancelEarly(t *testing.T) {
	for _, f := range []model.Form{fixtures.TailscaleForm("workshop"), fixtures.EasyTierForm()} {
		sitDown(t, nil, func(d *desk) {
			release := d.hold("add")
			j := d.submit(f)
			j.Cancel()
			d.advance(time.Minute)
			d.wantCalls("add workshop")
			release()
			d.wantCancelled(j)
			d.wantCalls("add workshop", "remove workshop")
			if j.Login != nil {
				t.Error("the page to log in was there for a moment")
			}
		})
	}
}

func TestCancelANetworkThatTheDaemonRefuses(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		d.fail("add", errors.New("no"))
		release := d.hold("add")
		j := d.submit(fixtures.EasyTierForm())
		j.Cancel()
		release()
		d.wantCancelled(j)
		d.wantCalls("add workshop")
	})
}

// The tailnet has this computer now, so the network stays.
func TestCancelAtTheMomentOfTheLogin(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		j := d.submit(fixtures.TailscaleForm("friends"))
		d.link("friends", fixtures.LoginPage)
		// The app does not know yet that the user is done.
		d.pc.mu.Lock()
		d.pc.status.Networks = slices.Clone(d.pc.status.Networks)
		d.pc.status.Networks[0].State = model.Connected
		d.pc.mu.Unlock()
		j.Cancel()
		d.advance(0)
		d.wantJoined(j, "friends")
		d.wantCalls("add friends", "login friends")
	})
}

// It has just worked. Then the daemon goes away, so nobody can ask it.
func TestCancelAfterTheLogin(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		j := d.submit(fixtures.TailscaleForm("friends"))
		d.network("friends", func(n *model.Network) { n.State = model.Connected })
		d.pc.stop()
		j.Cancel()
		d.advance(successMoment)
		d.wantJoined(j, "friends")
		d.wantCalls("add friends", "login friends")
	})
}

// Before the form is sent and after the end there is nothing to cancel.
func TestCancelNothing(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		j := d.NewJoining(fixtures.EasyTierForm())
		if j.Cancel(); j.Step.Peek() != FillIn {
			t.Errorf("step %v", j.Step.Peek())
		}
		j = d.submit(fixtures.EasyTierForm())
		j.Cancel()
		d.wantJoined(j, "workshop")
	})
}

// A network that the app does not know yet has no page.
func TestTheAppHearsLaterOfTheNetwork(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		d.daemon.quiet = true
		j := d.submit(fixtures.EasyTierForm())
		d.advance(time.Minute)
		if j.Step.Peek() != Adding || d.Page.Peek() != (Page{}) {
			t.Errorf("step %v, page %+v", j.Step.Peek(), d.Page.Peek())
		}
		d.wantForgotten(j) // the daemon has the password
		// And then of something else, before the first news have led to anything.
		for _, n := range []model.Network{fixtures.Workshop(), fixtures.Home()} {
			c := d.Connection.Peek()
			c.Status.Networks = append(slices.Clone(c.Status.Networks), n)
			d.Connection.Set(c)
		}
		d.advance(0)
		d.wantJoined(j, "workshop")
	})
}

func TestNetworkThatCannotBeRemoved(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		d.fail("remove", &model.DaemonError{Text: "disk full"})
		j := d.submit(fixtures.TailscaleForm("friends"))
		j.Cancel()
		d.advance(0)
		d.wantCancelled(j)
		if err := d.Failure.Peek(); err == nil || err.Text != "disk full" {
			t.Errorf("failure %v", err)
		}
	})
}

// The panel can open another sheet. Joining goes on, but does not close it.
func TestSomethingElseIsOpened(t *testing.T) {
	sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
		j := d.submit(fixtures.TailscaleForm("friends"))
		login := Sheet{Kind: LoginSheet, Network: "home"}
		d.Sheet.Set(login)
		d.network("friends", func(n *model.Network) { n.State = model.Connected })
		d.advance(successMoment)
		d.wantOver(j)
		if d.Sheet.Peek() != login || d.Page.Peek() != (Page{}) {
			t.Errorf("sheet %+v, page %+v", d.Sheet.Peek(), d.Page.Peek())
		}
	})
}

// It is there as long as the user has not left it, whether the window is open or
// not.
func TestFormIsForgottenWhenTheUserLeavesIt(t *testing.T) {
	for name, next := range map[string]Sheet{"closed": {}, "something else": {Kind: LoginSheet, Network: "home"}} {
		for _, late := range []bool{false, true} { // whether the daemon refuses it only then
			t.Run(fmt.Sprint(name, late), func(t *testing.T) {
				sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
					d.fail("add", errors.New("no"))
					release := d.hold("add")
					j := d.submit(fixtures.EasyTierForm())
					if !late {
						release()
						d.wantForm(j, fixtures.EasyTierForm())
						d.advance(time.Hour)
						d.wantForm(j, fixtures.EasyTierForm())
					}
					d.Sheet.Set(next)
					if late {
						release()
					}
					if d.Joining.Peek() != nil || d.Sheet.Peek() != next {
						t.Errorf("joining %v, sheet %+v", d.Joining.Peek(), d.Sheet.Peek())
					}
					d.wantForgotten(j)
				})
			})
		}
	}
}

// A form that was not sent is only in its sheet.
func TestLeave(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		j := d.NewJoining(fixtures.EasyTierForm())
		j.Leave()
		d.wantForgotten(j)

		// The window can be closed meanwhile.
		release := d.hold("add")
		j = d.submit(fixtures.EasyTierForm())
		j.Leave()
		if f := j.Form.Peek(); f.Value(secretField) == "" {
			t.Error("the password is gone before the daemon has it")
		}
		release()
	})
}

// Whatever prints what the app is doing, the password is not in it.
func TestNothingPrintsThePassword(t *testing.T) {
	sitDown(t, nil, func(d *desk) {
		defer d.hold("add")()
		j := d.submit(fixtures.EasyTierForm())
		e := &SettingsEditor{Form: j.Form}
		for _, v := range []any{j, *j, d.App, j.Form, j.Form.Peek(), e} {
			for _, verb := range []string{"%v", "%+v", "%#v"} {
				if strings.Contains(fmt.Sprintf(verb, v), "correct-horse") {
					t.Errorf("it is in %s of a %T", verb, v)
				}
			}
		}
	})
}
