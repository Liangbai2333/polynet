package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
)

// runJSON runs a command with --json, and checks what holds for every result:
// one line, nothing else, and the exit code.
func (f *fakeHost) runJSON(args ...string) *pb.ServiceResult {
	f.t.Helper()
	r := f.run(append(args, "--json")...)
	if r.stderr != "" {
		f.t.Errorf("%q: standard error has %q", args, r.stderr)
	}
	if strings.Count(r.out, "\n") != 1 || !strings.HasSuffix(r.out, "}\n") {
		f.t.Errorf("%q: standard output is not one line: %q", args, r.out)
	}
	res := new(pb.ServiceResult)
	if err := protojson.Unmarshal([]byte(r.out), res); err != nil {
		f.t.Fatalf("%q: %v in %q", args, err, r.out)
	}
	if res.Ok != (r.code == 0) || r.code > 1 {
		f.t.Errorf("%q: exit code %d, ok %t", args, r.code, res.Ok)
	}
	if res.Ok != (len(res.Problems) == 0) || res.Ok != (res.Detail == "") {
		f.t.Errorf("%q: ok %t with problems %v and detail %q", args, res.Ok, res.Problems, res.Detail)
	}
	return res
}

// shorten returns text with ROOT for the directory root, and / in all paths.
func shorten(text, root string) string {
	return strings.ReplaceAll(filepath.ToSlash(text), filepath.ToSlash(root), "ROOT")
}

// deniedDir makes the directory of path one that nothing can be created in.
func (f *fakeHost) deniedDir(path string) {
	f.t.Helper()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		f.t.Fatal(err)
	}
	filestest.ReadOnly(f.t, dir)
}

const (
	notInstalled = pb.ServiceState_SERVICE_STATE_NOT_INSTALLED
	stopped      = pb.ServiceState_SERVICE_STATE_STOPPED
	running      = pb.ServiceState_SERVICE_STATE_RUNNING
	failing      = pb.ServiceState_SERVICE_STATE_FAILING
)

