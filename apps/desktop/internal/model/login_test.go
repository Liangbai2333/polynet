package model_test

import (
	"reflect"
	"testing"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

func TestLoginNews(t *testing.T) {
	friends := func(change func(n *Network)) Network {
		n := fixtures.NeedsLogin(fixtures.Friends())
		change(&n)
		return n
	}
	about := map[string]string{problem.ParamNetwork: "friends"}
	failed := Problem{Code: problem.LoginFailed, Params: map[string]string{problem.ParamNetwork: "friends", problem.ParamDetail: "not today"}}
	impossible := func(p Problem) LoginNews {
		return LoginNews{Kind: LoginImpossible, Err: &DaemonError{Kind: Refused, Problems: []Problem{p}}}
	}
	needed := LoginNews{Kind: LoginNeeded}
	for _, test := range []struct {
		name          string
		network       Network
		asked, before LoginNews // before the daemon was asked for a login
	}{
		{"nothing yet", friends(func(*Network) {}), LoginNews{}, needed},
		{"a page", friends(func(n *Network) { n.LoginURL = fixtures.LoginPage }), LoginNews{Kind: LoginLink, Link: fixtures.LoginPage}, needed},
		// That is why the user logs in, and not how it ends.
		{"expired", fixtures.LoginExpired(fixtures.Friends()), LoginNews{}, needed},
		{"failed", friends(func(n *Network) {
			n.Problems = []Problem{{Code: problem.LoginExpired}, failed}
			n.LoginURL = fixtures.LoginPage
		}),
			impossible(failed), needed},
		{"logged in", friends(func(n *Network) { n.State = Connecting }), LoginNews{Kind: LoginDone}, LoginNews{Kind: LoginDone}},
		{"cannot connect", fixtures.CannotConnect(fixtures.Friends()), LoginNews{Kind: LoginDone}, LoginNews{Kind: LoginDone}},
		{"needs approval", fixtures.NeedsApproval(fixtures.Friends()), LoginNews{Kind: LoginApproval}, LoginNews{Kind: LoginApproval}},
		{"connected", fixtures.Friends(), LoginNews{Kind: LoginConnected}, LoginNews{Kind: LoginConnected}},
		{"starting", friends(func(n *Network) { n.State = Starting }), LoginNews{}, needed},
		{"paused", fixtures.Paused(fixtures.Friends()), impossible(Problem{Code: problem.NetworkPaused, Params: about}), impossible(Problem{Code: problem.NetworkPaused, Params: about})},
		{"another one", fixtures.Home(), impossible(Problem{Code: problem.NetworkNotFound, Params: about}), impossible(Problem{Code: problem.NetworkNotFound, Params: about})},
	} {
		s := fixtures.Status(test.network)
		if got := s.LoginNews("friends", true); !reflect.DeepEqual(got, test.asked) {
			t.Errorf("%s: %+v, want %+v", test.name, got, test.asked)
		}
		if got := s.LoginNews("friends", false); !reflect.DeepEqual(got, test.before) {
			t.Errorf("%s, not asked: %+v, want %+v", test.name, got, test.before)
		}
	}
}

func TestMayOpen(t *testing.T) {
	for _, test := range []struct {
		link, controlURL string
		want             bool
	}{
		{"https://login.tailscale.com/a/1a2b3c4d", "", true},
		{"HTTPS://hs.example.com/a", "http://hs.example.com", true},
		{"https://hs.example.com/register?key=a%20b&x=1#top", "", true},
		{"http://hs.example.com/a", "http://hs.example.com:8080", true},
		{"http://hs.example.com/a", "HTTP://hs.lan", true},
		{"http://hs.example.com/a", "", false},
		{"http://hs.example.com/a", "https://hs.example.com", false},
		{"file:///C:/Windows/System32/calc.exe", "http://hs.example.com", false},
		{`C:\Windows\System32\calc.exe`, "", false},
		{`\\hs.example.com\share\x.exe`, "", false},
		{"calc", "", false}, {"", "", false},
		{"javascript:alert(1)", "", false},
		{"ssh://hs.example.com", "", false},
		{"ms-settings:network", "", false},
		{"https:", "", false}, {"https:///a", "", false}, {"https://:443/a", "", false},
		{"https://hs.example.com/\n", "", false},
		{`https://hs.example.com/" --load-extension="C:\x`, "", false},
	} {
		if got := MayOpen(test.link, test.controlURL); got != test.want {
			t.Errorf("%q with the server %q: %v", test.link, test.controlURL, got)
		}
	}
}
