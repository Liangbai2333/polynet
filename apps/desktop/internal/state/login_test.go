package state

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

const (
	page    = fixtures.LoginPage
	newPage = "https://login.tailscale.com/a/5e6f7a8b"
)

var rejected = model.Problem{Code: problem.LoginFailed, Params: map[string]string{problem.ParamNetwork: "friends", problem.ParamDetail: "not today"}}

func refusal(p model.Problem) *model.DaemonError {
	return &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{p}}
}

// logIn begins a login to the tailnet friends, which has asked for one.
func logIn(t *testing.T, friends model.Network, test func(d *desk, l *Login)) {
	t.Helper()
	sitDown(t, []model.Network{fixtures.Home(), friends}, func(d *desk) {
		ctx, cancel := context.WithCancel(d.t.Context())
		defer cancel()
		d.Sheet.Set(Sheet{Kind: LoginSheet, Network: "friends"})
		l := d.LogIn(ctx, "friends")
		d.advance(0)
		test(d, l)
	})
}

func needsLogin() model.Network { return fixtures.NeedsLogin(fixtures.Friends()) }

func (d *desk) wantPhase(l *Login, step LoginStep, link string) {
	d.t.Helper()
	if p := l.Phase.Peek(); p.Step != step || p.Link != link {
		d.t.Errorf("phase %+v, want %v with the link %q", p, step, link)
	}
}

func (d *desk) wantPages(want ...string) {
	d.t.Helper()
	if !slices.Equal(d.daemon.opened, want) {
		d.t.Errorf("opened %q, want %q", d.daemon.opened, want)
	}
}

func TestLogIn(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.wantPhase(l, LoginPreparing, "")
		d.link("friends", page)
		d.wantPhase(l, LoginOpened, page)
		// Other news change nothing.
		d.network("home", func(n *model.Network) { n.Inbound = true })
		d.advance(time.Hour)
		d.wantPhase(l, LoginOpened, page)
		// The link goes as soon as the user is done with it, before anything else
		// happens.
		d.link("friends", "")
		d.wantPhase(l, LoginOpened, page)
		d.network("friends", func(n *model.Network) { n.State = model.Connecting })
		d.wantPhase(l, LoginConnecting, "")
		d.network("friends", func(n *model.Network) { n.State = model.Connected })
		d.wantPhase(l, LoginConnected, "")
		d.advance(successMoment - time.Millisecond)
		if d.Sheet.Peek().Kind != LoginSheet {
			t.Error("the user has not seen that it worked")
		}
		d.advance(time.Millisecond)
		if want := (Page{Kind: NetworkPage, Network: "friends"}); d.Page.Peek() != want || d.Sheet.Peek() != (Sheet{}) {
			t.Errorf("page %+v, sheet %+v", d.Page.Peek(), d.Sheet.Peek())
		}
		d.wantCalls("login friends")
		d.wantPages(page)
	})
}

// The page of the network says what to wait for.
func TestLoginThatNeedsApproval(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.link("friends", page)
		d.network("friends", func(n *model.Network) { *n = fixtures.NeedsApproval(*n) })
		if d.Sheet.Peek() != (Sheet{}) || d.Page.Peek().Network != "friends" {
			t.Errorf("page %+v, sheet %+v", d.Page.Peek(), d.Sheet.Peek())
		}
		if l.Phase.Peek().Step == LoginConnected {
			t.Error("it says that the network is connected")
		}
	})
}

// A login that has expired is why the user logs in, not how that ends, and what
// is left of an earlier login is not about this one.
func TestOnlyThisLoginCanFail(t *testing.T) {
	friends := fixtures.LoginExpired(fixtures.Friends())
	friends.Problems, friends.LoginURL = append(friends.Problems, rejected), page
	logIn(t, friends, func(d *desk, l *Login) {
		d.wantPhase(l, LoginPreparing, "")
		d.wantPages()
		d.link("friends", newPage)
		d.wantPhase(l, LoginOpened, newPage)

		d.network("friends", func(n *model.Network) { n.LoginURL, n.Problems = "", append(slices.Clone(n.Problems), rejected) })
		d.wantPhase(l, LoginFailed, "")
		if err := l.Phase.Peek().Err; !reflect.DeepEqual(err, refusal(rejected)) {
			t.Errorf("failed because of %v", err)
		}
		d.advance(time.Hour)
		d.wantPhase(l, LoginFailed, "")

		l.Retry()
		d.advance(0)
		d.wantPhase(l, LoginPreparing, "")
		d.wantCalls("login friends", "login friends")
		// The user has asked for it, so it opens by itself.
		d.link("friends", page)
		d.wantPhase(l, LoginOpened, page)
		d.wantPages(newPage, page)
	})
}

// The user may be away, and would come back to many pages.
func TestANewPageDoesNotOpenByItself(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.link("friends", page)
		d.link("friends", newPage)
		d.wantPhase(l, LoginReplaced, newPage)
		d.wantPages(page)
		l.Reopen()
		d.advance(0)
		d.wantPhase(l, LoginOpened, newPage)
		d.wantPages(page, newPage)
	})
}

