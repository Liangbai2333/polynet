package view

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// The app can do nothing about the service, but it says what helps.
func TestServicePages(t *testing.T) {
	for name, test := range map[string]struct {
		is    func(v *testView)
		title string
		texts []string
	}{
		"not installed": {notInstalled, "Background Service Not Installed", []string{"Run the Polynet installer again."}},
		"stopped":       {lost(model.Unreachable), "Background Service Not Running", []string{"It starts again by itself.", "restart your PC"}},
		"not allowed":   {lost(model.NotAllowed), "Administrator Approval Needed", []string{"not an administrator of this PC", "add it to the operators"}},
		"outdated":      {lost(model.Outdated), "Background Service Too Old", []string{"Run the Polynet installer again."}},
		"error":         {lost(model.OtherError), "Cannot Read the Network Status", []string{"something that nobody expects"}},
	} {
		v := newView(t, fixtures.Status())
		test.is(v)
		for _, tt := range []*ui.Tester{open(t, v), openPanel(t, v)} {
			tt.Advance(time.Second)
			for _, want := range append(test.texts, test.title) {
				if !tt.HasText(want) {
					t.Errorf("%s: texts %q, want %q", name, tt.Texts(), want)
				}
			}
			_, copies := tt.AccessByRole(ui.RoleButton, "Copy Error Message")
			if copies != (name == "error") || tt.HasText("Join Network…") {
				t.Errorf("%s: texts %q", name, tt.Texts())
			}
			if copies {
				click(t, tt, "Copy Error Message")
				if got := tt.Clipboard(); got != "rpc error: something that nobody expects" {
					t.Errorf("copied %q", got)
				}
			}
			// It goes on by itself when the daemon is back.
			v.answer(fixtures.Status())
			tt.Advance(time.Second)
			if !tt.HasText("3 Networks Connected") {
				t.Errorf("%s: texts when it runs %q", name, tt.Texts())
			}
			test.is(v)
		}
	}
}

// TestNotAllowed: an administrator gets the command that helps. The page goes away by
// itself when they have run it.
func TestNotAllowed(t *testing.T) {
	v := newView(t, fixtures.Status())
	for _, name := range []string{`OFFICE\alice`, "Alice Smith"} {
		notAllowed(name)(v)
		command := model.CommandToAllow(name)
		for _, tt := range []*ui.Tester{open(t, v), openPanel(t, v)} {
			tt.Advance(time.Second)
			for _, want := range []string{"Administrator Approval Needed", "in a terminal opened as administrator:", command} {
				if !tt.HasText(want) {
					t.Errorf("no %q in %q", want, tt.Texts())
				}
			}
			if tt.HasText("operators") {
				t.Errorf("both ways at once: %q", tt.Texts())
			}
			click(t, tt, "Copy Command")
			if got := tt.Clipboard(); got != command {
				t.Errorf("copied %q, want %q", got, command)
			}
			v.answer(fixtures.Status())
			tt.Advance(time.Second)
			if !tt.HasText("3 Networks Connected") {
				t.Errorf("when it is allowed: %q", tt.Texts())
			}
			notAllowed(name)(v)
		}
	}
}