// TestServiceResult runs each command twice, on two computers that are the
// same: with --json, and without, where detail has to be the error that people
// see. ROOT stands for the directory that is the computer.
func TestServiceResult(t *testing.T) {
	list := func(ps ...*pb.Problem) []*pb.Problem { return ps }
	one := func(code problem.Code, params ...string) []*pb.Problem {
		p := newProblem(code, nil)
		for i := 0; i < len(params); i += 2 {
			if p.Params == nil {
				p.Params = make(map[string]string)
			}
			p.Params[params[i]] = params[i+1]
		}
		return list(p)
	}
	refused := &service.RefusedError{Err: errors.New("launchctl bootstrap failed with exit code 5")}
	silent := errors.New("it did not answer within 30s")
	answer := func(f *fakeHost, networks ...ipc.NetworkStatus) *ipctest.Backend {
		return &ipctest.Backend{
			StatusFunc: func() ipc.Status { return ipc.Status{Version: "v1", Networks: networks} },
			ReloadFunc: func() error { return nil },
			LogoutFunc: func(name string) error {
				if name == "gone" {
					return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
				}
				return nil
			},
		}
	}
	runs := func(f *fakeHost) {
		f.state = service.Running
		f.serve(answer(f), false)
	}
	fails := func(err error) func(*fakeHost) { return func(f *fakeHost) { f.err = err } }
	const badConfig = `{"networks": [{"name": "com", "easytier": {"networkName": "x", "networkSecret": "hunter2", "peers": ["tcp://a.test:1"], "ipv4": "hunter2"}}]}`

	for _, tt := range []struct {
		name    string
		args    string
		prepare func(f *fakeHost)
		want    *pb.ServiceResult // without detail
		detail  string            // what it contains
	}{
		// It works.
		{"install", "install", runs, &pb.ServiceResult{Service: running, Version: "v1"}, ""},
		{"install an earlier version", "install --allow-older", runs, &pb.ServiceResult{Service: running, Version: "v1"}, ""},
		{"install for alice", "install --operator alice", runs, &pb.ServiceResult{Service: running, Version: "v1"}, ""},
		{"start", "start", runs, &pb.ServiceResult{Service: running, Version: "v1"}, ""},
		{"stop", "stop", func(f *fakeHost) { f.state = service.Stopped }, &pb.ServiceResult{Service: stopped}, ""},
		{"uninstall", "uninstall", func(f *fakeHost) { f.fill(); f.state = service.NotInstalled }, &pb.ServiceResult{Service: notInstalled}, ""},
		{"no command", "install", func(f *fakeHost) {
			runs(f)
			f.installed = service.Installed{Unchanged: true, NoCommand: errors.New("/x is something else")}
		}, &pb.ServiceResult{Warnings: one(problem.CommandNotCreated, "detail", "/x is something else"), Service: running, Version: "v1"}, ""},
		{"closed firewall", "install", func(f *fakeHost) {
			runs(f)
			f.installed = service.Installed{NoFirewall: errors.New("the firewall is off")}
		}, &pb.ServiceResult{Warnings: one(problem.FirewallUpdateFailed, "detail", "the firewall is off"), Service: running, Version: "v1"}, ""},

		// What the service is, whatever the command was.
		{"it does not answer", "start", func(f *fakeHost) { f.state = service.Running }, &pb.ServiceResult{Service: running}, ""},
		{"it exits", "start", func(f *fakeHost) { f.state = service.Failing; f.serve(answer(f), true) }, &pb.ServiceResult{Service: failing}, ""},
		{"nobody knows", "start", func(f *fakeHost) { f.state = service.Unknown; f.serve(answer(f), true) }, &pb.ServiceResult{}, ""},
		{"another daemon answers", "stop", func(f *fakeHost) { f.state = service.Stopped; f.serve(answer(f), true) }, &pb.ServiceResult{Service: stopped}, ""},

		// Before the command starts.
		{"--dev", "stop --dev", runs, &pb.ServiceResult{
			Problems: one(problem.ServiceFailed, "detail", "'polynet stop' is for the installed service, so --dev and --socket do not work with it"),
			Service:  running, Version: "v1",
		}, "'polynet stop' is for"},
		{"--socket", "uninstall --socket /x", runs, &pb.ServiceResult{
			Problems: one(problem.ServiceFailed, "detail", "'polynet uninstall' is for the installed service, so --dev and --socket do not work with it"),
			Service:  running, Version: "v1",
		}, "'polynet uninstall' is for"},
		{"not root", "install --operator alice", func(f *fakeHost) { runs(f); f.isRoot = func() bool { return false } },
			&pb.ServiceResult{Problems: one(problem.NeedsRoot), Service: running, Version: "v1"}, "'polynet install' needs " + rootWithSudo("; run it with ")},
		{"no paths", "start", func(f *fakeHost) {
			f.paths = func() (config.Paths, error) { return config.Paths{}, errors.New("no default paths on plan9") }
		}, &pb.ServiceResult{Problems: one(problem.ServiceFailed, "detail", "no default paths on plan9")}, "no default paths on plan9"},
		{"another system", "install", fails(errors.ErrUnsupported), &pb.ServiceResult{
			Problems: one(problem.ServiceFailed, "detail", "installing Polynet as a service works only on macOS and Windows so far; run "+sudo("polynet daemon")+" instead"),
		}, "only on macOS"},
		{"configuration", "install", func(f *fakeHost) { runs(f); f.write(f.data.Config, badConfig) }, &pb.ServiceResult{
			Problems: list(
				newProblem(problem.InvalidConfig, map[string]string{"field": "networks[0].name", "reason": problem.ReasonReservedName}),
				newProblem(problem.InvalidConfig, map[string]string{"field": "networks[0].easytier.ipv4", "reason": problem.ReasonInvalid}),
			),
			Service: running, Version: "v1",
		}, "Nothing was changed, because the configuration file ROOT/Support/Polynet/config.json has to be right first:\nInvalid configuration at networks[0].name: "},
		{"configuration syntax", "install", func(f *fakeHost) { f.write(f.data.Config, `{"networks": "hunter2`) }, &pb.ServiceResult{
			Problems: one(problem.InvalidConfig, "field", "", "reason", problem.ReasonSyntax, "detail", "line 1, column 22: parsing string: unexpected EOF"),
		}, "has to be right first:\nInvalid configuration: invalid syntax: "},
		{"no configuration file", "install", func(f *fakeHost) { f.write(filepath.Join(f.data.Config, "x"), "") }, &pb.ServiceResult{
			Problems: one(problem.ServiceFailed, "detail", "read ROOT/Support/Polynet/config.json: "+isDirectory),
		}, "has to be right first:\nread ROOT"},

		// The service.
		{"busy", "install", fails(service.ErrBusy), &pb.ServiceResult{Problems: one(problem.ServiceBusy)}, "another command is installing"},
		{"later version", "install", func(f *fakeHost) {
			runs(f)
			f.err = &service.OlderError{Installed: "v2.0.0", Version: "v1.0.0"}
		}, &pb.ServiceResult{Problems: one(problem.OlderVersion, "version", "v2.0.0"), Service: running, Version: "v1"},
			older("v2.0.0", "v1.0.0")},
		{"start nothing", "start", fails(service.ErrNotInstalled), &pb.ServiceResult{Problems: one(problem.ServiceNotInstalled)}, "is not installed"},
		{"stop nothing", "stop", fails(service.ErrNotInstalled), &pb.ServiceResult{Problems: one(problem.ServiceNotInstalled)}, "is not installed"},
		{"another daemon runs", "install", fails(service.ErrOtherDaemon), &pb.ServiceResult{Problems: one(problem.OtherDaemon)}, "another Polynet daemon is running"},
		{"refused", "install", func(f *fakeHost) {
			runs(f)
			f.err = fmt.Errorf("version v2 did not start: %w. The version before, v1, is running again", refused)
		}, &pb.ServiceResult{
			Problems: one(problem.ServiceRefused, "detail", "launchctl bootstrap failed with exit code 5"), Service: running, Version: "v1",
		}, "is running again"},
		{"new version silent", "install", func(f *fakeHost) {
			f.state = service.NotInstalled
			f.err = fmt.Errorf("version v2 did not start: %w. Nothing is installed now", &service.StartError{Version: "v2", Err: silent})
		}, &pb.ServiceResult{
			Problems: one(problem.ServiceStartFailed, "version", "v2", "detail", silent.Error()), Service: notInstalled,
		}, "version v2 did not start: it did not answer within 30s. Nothing is installed now"},
		{"silent", "start", func(f *fakeHost) {
			f.state = service.Failing
			f.err = fmt.Errorf("the daemon did not start: %w", &service.StartError{Err: silent})
		}, &pb.ServiceResult{Problems: one(problem.ServiceStartFailed, "detail", silent.Error()), Service: failing}, "the daemon did not start: it did not"},
		{"new version waits", "install", func(f *fakeHost) {
			runs(f)
			f.err = fmt.Errorf("version v2 did not start: %w. The version before, v1, is running again",
				&service.StartError{Version: "v2", Err: errors.New("its configuration file is not valid"), Problems: badProblems})
		}, &pb.ServiceResult{Problems: newProblems(badProblems), Service: running, Version: "v1"},
			"version v2 did not start: its configuration file is not valid. The version before, v1, is running again\nInvalid configuration at networks[0].name: "},
		{"waits", "start", func(f *fakeHost) {
			f.state = service.Running
			ipctest.ServeWaiting(f.t, f.data.Socket, badProblems...)
			f.err = &service.StartError{Err: errors.New("its configuration file is not valid"), Problems: badProblems}
		}, &pb.ServiceResult{Problems: newProblems(badProblems), Service: running}, "its configuration file is not valid\nInvalid configuration at networks[0].name: "},
		{"something else", "uninstall", fails(errors.New("process 1 is still there")),
			&pb.ServiceResult{Problems: one(problem.ServiceFailed, "detail", "process 1 is still there")}, "process 1 is still there"},
		{"text that JSON cannot have", "install", fails(errors.New("line 1\nline 2 \xff\x1b")),
			&pb.ServiceResult{Problems: one(problem.ServiceFailed, "detail", "line 1\nline 2 \uFFFD\x1b")}, "line 2 \uFFFD\x1b"},

		// The account.
		{"no such user", "install --operator bob", runs, &pb.ServiceResult{
			Problems: one(problem.UserNotFound, "user", "bob"), Service: running, Version: "v1",
		}, `nothing was changed, because there is no user "bob" on this computer`},
		{"by the full name", "install --operator Alice_Smith", func(f *fakeHost) {
			f.account = func(string) (ipc.Account, error) { return ipc.Account{Name: "alice"}, nil }
		}, &pb.ServiceResult{
			Problems: one(problem.UserNotFound, "user", "Alice_Smith"),
		}, `nothing was changed, because there is no user "Alice_Smith" on this computer`},
		{"no user", "install --operator=", runs, &pb.ServiceResult{
			Problems: one(problem.UserNotFound, "user", ""), Service: running, Version: "v1",
		}, `there is no user ""`},
		{"unknown users", "install --operator alice", func(f *fakeHost) {
			f.account = func(string) (ipc.Account, error) { return ipc.Account{}, errors.New("the directory is unavailable") }
		}, &pb.ServiceResult{
			Problems: one(problem.ServiceFailed, "detail", `nothing was changed, because looking up the user "alice" failed: the directory is unavailable`),
		}, "the directory is unavailable"},
		{"user name", `install --operator alice/x`, func(f *fakeHost) {
			f.account = func(string) (ipc.Account, error) { return ipc.Account{Name: `alice/x`}, nil }
		}, &pb.ServiceResult{
			Problems: one(problem.ServiceFailed, "detail", `nothing was changed, because the user name "alice/x" cannot be in the configuration file: only letters, digits, '.', '_' and '-' can`),
		}, "cannot be in the configuration file"},
		{"not written", "install --operator ALICE", func(f *fakeHost) {
			runs(f)
			f.write(f.data.Config, badConfig[:0])
			f.serviceHost.install = func(context.Context, string, string, service.Options) (service.Installed, error) {
				f.write(f.data.Config, badConfig)
				return service.Installed{NoCommand: errors.New("/x is something else")}, nil
			}
		}, &pb.ServiceResult{
			Problems: one(problem.OperatorNotAdded, "user", "alice", "detail",
				problemText(newProblem(problem.InvalidConfig, map[string]string{"field": "networks[0].name", "reason": problem.ReasonReservedName}))+
					" Invalid configuration at networks[0].easytier.ipv4: invalid value"),
			Warnings: one(problem.CommandNotCreated, "detail", "/x is something else"), Service: running, Version: "v1",
		}, "alice cannot use Polynet yet: Invalid configuration at networks[0].name: "},
		{"not reloaded", "install --operator alice", func(f *fakeHost) {
			f.state = service.Running
			b := answer(f)
			b.ReloadFunc = func() error { return errors.New("secret of the daemon") }
			f.serve(b, false)
		}, &pb.ServiceResult{
			Problems: one(problem.OperatorNotAdded, "user", "alice", "detail", "internal: The daemon could not complete the request."),
			Service:  running, Version: "v1",
		}, "alice cannot use Polynet yet: internal: The daemon could not complete the request. Run this command again to try once more"},

		// Purging.
		{"purge", "uninstall --purge", func(f *fakeHost) {
			f.fill()
			f.state = service.NotInstalled
			f.serve(answer(f, ipc.NetworkStatus{Name: "home", Kind: network.KindTailscale}, ipc.NetworkStatus{Name: "gone", Kind: network.KindTailscale},
				ipc.NetworkStatus{Name: "attic", Kind: network.KindTailscale, Paused: true}), false)
		}, &pb.ServiceResult{
			Warnings: slices.Concat(one(problem.DeviceNotRemoved, "network", "gone"), one(problem.DeviceNotRemoved, "network", "attic")),
			Service:  notInstalled,
		}, ""},
		{"purge without a daemon", "uninstall --purge", func(f *fakeHost) { f.fill() }, &pb.ServiceResult{
			Warnings: slices.Concat(one(problem.DeviceNotRemoved, "network", "home"), one(problem.DeviceNotRemoved, "network", "club1")),
		}, ""},
		{"purge without knowing the networks", "uninstall --purge", func(f *fakeHost) { f.fill(); f.write(f.data.Config, "{") },
			&pb.ServiceResult{Warnings: one(problem.DeviceNotRemoved)}, ""},
		{"purge with another daemon", "uninstall --purge", func(f *fakeHost) { f.fill(); f.serve(answer(f), true) },
			&pb.ServiceResult{Problems: one(problem.OtherDaemon)}, "so the configuration, the logins and the logs were not deleted"},
		{"purge without effect", "uninstall --purge", func(f *fakeHost) {
			f.deniedDir(filepath.Join(f.data.State, "x"))
			f.write(filepath.Join(f.root, "elsewhere/polynet.log"), "log")
			os.Mkdir(filepath.Join(f.root, "Logs"), 0o700)
			filestest.Link(f.t, filepath.Join(f.root, "elsewhere"), filepath.Dir(f.data.Log))
			f.write(filepath.Join(filepath.Dir(f.data.Config), "locked/x"), "x")
			f.deniedDir(filepath.Join(filepath.Dir(f.data.Config), "locked/x"))
		}, &pb.ServiceResult{
			Problems: slices.Concat(
				one(problem.DataNotDeleted, "path", "ROOT/Support/Polynet", "detail", "unlinkat ROOT/Support/Polynet/locked/x: "+denied),
				one(problem.DataNotDeleted, "path", "ROOT/Logs/Polynet", "detail", "ROOT/Logs/Polynet is not a folder, so it was left alone"),
			),
		}, "locked/x: " + denied + "\nROOT/Logs/Polynet is not a folder, so it was left alone"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f, g := newFakeHost(t), newFakeHost(t)
			tt.prepare(f)
			tt.prepare(g)
			args := strings.Fields(tt.args)
			got := f.runJSON(args...)
			text := g.run(args...)

			// The same without the names of the directories.
			for _, p := range slices.Concat(got.Problems, got.Warnings) {
				for name, value := range p.Params {
					p.Params[name] = shorten(value, f.root)
				}
			}
			detail := shorten(got.Detail, f.root)
			got.Detail = ""
			tt.want.Ok = tt.want.Problems == nil
			if !proto.Equal(got, tt.want) {
				t.Errorf("got  %v\nwant %v", protojson.Format(got), protojson.Format(tt.want))
			}
			if !strings.Contains(detail, tt.detail) || tt.want.Ok != (tt.detail == "") {
				t.Errorf("detail %q, want %q in it", detail, tt.detail)
			}
			// Warnings come first.
			shown := strings.ToValidUTF8(shorten(text.stderr, g.root), "\uFFFD")
			if text.code == 0 != tt.want.Ok || !tt.want.Ok && !strings.HasSuffix("\n"+shown, "\n"+detail+"\n") {
				t.Errorf("without --json, exit code %d and\n%s\ninstead of\n%s", text.code, shown, detail)
			}
			if len(tt.want.Warnings) == 0 && !tt.want.Ok && shown != detail+"\n" {
				t.Errorf("without --json:\n%s\ndetail:\n%s", shown, detail)
			}
			for _, secret := range []string{"hunter2", "secret of the daemon"} {
				if strings.Contains(got.String()+detail, secret) {
					t.Errorf("the result has %q in it", secret)
				}
			}
			f.checkSame(g)
		})
	}
}

