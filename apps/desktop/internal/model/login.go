package model

import (
	"net/url"
	"strings"

	"github.com/liangbai2333/polynet/internal/problem"
)

type LoginNewsKind int

const (
	NoLoginNews     LoginNewsKind = iota
	LoginNeeded                   // the daemon has to be asked for a login
	LoginLink                     // the user has to log in on the page at Link
	LoginDone                     // and the network is connecting
	LoginApproval                 // it is done, but the tailnet's admin has to approve this computer first
	LoginConnected                // the network is
	LoginImpossible               // because of Err
)

// LoginNews is what a status means for somebody who logs in to a network.
type LoginNews struct {
	Kind LoginNewsKind
	Link string
	Err  *DaemonError
}

// LoginNews says what the status means for a login to this network. Asked says
// whether the daemon was asked for one: if not, a link or a failure is that of an
// earlier login.
func (s Status) LoginNews(network string, asked bool) LoginNews {
	refused := func(ps ...Problem) LoginNews {
		return LoginNews{Kind: LoginImpossible, Err: &DaemonError{Kind: Refused, Problems: ps}}
	}
	about := map[string]string{problem.ParamNetwork: network}
	n, ok := s.Network(network)
	if !ok { // removed, perhaps by the command line
		return refused(Problem{Code: problem.NetworkNotFound, Params: about})
	}
	switch n.Condition() {
	case IsConnected:
		return LoginNews{Kind: LoginConnected}
	case NeedsApproval:
		return LoginNews{Kind: LoginApproval}
	case IsPaused:
		return refused(Problem{Code: problem.NetworkPaused, Params: about})
	case HasFailed:
		return refused(n.Problems...)
	}
	if asked {
		// Not LoginExpired: that is why the user logs in, and it stays until the
		// network is connected.
		for _, p := range n.Problems {
			if p.Code == problem.LoginFailed {
				return refused(p)
			}
		}
		if n.LoginURL != "" {
			return LoginNews{Kind: LoginLink, Link: n.LoginURL}
		}
	}
	switch {
	case n.State == Connecting:
		return LoginNews{Kind: LoginDone}
	case asked:
		return LoginNews{}
	}
	return LoginNews{Kind: LoginNeeded}
}

// MayOpen says whether to open a link that came from a control server. Links of
// other kinds could start any program on this computer. Http is only fine if the
// user chose a control server without https.
func MayOpen(link, controlURL string) bool {
	u, err := url.Parse(link)
	// No link has these as they are, and in the command line of a browser they
	// could end it.
	if err != nil || u.Hostname() == "" || strings.ContainsAny(link, " \"\\") {
		return false
	}
	server, err := url.Parse(controlURL)
	return u.Scheme == "https" || u.Scheme == "http" && err == nil && server.Scheme == "http"
}
