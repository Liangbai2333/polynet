package model

type ConnectionKind int

const (
	// NotYet: nothing is known; this lasts a moment after the app starts.
	NotYet ConnectionKind = iota
	// Answering stays for a moment when the daemon goes away, so that nothing
	// changes on the screen when it only restarts.
	Answering
	Lost // because of Err
)

// Connection is what is known about the daemon.
type Connection struct {
	Kind   ConnectionKind
	Status Status // the last one, also if it is lost
	Err    *DaemonError
}

type ShownKind int

const (
	ShowNothing  ShownKind = iota // for the moment until the first answer of the daemon
	ShowNetworks                  // as Status says they are
	ShowWelcome                   // there is no network
	ShowService
)

// ServicePage is why there are no networks to show, if it is because of the
// background service, which runs the daemon. The installer of Polynet installs
// it and brings it up to date; the app does neither.
type ServicePage int

const (
	NoServicePage ServicePage = iota
	PageNotInstalled
	PageStopped
	PageNotAllowed // with Err: this account may not use the daemon
	PageOutdated   // the daemon is too old for this app
	// PageMisconfigured: the daemon waits until its configuration file is fixed. Err
	// has the mistakes in it.
	PageMisconfigured
	PageError // with Err: something that should not happen
)

// Shown is what the window and the panel show, before any choice of the user.
type Shown struct {
	Kind    ShownKind
	Status  Status
	Service ServicePage
	Err     *DaemonError
}

// Show finds what to show. Installed says whether the service is on this
// computer, running or not.
func Show(c Connection, installed func() bool) Shown {
	switch {
	case c.Kind == NotYet:
		return Shown{}
	case c.Kind == Answering && len(c.Status.Networks) == 0:
		return Shown{Kind: ShowWelcome}
	case c.Kind == Answering:
		return Shown{Kind: ShowNetworks, Status: c.Status}
	}
	switch c.Err.Kind {
	case Unreachable:
		if !installed() {
			return Shown{Kind: ShowService, Service: PageNotInstalled}
		}
		return Shown{Kind: ShowService, Service: PageStopped}
	case NotAllowed:
		return Shown{Kind: ShowService, Service: PageNotAllowed, Err: c.Err}
	case Outdated:
		return Shown{Kind: ShowService, Service: PageOutdated}
	case Misconfigured:
		return Shown{Kind: ShowService, Service: PageMisconfigured, Err: c.Err}
	}
	return Shown{Kind: ShowService, Service: PageError, Err: c.Err}
}