// TestMisconfigured: the page has room for three mistakes, and all can be copied.
func TestMisconfigured(t *testing.T) {
	v := newView(t, fixtures.Status())
	misconfigured(5)(v)
	for _, tt := range []*ui.Tester{open(t, v), openPanel(t, v)} {
		tt.Advance(time.Second)
		texts := strings.Join(tt.Texts(), "\n")
		for want, there := range map[string]bool{
			"Configuration File Has Errors": true, "networks[0].name": true, "networks[1].easytier.ipv4": true, "networks[1].easytier.peer.": true,
			"networks[1].easytier.peers": false, "networks[2]": false, "There are 2 more errors.": true, "once the file is fixed": true,
		} {
			if strings.Contains(texts, want) != there {
				t.Errorf("%q is there: %t; texts %q", want, !there, tt.Texts())
			}
		}
		click(t, tt, "Copy Error Message")
		lines := strings.Split(tt.Clipboard(), "\n")
		if len(lines) != 5 || lines[0] != text.ProblemConfigName("networks[0].name")+" (reserved_name)" || !strings.Contains(lines[4], "networks[2]") {
			t.Errorf("copied %q", lines)
		}
		click(t, tt, "Copy File Path")
		if got := tt.Clipboard(); got != v.ConfigFile {
			t.Errorf("copied %q", got)
		}
		if icon := v.TrayIcon(); icon != (TrayIcon{Text: "Configuration File Has Errors"}) {
			t.Errorf("tray icon %+v", icon)
		}
		// One mistake less, and then none.
		misconfigured(3)(v)
		tt.Advance(time.Second)
		if texts := strings.Join(tt.Texts(), "\n"); strings.Contains(texts, "more error") {
			t.Errorf("three mistakes: %q", texts)
		}
		v.answer(fixtures.Status())
		tt.Advance(time.Second)
		if !tt.HasText("3 Networks Connected") {
			t.Errorf("when it is fixed: %q", tt.Texts())
		}
		misconfigured(5)(v)
	}
	// The path of another daemon's file is not known.
	v.ConfigFile = ""
	if _, there := open(t, v).AccessByRole(ui.RoleButton, "Copy File Path"); there {
		t.Error("there is no path to copy")
	}
}

func TestErrorTexts(t *testing.T) {
	refused := func(code problem.Code, params ...string) *model.DaemonError {
		p := model.Problem{Code: code, Params: map[string]string{}}
		for i := 0; i < len(params); i += 2 {
			p.Params[params[i]] = params[i+1]
		}
		return &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{p}}
	}
	config := func(reason string) *model.DaemonError {
		return refused(problem.InvalidConfig, "reason", reason, "field", "f", "detail", "d")
	}
	for _, test := range []struct {
		err  *model.DaemonError
		want string
	}{
		{&model.DaemonError{Kind: model.Unreachable}, text.ErrorUnreachable()},
		{&model.DaemonError{Kind: model.NotAllowed}, text.ErrorNotAllowed()},
		{&model.DaemonError{Kind: model.Outdated}, text.ErrorOutdated()},
		{&model.DaemonError{Text: "broken"}, text.ErrorUnknown("broken")},
		{&model.DaemonError{Kind: model.Refused, Text: "no"}, text.ErrorUnknown("no")},
		{refused(problem.PermissionDenied), text.ErrorNotAllowed()},
		{refused(problem.NetworkNotFound, "network", "home"), text.ProblemNetworkNotFound("home")},
		{refused(problem.NetworkExists, "network", "home"), text.ProblemNetworkExists("home")},
		{refused(problem.NetworkPaused, "network", "home"), text.ProblemNetworkPaused("home")},
		{refused(problem.NetworkNotConnected, "network", "home"), text.ProblemNetworkNotConnected("home")},
		{refused(problem.NetworkStartFailed, "network", "home", "detail", "d"), text.ProblemStartFailed{Network: "home", Detail: "d"}.String()},
		{refused(problem.LoginFailed, "network", "home"), text.ProblemLoginFailed()},
		{refused(problem.LoginNotSupported, "network", "lab"), text.ProblemLoginNotSupported("lab")},
		{refused("too_blue", "network", "home"), text.ErrorUnknown("too_blue network=home")},
		{config(problem.ReasonSyntax), text.ProblemConfigSyntax("d")}, {config(problem.ReasonMissing), text.ProblemConfigMissing("f")},
		{config(problem.ReasonUnknownField), text.ProblemConfigUnknownField("f")}, {config(problem.ReasonWrongType), text.ProblemConfigInvalid("f")},
		{config(problem.ReasonInvalid), text.ProblemConfigInvalid("f")}, {config(problem.ReasonDuplicate), text.ProblemConfigDuplicate("f")},
		{config(problem.ReasonReservedName), text.ProblemConfigName("f")}, {config(problem.ReasonHasServer), text.ProblemConfigName("f")},
		{config(problem.ReasonKindCount), text.ProblemConfigKind("f")}, {config(problem.ReasonOtherKind), text.ProblemConfigKind("f")},
		{config("new"), text.ErrorUnknown("invalid_config detail=d field=f reason=new")},
	} {
		if got := errorText(test.err); got != test.want {
			t.Errorf("%+v: %q, want %q", *test.err, got, test.want)
		}
	}
}