func TestANewDaemonIsAskedAgain(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.link("friends", page)
		d.pc.stop()
		d.advance(10 * time.Second)
		d.wantPhase(l, LoginInterrupted, "")
		// A daemon that starts knows nothing of the logins before.
		d.pc.change(func() { d.pc.status.Networks[1].LoginURL = "" })
		d.pc.start()
		d.advance(retryPause)
		d.wantPhase(l, LoginPreparing, "")
		d.wantCalls("login friends", "login friends")
		d.link("friends", newPage)
		d.wantPhase(l, LoginReplaced, newPage)
		d.wantPages(page)
	})
}

// Only the connection to the daemon breaks. It still has the login.
func TestTheSameDaemonIsNotAskedAgain(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.link("friends", page)
		d.pc.stop()
		d.advance(0)
		d.wantPhase(l, LoginInterrupted, "")
		d.pc.change(func() { d.pc.runs = true })
		d.advance(retryPause)
		d.wantPhase(l, LoginOpened, page)
		d.wantCalls("login friends")
		d.wantPages(page)
	})
}

// The daemon stops while it is asked. The next one has not been asked then.
func TestADaemonThatStopsWhenItIsAsked(t *testing.T) {
	sitDown(t, []model.Network{needsLogin()}, func(d *desk) {
		d.fail("login", unreachable)
		l := d.LogIn(d.t.Context(), "friends")
		d.advance(0)
		d.wantPhase(l, LoginInterrupted, "")
		d.fail("login", nil)
		d.advance(retryPause)
		d.wantPhase(l, LoginPreparing, "")
		d.wantCalls("login friends", "login friends")
	})
}

func TestABrowserThatDoesNotOpen(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.daemon.noBrowser = true
		d.link("friends", page)
		d.wantPhase(l, LoginNotOpened, page)
		l.Reopen()
		d.advance(0)
		d.wantPhase(l, LoginNotOpened, page)
		d.daemon.noBrowser = false
		l.Reopen()
		d.advance(0)
		d.wantPhase(l, LoginOpened, page)
		d.network("home", func(n *model.Network) { n.Inbound = true })
		d.wantPhase(l, LoginOpened, page)
	})
}

// The browser can take a while. The user may have been logged in already in the
// page that was open.
func TestABrowserThatOpensLate(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.link("friends", page)
		release := d.hold("browser")
		l.Reopen()
		d.network("friends", func(n *model.Network) { n.LoginURL, n.State = "", model.Connecting })
		release()
		d.wantPhase(l, LoginConnecting, "")
	})
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		l.Reopen() // there is nothing to open yet
		d.advance(0)
		d.wantPhase(l, LoginPreparing, "")
		d.link("friends", page)
		release := d.hold("browser")
		l.Reopen()
		d.link("friends", newPage)
		release()
		d.wantPhase(l, LoginReplaced, newPage)
	})
}

// The daemon may still have a login that works.
func TestALoginThatIsThereAlready(t *testing.T) {
	logIn(t, fixtures.Connecting(fixtures.Friends()), func(d *desk, l *Login) {
		d.wantPhase(l, LoginConnecting, "")
		d.wantCalls()
	})
	// Or it tries the one that it had, and that does not work.
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.network("friends", func(n *model.Network) { n.State = model.Connecting })
		d.wantPhase(l, LoginPreparing, "")
		d.network("friends", func(n *model.Network) { *n = needsLogin(); n.LoginURL = page })
		d.wantPhase(l, LoginOpened, page)
	})
}

// The link comes at the last moment, when the app is just about to say that there
// is none.
func TestALinkAtTheLastMoment(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.advance(linkPatience - time.Second)
		d.pc.change(func() {
			d.pc.status.Networks = slices.Clone(d.pc.status.Networks)
			d.pc.status.Networks[1].LoginURL = page
		})
		time.Sleep(time.Second)
		d.advance(0)
		d.wantPhase(l, LoginOpened, page)
	})
}

// The panel can open another sheet while this one says that it worked.
func TestSomethingElseIsOpenedAfterTheLogin(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.network("friends", func(n *model.Network) { n.State = model.Connected })
		join := Sheet{Kind: JoinSheet, Join: model.Tailscale}
		d.Sheet.Set(join)
		d.advance(successMoment)
		if d.Sheet.Peek() != join || d.Page.Peek() != (Page{}) {
			t.Errorf("sheet %+v, page %+v", d.Sheet.Peek(), d.Page.Peek())
		}
	})
}

