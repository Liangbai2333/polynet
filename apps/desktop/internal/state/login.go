package state

import (
	"context"
	"reflect"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

type LoginStep int

const (
	LoginPreparing LoginStep = iota // there is no page yet; it usually takes a second or two
	LoginSlow                       // the control server has not answered for a while
	LoginOffline                    // this computer is
	LoginOpened                     // the user has to log in on the page at Link
	// LoginReplaced: Link takes the place of a page that was opened and is of no
	// use any more. The browser does not open again by itself for it: the user may
	// be away, and would come back to many of them.
	LoginReplaced
	LoginNotOpened // the browser could not be opened for Link
	LoginConnecting
	LoginConnected
	LoginUnsafeLink  // the control server sent Link, which is not opened
	LoginFailed      // because of Err
	LoginInterrupted // the daemon went away; this goes on when it is back
)

// LoginPhase is how far a login is.
type LoginPhase struct {
	Step LoginStep
	Link string
	Err  *model.DaemonError
	// controlURL is that of the control server that sent the link.
	controlURL string
}

// HasPage says whether the user can log in on a page.
func (p LoginPhase) HasPage() bool {
	return p.Step == LoginOpened || p.Step == LoginReplaced || p.Step == LoginNotOpened
}

const (
	// linkPatience is how long the control server may take to send a link until
	// the user hears that it does not answer.
	linkPatience = 15 * time.Second
	// connectionPatience is how long the network may take to connect until its
	// page takes over, which says why it does not.
	connectionPatience = 10 * time.Second
	// successMoment is for the user to see that it worked.
	successMoment = 1100 * time.Millisecond
	// retryPause is how long to wait until the daemon is asked again after it did
	// not answer.
	retryPause = time.Second
)

// Login logs in to a tailnet (PolynetModel/Login.swift). It asks the daemon for a
// login, opens the page that it gives in the browser, and waits until the user is
// done there. The daemon forgets a login when it stops, so after a restart this
// asks again.
type Login struct {
	Network string
	Phase   *ui.Signal[LoginPhase]

	app *App
	// controlURL is what the user entered as the control server. Nil if only the
	// daemon knows.
	controlURL *string

	// The rest is for the main thread.

	// again ends what is going on, to begin once more.
	again context.CancelFunc
	// patience ends the phase if it takes too long.
	patience *time.Timer
	// done: the network needs nothing more from the user.
	done bool
}

func newLogin(a *App, network string, controlURL *string) *Login {
	return &Login{Network: network, Phase: ui.NewSignalFunc(LoginPhase{}, func(a, b LoginPhase) bool { return reflect.DeepEqual(a, b) }), app: a, controlURL: controlURL}
}

// LogIn logs in to a network that is there already, and then shows its page. It
// goes on until the context ends.
func (a *App) LogIn(ctx context.Context, network string) *Login {
	l := newLogin(a, network, nil)
	sheet := Sheet{Kind: LoginSheet, Network: network}
	a.Go(func() {
		if !l.run(ctx) {
			return
		}
		a.Post(func() {
			if a.Sheet.Peek() == sheet {
				a.Page.Set(Page{Kind: NetworkPage, Network: network})
				a.Sheet.Set(Sheet{})
			}
		})
	})
	return l
}

// run returns true once the network needs nothing more from the user, or false
// after the context has ended. True does not mean that the network is connected:
// the tailnet's admin may have to approve this computer first.
func (l *Login) run(ctx context.Context) (done bool) {
	for !done && ctx.Err() == nil {
		attempt, end := context.WithCancel(ctx)
		l.app.Post(func() { l.again = end })
		l.follow(attempt)
		end()
		l.app.Post(func() { done = l.done })
	}
	l.app.Post(l.waitNoLonger)
	return done
}

// Retry asks for another login, after one failed or takes too long.
func (l *Login) Retry() {
	if l.again != nil {
		l.again()
	}
}

// Reopen opens the page once more.
func (l *Login) Reopen() {
	p := l.Phase.Peek()
	l.app.Go(func() {
		opened := l.app.openLink(p.Link, p.controlURL)
		l.app.Post(func() {
			if now := l.Phase.Peek(); now.HasPage() && now.Link == p.Link {
				l.Phase.Set(opened)
			}
		})
	})
}

// openLink shows a page that a control server sent in the browser. Nobody else
// passes such a page to OpenPage, which would also open a file or a program.
func (a *App) openLink(link, controlURL string) LoginPhase {
	p := LoginPhase{Step: LoginOpened, Link: link, controlURL: controlURL}
	if !model.MayOpen(link, controlURL) {
		p.Step = LoginUnsafeLink
	} else if a.OpenPage(link) != nil {
		p.Step = LoginNotOpened
	}
	return p
}

// follow asks for a login and follows it, until the user is logged in or the
// context ends.
func (l *Login) follow(ctx context.Context) {
	l.enter(LoginPhase{})
	var asked time.Time // when the daemon started that was asked for a login
	var page LoginPhase // of the last link
	for ctx.Err() == nil {
		var err error
		for status, broken := range l.app.Daemon.WatchStatus(ctx) {
			if broken != nil {
				err = broken
				break
			}
			news := status.LoginNews(l.Network, status.StartedAt.Equal(asked))
			if news.Kind == model.LoginNeeded {
				asked = status.StartedAt
				if err = l.app.Daemon.Login(ctx, l.Network); err != nil && model.AsDaemonError(err).Kind == model.Unreachable {
					asked = time.Time{}
				}
				// There may still be a status from before, with the link or the failure of
				// an earlier login. Who watches again begins with the present.
				break
			}
			switch news.Kind {
			case model.LoginLink:
				if news.Link != page.Link {
					page = l.page(ctx, news.Link, page.Link == "")
				} else if l.phase().Step != LoginInterrupted {
					continue
				}
				l.enter(page)
			case model.LoginDone:
				// Without a link, the daemon is only trying the login that it had.
				if page.Link != "" || asked.IsZero() {
					l.enter(LoginPhase{Step: LoginConnecting})
				}
			case model.LoginApproval:
				l.app.Post(func() { l.done = true })
				return
			case model.LoginConnected:
				l.app.Post(func() { l.done = true })
				l.enter(LoginPhase{Step: LoginConnected})
				pause(ctx, successMoment)
				return
			case model.LoginImpossible:
				l.enter(LoginPhase{Step: LoginFailed, Err: news.Err})
			case model.NoLoginNews:
				l.waitForLink(status.Offline)
			}
		}
		if err != nil && ctx.Err() == nil {
			p := LoginPhase{Step: LoginFailed, Err: model.AsDaemonError(err)}
			if p.Err.Kind == model.Unreachable {
				p = LoginPhase{Step: LoginInterrupted}
			}
			l.enter(p)
			pause(ctx, retryPause)
		}
	}
}

// page opens the first link. Another one replaces it.
func (l *Login) page(ctx context.Context, link string, first bool) LoginPhase {
	controlURL := ""
	if l.controlURL != nil {
		controlURL = *l.controlURL
	} else if !model.MayOpen(link, "") {
		if s, _, err := l.app.Daemon.Settings(ctx, l.Network); err == nil && s.Tailscale != nil {
			controlURL = s.Tailscale.ControlURL
		}
	}
	if !first && model.MayOpen(link, controlURL) {
		return LoginPhase{Step: LoginReplaced, Link: link, controlURL: controlURL}
	}
	return l.app.openLink(link, controlURL)
}

// waitForLink: there is no link, or not any more. One that the user has got stays:
// the daemon takes it back as soon as the user is done with it.
func (l *Login) waitForLink(offline bool) {
	switch p := l.phase(); {
	case p.HasPage() || p.Step == LoginUnsafeLink || p.Step == LoginFailed:
	case offline:
		l.enter(LoginPhase{Step: LoginOffline})
	case p.Step != LoginSlow:
		l.enter(LoginPhase{})
	}
}

func (l *Login) phase() (p LoginPhase) {
	l.app.Post(func() { p = l.Phase.Peek() })
	return p
}

// enter shows the phase. If it is another one than before, the user waits for its
// end from now on.
func (l *Login) enter(p LoginPhase) {
	l.app.Post(func() {
		if p == l.Phase.Peek() && l.patience != nil {
			return
		}
		l.waitNoLonger()
		l.Phase.Set(p)
		switch p.Step {
		case LoginPreparing:
			l.wait(linkPatience, func() { l.Phase.Set(LoginPhase{Step: LoginSlow}) })
		case LoginConnecting:
			l.wait(connectionPatience, func() {
				l.done = true
				l.again()
			})
		}
	})
}

func (l *Login) wait(d time.Duration, then func()) {
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		l.app.Post(func() {
			if l.patience == t { // the phase may have changed just now
				then()
			}
		})
	})
	l.patience = t
}

func (l *Login) waitNoLonger() {
	if l.patience != nil {
		l.patience.Stop()
		l.patience = nil
	}
}

// pause returns after this time, or when the context ends.
func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