// checkSame checks that the same was done to f as to g.
func (f *fakeHost) checkSame(g *fakeHost) {
	f.t.Helper()
	f.mu.Lock()
	calls := slices.Clone(f.calls)
	f.mu.Unlock()
	g.checkCalls(calls...)
	a, errA := os.ReadFile(f.data.Config)
	b, errB := os.ReadFile(g.data.Config)
	if !bytes.Equal(a, b) || os.IsNotExist(errA) != os.IsNotExist(errB) {
		f.t.Errorf("with --json, the configuration is\n%s%v\nwithout\n%s%v", a, errA, b, errB)
	}
}

// TestInstallOperator checks who is added, when, and what is said.
func TestInstallOperator(t *testing.T) {
	version := daemon.Version()
	const (
		networks = "\"networks\": [{\"name\": \"home\", \"tailscale\": {}}]\n}\n"
		before   = "{\n  // Mine.\n  " + networks
		after    = "{\n  \"operators\": [\"alice\"],\n  // Mine.\n  " + networks
		others   = "{\n  \"operators\": [\"bob\", \"alice\"], // us\n  " + networks
		fresh    = "Polynet %s is installed and running. It starts by itself after every boot.\n"
	)
	install, reload := "install "+version, "reload"
	for _, tt := range []struct {
		name         string
		operator     string
		before, want string // the configuration
		installed    service.Installed
		err          error
		calls        []string
		out, stderr  string
	}{
		{"standard", "alice", before, after, service.Installed{}, nil, []string{install, reload},
			fresh + "alice can use Polynet now.\n", ""},
		{"another way to write it", "ALICE", before, after, service.Installed{}, nil, []string{install, reload},
			fresh + "alice can use Polynet now.\n", ""},
		{"no configuration", "alice", "", "{\n  \"operators\": [\"alice\"]\n}\n", service.Installed{}, nil, []string{install, reload},
			fresh + "alice can use Polynet now.\nNext, add a network: see 'polynet net add --help'.\n", ""},
		{"unchanged", "alice", before, after, service.Installed{Unchanged: true}, nil, []string{install, reload},
			"Polynet %s is installed and running already.\nalice can use Polynet now.\n", ""},
		{"there already", "alice", others, others, service.Installed{Unchanged: true}, nil, []string{install, reload},
			"Polynet %s is installed and running already.\nalice can use Polynet now.\n", ""},
		{"administrator", "admin", before, before, service.Installed{}, nil, []string{install},
			fresh + "admin is an administrator, who can use Polynet anyway.\n", ""},
		{"installing fails", "alice", before, before, service.Installed{}, errors.New("version 2 did not start"), []string{install},
			"", "version 2 did not start\n"},
		{"no such user", "carol", before, before, service.Installed{}, nil, nil,
			"", "nothing was changed, because there is no user \"carol\" on this computer\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeHost(t)
			if tt.before != "" {
				f.write(f.data.Config, tt.before)
			}
			f.installed, f.err = tt.installed, tt.err
			real := f.serviceHost.install
			f.serviceHost.install = func(ctx context.Context, program, version string, opts service.Options) (service.Installed, error) {
				if data, _ := os.ReadFile(f.data.Config); string(data) != tt.before {
					t.Errorf("the configuration changed before the service did:\n%s", data)
				}
				return real(ctx, program, version, opts)
			}
			f.serve(&ipctest.Backend{ReloadFunc: func() error {
				f.called("reload")
				if data, _ := os.ReadFile(f.data.Config); string(data) != tt.want {
					t.Errorf("the daemon reads\n%s", data)
				}
				return nil
			}}, false)

			out := strings.Replace(tt.out, "%s", version, 1)
			if len(tt.calls) > 0 {
				out = "Working on it.\n" + out
			}
			code := 0
			if tt.stderr != "" {
				code = 1
			}
			if r := f.run("install", "--operator", tt.operator); r != (result{code, out, tt.stderr}) {
				t.Errorf("got  %+v\nwant %+v", r, result{code, out, tt.stderr})
			}
			f.checkCalls(tt.calls...)
			if data, _ := os.ReadFile(f.data.Config); string(data) != tt.want {
				t.Errorf("the configuration is\n%s\nwant\n%s", data, tt.want)
			}
		})
	}
}

