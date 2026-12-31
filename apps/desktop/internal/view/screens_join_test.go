package view

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// longName is as long as a name can be.
const longName = "the-computers-of-everybody-in-the-workshop-on-the-third-floor-a"

// withForm opens the sheet to join a network with this form.
func withForm(f model.Form) func(v *testView) {
	return func(v *testView) {
		v.Joining.Set(v.NewJoining(f))
		v.Sheet.Set(state.Sheet{Kind: state.JoinSheet, Join: f.Kind()})
	}
}

// withLogin opens it where the user logs in to the tailnet that they join.
func withLogin(network string, p state.LoginPhase) func(v *testView) {
	return func(v *testView) {
		withForm(fixtures.TailscaleForm(network))(v)
		j := v.Joining.Peek()
		j.Login = &state.Login{Network: network, Phase: ui.NewSignal(p)}
		j.Step.Set(state.LoggingIn)
	}
}

// settingsDaemon has these settings for every network.
type settingsDaemon struct {
	*fixtures.Daemon
	settings model.Settings
}

func (d settingsDaemon) Settings(context.Context, string) (model.Settings, string, error) {
	return d.settings, "my-pc", d.Err
}

func withSettings(network string, s model.Settings) func(v *testView) {
	return func(v *testView) {
		v.Daemon = settingsDaemon{v.daemon, s}
		onPage(network)(v)
		v.Sheet.Set(state.Sheet{Kind: state.SettingsSheet, Network: network})
	}
}

func checked(f model.Form, networks ...string) model.Form {
	f.Check(append([]string{"home", "corp", "lab"}, networks...))
	return f
}

func refused(f model.Form, err *model.DaemonError) model.Form {
	f.Refuse(err, nil)
	return f
}

// withNodes has more nodes, and an address without the length of its prefix.
func withNodes(f model.Form, nodes ...string) model.Form {
	for _, node := range nodes {
		f.Set(f.AddNode(), node)
	}
	f.Set(one(model.AddressField), "10.200.0.5")
	return f
}

func init() {
	three, none := fixtures.Status(), fixtures.NoNetworks()
	form := func(name string, f model.Form) screen { return window(name, three, withForm(f)) }
	login := func(name string, p state.LoginPhase) screen {
		return window(name, with(fixtures.NeedsLogin(fixtures.Friends())), withLogin("friends", p))
	}
	// A spinner turns.
	waiting := func(name string, step state.LoginStep) screen {
		return login(name, state.LoginPhase{Step: step}).moving()
	}
	failed := &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{
		Code: problem.LoginFailed, Params: map[string]string{problem.ParamNetwork: "friends", problem.ParamDetail: "auth path not found"},
	}}}
	choose := window("7.7-choose-kind", none, nil)
	choose.after = func(tt *ui.Tester) { must(tt.Click(text.JoinNetwork())) }
	workshop := with(fixtures.Workshop())
	twelve := fixtures.WorkshopSettings()
	twelve.EasyTier.Nodes = nil
	for i := range 12 {
		twelve.EasyTier.Nodes = append(twelve.EasyTier.Nodes, fmt.Sprintf("tcp://node-%d.example.com:11010", i+1))
	}
	malformed := window("6.3-node-malformed", workshop, withSettings("workshop", fixtures.WorkshopSettings()))
	malformed.after = func(tt *ui.Tester) {
		tt.Key(0, ui.KeyTab) // the password
		tt.Key(0, ui.KeyTab)
		tt.Type("node.example.com")
		tt.Key(0, ui.KeyEnter)
	}

	screens = append(screens,
		form("5.1-join-tailscale", fixtures.TailscaleForm("friends")),
		form("5.2-join-easytier", fixtures.EasyTierForm()),
		form("5.3-name-taken", checked(fixtures.TailscaleForm("corp"))),
		form("5.3a-long-name-taken", checked(fixtures.TailscaleForm(longName), longName)),
		form("5.3b-everything-missing", checked(model.NewForm(model.EasyTier))),
		form("5.3c-several-nodes", checked(withNodes(fixtures.EasyTierForm(), "udp://203.0.113.9:11010", "node.example.com"))),
		form("5.3d-refused", refused(fixtures.TailscaleForm("friends"), &model.DaemonError{Kind: model.Unreachable})),
		window("5.3e-adding", three, func(v *testView) {
			withForm(fixtures.EasyTierForm())(v)
			v.Joining.Peek().Step.Set(state.Adding)
		}).moving(),
		login("5.4-login", state.LoginPhase{Step: state.LoginOpened, Link: fixtures.LoginPage}),
		window("5.4a-login-long-name", three, withLogin(longName, state.LoginPhase{Step: state.LoginConnecting})).moving(),
		waiting("5.4b-preparing", state.LoginPreparing),
		waiting("5.4c-slow", state.LoginSlow),
		waiting("5.4d-offline", state.LoginOffline),
		login("5.4e-replaced", state.LoginPhase{Step: state.LoginReplaced, Link: fixtures.LoginPage}),
		login("5.4f-not-opened", state.LoginPhase{Step: state.LoginNotOpened, Link: fixtures.LoginPage}),
		waiting("5.4g-interrupted", state.LoginInterrupted),
		login("5.4h-failed", state.LoginPhase{Step: state.LoginFailed, Err: failed}),
		login("5.4i-unsafe-link", state.LoginPhase{Step: state.LoginUnsafeLink, Link: "http://hs.example.com/register/1a2b3c4d"}),
		waiting("5.4j-connecting", state.LoginConnecting),
		window("5.4k-connected", fixtures.Status(fixtures.Home(), fixtures.Corp(), fixtures.Friends()), withLogin("friends", state.LoginPhase{Step: state.LoginConnected})),
		window("5.4l-connected-first", fixtures.Status(fixtures.Friends()), withLogin("friends", state.LoginPhase{Step: state.LoginConnected})),
		window("6.1-settings-tailscale", three, withSettings("home", model.Settings{Tailscale: &model.TailscaleSettings{HostName: "my-pc", AcceptRoutes: true}})),
		window("6.1b-long-name", with(model.Network{Name: longName, Kind: model.Tailscale, State: model.Connected}),
			withSettings(longName, model.Settings{Tailscale: &model.TailscaleSettings{ControlURL: "https://hs.example.com", AcceptRoutes: true}})),
		window("6.2-settings-easytier", workshop, withSettings("workshop", fixtures.WorkshopSettings())),
		window("6.2b-many-nodes", workshop, withSettings("workshop", twelve)),
		malformed,
		window("6.4-settings-not-read", workshop, func(v *testView) {
			v.daemon.Err = &model.DaemonError{Kind: model.Unreachable}
			withSettings("workshop", fixtures.WorkshopSettings())(v)
		}),
		choose,
	)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
