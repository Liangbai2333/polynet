package model

import "github.com/liangbai2333/polynet/internal/problem"

// ContentKind is what the page of a network shows under its name.
type ContentKind int

const (
	// ContentDetails: this computer in the network, the traffic, the devices and
	// the LANs.
	ContentDetails ContentKind = iota
	ContentPaused
	ContentConnecting
	// ContentOffline: this computer has no network connection, so none of the
	// networks has one.
	ContentOffline
	// ContentNeedsLogin: the user never logged in, or logged out.
	ContentNeedsLogin
	// ContentLoginExpired: the login stopped working without the user logging out.
	ContentLoginExpired
	ContentLoginFailed // with Detail
	ContentNeedsApproval
	ContentCannotConnect // perhaps because of FakeIP
	ContentStartFailed   // with Detail
)

// Content is what the page of a network shows. Two can be compared with ==.
type Content struct {
	Kind ContentKind
	// ServersLost: the network was connected and lost its servers. Its devices are
	// still there, and those with a direct path may work.
	ServersLost bool
	// FakeIP is why it cannot connect, if it is because of a proxy.
	FakeIP FakeIP
	// Detail is what exactly went wrong, in English. It may be empty.
	Detail string
}

// FakeIP is the address that a proxy made up for a server that the network
// needs.
type FakeIP struct{ Host, Address string }

// Content says what to show for a network as Reconnecting returns it.
func (n Network) Content(offline bool) Content {
	switch n.Condition() {
	case IsConnected:
		return Content{Kind: ContentDetails}
	case IsPaused:
		return Content{Kind: ContentPaused}
	case IsConnecting:
		if offline {
			return Content{Kind: ContentOffline}
		}
		return Content{Kind: ContentConnecting}
	case NeedsApproval:
		return Content{Kind: ContentNeedsApproval}
	case NeedsUserLogin:
		switch {
		// The second attempt after the login expired: the refusal says more.
		case n.has(problem.LoginFailed):
			return Content{Kind: ContentLoginFailed, Detail: n.param(problem.LoginFailed, problem.ParamDetail)}
		case n.LoginExpired():
			return Content{Kind: ContentLoginExpired}
		}
		return Content{Kind: ContentNeedsLogin}
	case CannotConnect:
		c := Content{Kind: ContentCannotConnect, FakeIP: FakeIP{
			Host: n.param(problem.FakeIP, problem.ParamHost), Address: n.param(problem.FakeIP, problem.ParamAddress),
		}}
		if n.State == Connected {
			c.Kind, c.ServersLost = ContentDetails, true
		}
		return c
	}
	return Content{Kind: ContentStartFailed, Detail: n.param(problem.NetworkStartFailed, problem.ParamDetail)}
}

// param is a parameter of the first problem with this code. Empty if there is
// none.
func (n Network) param(code problem.Code, name string) string {
	for _, p := range n.Problems {
		if p.Code == code {
			return p.Params[name]
		}
	}
	return ""
}