// TestInstallOperatorAgain has the last step fail, in each way that it can, and
// installs again.
func TestInstallOperatorAgain(t *testing.T) {
	f := newFakeHost(t)
	f.write(f.data.Config, "{}")
	var reload atomic.Pointer[func() error]
	f.serve(&ipctest.Backend{ReloadFunc: func() error {
		f.called("reload")
		return (*reload.Load())()
	}}, false)
	install := "install " + daemon.Version()
	stop := "Run this command again to try once more\n"
	check := func(what, stderr string, listed bool, calls ...string) {
		t.Helper()
		r := f.run("install", "--operator", "alice")
		if (r.code == 0) != (stderr == "") || !strings.Contains(r.out, "is installed and running") ||
			strings.Contains(r.out, "alice") != (r.code == 0) || stderr != "" && r.stderr != "alice cannot use Polynet yet: "+stderr+" "+stop {
			t.Errorf("%s: %+v, want %q", what, r, stderr)
		}
		f.checkCalls(calls...)
		c, err := config.Load(f.data.Config)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(c.Operators, "alice") != listed || len(c.Operators) > 1 {
			t.Errorf("%s: operators %q", what, c.Operators)
		}
	}

	if os.Geteuid() != 0 {
		dir := filepath.Dir(f.data.Config)
		allow := filestest.ReadOnly(t, dir)
		r := f.run("install", "--operator", "alice")
		if r.code != 1 || !strings.HasPrefix(r.stderr, "alice cannot use Polynet yet: open "+dir) || !strings.HasSuffix(r.stderr, ": "+strings.TrimSuffix(denied, ".")+". "+stop) {
			t.Errorf("not written: %+v", r)
		}
		f.checkCalls(install)
		allow()
	}
	release := make(chan struct{})
	defer close(release)
	reload.Store(new(func() error { <-release; return nil }))
	f.reloadTimeout = 200 * time.Millisecond
	start := time.Now()
	check("hangs", "it took too long.", true, install, "reload")
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("waited %v for the daemon", took)
	}
	f.reloadTimeout = 10 * time.Second
	reload.Store(new(func() error {
		return problem.New(problem.InvalidConfig, map[string]string{problem.ParamField: "colour", problem.ParamReason: problem.ReasonUnknownField})
	}))
	check("refused", "Invalid configuration at colour: unknown field", true, install, "reload")
	reload.Store(new(func() error { return nil }))
	f.installed.Unchanged = true
	check("works", "", true, install, "reload")
}