func TestAControlServerThatDoesNotAnswer(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.advance(linkPatience - time.Second)
		// News about something else do not begin the wait again.
		d.network("home", func(n *model.Network) { n.Inbound = true })
		d.wantPhase(l, LoginPreparing, "")
		d.advance(time.Second)
		d.wantPhase(l, LoginSlow, "")
		d.network("home", func(n *model.Network) { n.Inbound = false })
		d.wantPhase(l, LoginSlow, "")

		l.Retry()
		d.advance(linkPatience - time.Second)
		d.wantPhase(l, LoginPreparing, "")
		d.advance(time.Second)
		d.wantPhase(l, LoginSlow, "")
		// It may still answer.
		d.link("friends", page)
		d.wantPhase(l, LoginOpened, page)
	})
}

// Then it is not the control server that does not answer.
func TestAComputerThatIsOffline(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		offline := func(is bool) {
			d.pc.change(func() { d.pc.status.Offline = is })
			d.advance(0)
		}
		offline(true)
		d.wantPhase(l, LoginOffline, "")
		d.advance(2 * linkPatience)
		d.wantPhase(l, LoginOffline, "")
		offline(false)
		d.wantPhase(l, LoginPreparing, "")
		d.advance(linkPatience)
		d.wantPhase(l, LoginSlow, "")
		d.wantCalls("login friends")
	})
}

// The page of the network says why it does not connect.
func TestAConnectionThatTakesLong(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.link("friends", page)
		d.network("friends", func(n *model.Network) { n.LoginURL, n.State = "", model.Connecting })
		d.advance(connectionPatience - time.Second)
		d.wantPhase(l, LoginConnecting, "")
		d.advance(time.Second)
		if d.Sheet.Peek() != (Sheet{}) || d.Page.Peek().Network != "friends" {
			t.Errorf("page %+v, sheet %+v", d.Page.Peek(), d.Sheet.Peek())
		}
	})
}

func TestADaemonThatRefuses(t *testing.T) {
	sitDown(t, []model.Network{needsLogin()}, func(d *desk) {
		no := refusal(model.Problem{Code: problem.PermissionDenied})
		d.fail("login", no)
		l := d.LogIn(d.t.Context(), "friends")
		d.advance(time.Hour)
		if p := l.Phase.Peek(); p.Step != LoginFailed || p.Err != no {
			t.Errorf("phase %+v", p)
		}
		d.wantCalls("login friends")
		d.fail("login", nil)
		l.Retry()
		d.advance(0)
		d.wantPhase(l, LoginPreparing, "")
		d.wantCalls("login friends", "login friends")
	})
}

func TestANetworkThatIsRemovedMeanwhile(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.pc.change(func() { d.pc.status.Networks = nil })
		d.advance(0)
		if p := l.Phase.Peek(); p.Step != LoginFailed || p.Err.Problems[0].Code != problem.NetworkNotFound {
			t.Errorf("phase %+v", p)
		}
	})
}

// The network stays, and nothing happens any more when the login goes on without
// the sheet.
func TestCancelALogin(t *testing.T) {
	sitDown(t, []model.Network{needsLogin()}, func(d *desk) {
		ctx, cancel := context.WithCancel(d.t.Context())
		l := d.LogIn(ctx, "friends")
		d.advance(0)
		cancel()
		d.advance(0)
		l.Retry()
		d.link("friends", page)
		d.network("friends", func(n *model.Network) { n.State = model.Connected })
		d.advance(time.Hour)
		d.wantPhase(l, LoginPreparing, "")
		d.wantCalls("login friends")
		d.wantPages()
		if d.Page.Peek() != (Page{}) {
			t.Errorf("page %+v", d.Page.Peek())
		}
	})
}

func TestOtherLinksAreNotOpened(t *testing.T) {
	for _, link := range []string{"file:///C:/Windows/System32/calc.exe", "http://hs.example.com/a", "ssh://hs.example.com"} {
		logIn(t, needsLogin(), func(d *desk, l *Login) {
			d.daemon.settings["friends"] = model.Settings{Tailscale: &model.TailscaleSettings{}}
			d.link("friends", link)
			d.wantPhase(l, LoginUnsafeLink, link)
			l.Reopen()
			d.advance(time.Minute)
			d.wantPhase(l, LoginUnsafeLink, link)
			// Also not as the second one.
			d.link("friends", page)
			d.link("friends", link)
			d.wantPhase(l, LoginUnsafeLink, link)
			d.wantPages()
		})
	}
}

// When the user logs in to a network that is there already, only the daemon knows
// the control server.
func TestAControlServerWithoutHTTPS(t *testing.T) {
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.daemon.settings["friends"] = model.Settings{Tailscale: &model.TailscaleSettings{ControlURL: "http://hs.example.com"}}
		d.link("friends", "http://hs.example.com/a")
		d.wantPhase(l, LoginOpened, "http://hs.example.com/a")
		l.Reopen()
		d.advance(0)
		d.wantPages("http://hs.example.com/a", "http://hs.example.com/a")
	})
	logIn(t, needsLogin(), func(d *desk, l *Login) {
		d.fail("settings", errors.New("no"))
		d.link("friends", "http://hs.example.com/a")
		d.wantPhase(l, LoginUnsafeLink, "http://hs.example.com/a")
	})
}