// TestServiceStateDoesNotHang has the system or the daemon not answer when the
// command is done.
func TestServiceStateDoesNotHang(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	for name, prepare := range map[string]func(f *fakeHost){
		"system": func(f *fakeHost) {
			f.status = func(ctx context.Context) service.State { <-ctx.Done(); return service.Unknown }
		},
		"daemon": func(f *fakeHost) {
			f.state = service.Running
			f.serve(&ipctest.Backend{StatusFunc: func() ipc.Status { <-release; return ipc.Status{} }}, false)
		},
		"both": func(f *fakeHost) {
			f.status = func(ctx context.Context) service.State { <-ctx.Done(); return service.Running }
			f.serve(&ipctest.Backend{StatusFunc: func() ipc.Status { <-release; return ipc.Status{} }}, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFakeHost(t)
			prepare(f)
			start := time.Now()
			if res := f.runJSON("start"); !res.Ok || res.Version != "" {
				t.Errorf("%v", res)
			}
			if took := time.Since(start); took > 2*statusTimeout {
				t.Errorf("took %v", took)
			}
		})
	}
}

// TestServiceStateCancelled checks that the state is asked for although the
// command was cancelled.
func TestServiceStateCancelled(t *testing.T) {
	f := newFakeHost(t)
	f.serve(&ipctest.Backend{StatusFunc: func() ipc.Status { return ipc.Status{Version: "v1"} }}, false)
	f.status = func(ctx context.Context) service.State {
		if ctx.Err() != nil {
			t.Error("asked with a context that is over")
		}
		return service.Running
	}
	ctx, cancel := context.WithCancel(t.Context())
	f.start = func(ctx context.Context, _ service.Options) (bool, error) { cancel(); return false, ctx.Err() }
	var out, stderr bytes.Buffer
	o := &options{}
	root := f.commands(o)
	root.SetArgs([]string{"start", "--json"})
	root.SetOut(&out)
	root.SetErr(&stderr)
	code := o.execute(ctx, root)
	res := new(pb.ServiceResult)
	if err := protojson.Unmarshal(out.Bytes(), res); err != nil {
		t.Fatal(err)
	}
	if code != 1 || res.Service != running || res.Version != "v1" || res.Detail != "context canceled" || stderr.Len() > 0 {
		t.Errorf("exit code %d, %v, %q", code, res, stderr.String())
	}
}

// goneEnv makes TestReaderGoneHelper do its part: the directory that is the
// computer.
const goneEnv = "POLYNET_TEST_READER_GONE"

// TestReaderGone runs the commands with --json in a process whose standard
// output nobody reads any more, as when the user quits the app. On Unix, the first
// write ends such a process, so everything has to be done before.
func TestReaderGone(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for args, last := range map[string]string{
		"install --operator alice": "reload", "start": "start", "stop": "stop", "uninstall --purge": "uninstall",
	} {
		t.Run(args, func(t *testing.T) {
			f := newFakeHost(t)
			others := f.fill()
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			r.Close()
			cmd := exec.Command(exe, append([]string{"-test.run=^TestReaderGoneHelper$", "--"}, strings.Fields(args)...)...)
			cmd.Env = append(os.Environ(), goneEnv+"="+f.root)
			cmd.Stdout = w
			var stderr strings.Builder
			cmd.Stderr = &stderr
			err = cmd.Run()
			w.Close()
			if got := fmt.Sprint(err, ", ", stderr.String()); got != readerGone {
				t.Errorf("%q, want %q", got, readerGone)
			}
			if done, _ := os.ReadFile(filepath.Join(f.root, "elsewhere/done")); !strings.HasSuffix(string(done), last+"\n") {
				t.Errorf("done: %q, want %q at the end", done, last)
			}
			f.checkPurged(others, args == "uninstall --purge")
			if c, err := config.Load(f.data.Config); err != nil || slices.Contains(c.Operators, "alice") != (last == "reload") {
				t.Errorf("configuration %+v, %v", c, err)
			}
		})
	}
}

func TestReaderGoneHelper(t *testing.T) {
	root := os.Getenv(goneEnv)
	if root == "" {
		t.Skip("run by TestReaderGone")
	}
	f := newFakeHost(t)
	f.root, f.data = root, config.Paths{
		Config: filepath.Join(root, "Support/Polynet/config.json"),
		State:  filepath.Join(root, "Support/Polynet/state"),
		Log:    filepath.Join(root, "Logs/Polynet/polynet.log"),
		Socket: socketIn(root),
	}
	f.record = filepath.Join(root, "elsewhere/done")
	f.serve(&ipctest.Backend{
		StatusFunc: func() ipc.Status {
			return ipc.Status{Networks: []ipc.NetworkStatus{{Name: "home", Kind: network.KindTailscale}}}
		},
		ReloadFunc: func() error { f.called("reload"); return nil },
		LogoutFunc: func(string) error { return nil },
	}, false)
	args := os.Args[slices.Index(os.Args, "--")+1:]
	code := f.runTo(os.Stdout, os.Stderr, append(args, "--json")...)
	fmt.Fprintln(os.Stderr, "still there, exit code", code)
}

// TestJSONWithoutReader is TestServiceCommandsWithoutTerminal with --json.
func TestJSONWithoutReader(t *testing.T) {
	f := newFakeHost(t)
	others := f.fill()
	f.serve(&ipctest.Backend{
		StatusFunc: func() ipc.Status { return ipc.Status{} },
		ReloadFunc: func() error { f.called("reload"); return nil },
	}, false)
	for _, args := range [][]string{{"install", "--operator", "alice"}, {"stop"}, {"start"}, {"uninstall", "--purge"}} {
		if code := f.runTo(brokenWriter{}, brokenWriter{}, append(args, "--json")...); code != 0 {
			t.Errorf("%q: exit code %d", args, code)
		}
	}
	f.checkCalls("install "+daemon.Version(), "reload", "stop", "start", "uninstall")
	f.checkPurged(others, true)
}
