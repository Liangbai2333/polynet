package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
)

// fakeHost is a computer in a temporary directory whose service only records
// what is done with it.
type fakeHost struct {
	serviceHost
	t    *testing.T
	root string
	data config.Paths

	mu    sync.Mutex
	calls []string

	installed service.Installed
	already   bool
	found     bool
	err       error // of the service
	stopAPI   func()
	state     service.State // after the command
	record    string        // a file that gets the calls too

	kept    []string // the folders that were made private
	foreign string   // the one that is somebody else's
}

// older is what the service says about installing version when installed is.
func older(installed, version string) string {
	return (&service.OlderError{Installed: installed, Version: version}).Error()
}

func (f *fakeHost) called(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	if f.record != "" {
		if err := os.WriteFile(f.record, []byte(strings.Join(f.calls, "\n")+"\n"), 0o600); err != nil {
			f.t.Error(err)
		}
	}
}

// checkCalls checks what was done, and forgets it.
func (f *fakeHost) checkCalls(want ...string) {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.calls, want) {
		f.t.Errorf("calls %q, want %q", f.calls, want)
	}
	f.calls = nil
}

func newFakeHost(t *testing.T) *fakeHost {
	root := ipctest.ShortDir(t)
	f := &fakeHost{t: t, root: root, found: true, data: config.Paths{
		Config: filepath.Join(root, "Support/Polynet/config.json"),
		State:  filepath.Join(root, "Support/Polynet/state"),
		Log:    filepath.Join(root, "Logs/Polynet/polynet.log"),
		Socket: socketIn(root),
	}}
	simple := func(name string, result *bool) func(context.Context, service.Options) (bool, error) {
		return func(ctx context.Context, opts service.Options) (bool, error) {
			f.called(name)
			want := f.data.Config
			if f.foreign != "" {
				want = ""
			}
			if opts.Config != want {
				t.Errorf("%s: the configuration file is %q, want %q", name, opts.Config, want)
			}
			opts.Progress("Working on it.")
			if name == "uninstall" && f.stopAPI != nil {
				f.stopAPI()
			}
			return *result, f.err
		}
	}
	f.serviceHost = serviceHost{
		isRoot: func() bool { return true },
		paths:  func() (config.Paths, error) { return f.data, nil },

		version: daemon.Version(), program: os.Executable, supported: true,
		keep: func(dir string) error {
			if dir == f.foreign {
				return errors.New(dir + " belongs to another user")
			}
			f.kept = append(f.kept, dir)
			return nil
		},
		open: func(path string) (io.ReadCloser, error) { return os.Open(path) },

		install: func(ctx context.Context, program, version string, opts service.Options) (service.Installed, error) {
			if opts.AllowOlder {
				version += " or older"
			}
			if opts.Received {
				version += " without the command"
			}
			f.called("install " + version)
			if want, err := f.program(); err != nil || program != want {
				t.Errorf("installing %q, want %q", program, want)
			}
			if opts.Config != f.data.Config {
				t.Errorf("the configuration file is %q, want %q", opts.Config, f.data.Config)
			}
			opts.Progress("Working on it.")
			return f.installed, f.err
		},
		uninstall: simple("uninstall", &f.found),
		start:     simple("start", &f.already),
		stop:      simple("stop", &f.already),
		status:    func(context.Context) service.State { return f.state },
		account: func(name string) (ipc.Account, error) {
			switch name {
			case "alice", "ALICE":
				return ipc.Account{Name: "alice"}, nil
			case "admin":
				return ipc.Account{Name: "admin", Admin: true}, nil
			}
			return ipc.Account{}, user.UnknownUserError(name)
		},

		logoutTimeout: 10 * time.Second,
		reloadTimeout: 10 * time.Second,

		sendTimeout: 10 * time.Second, updateTimeout: 10 * time.Second,
		pollInterval: 5 * time.Millisecond, steadyTime: 100 * time.Millisecond,
	}
	return f
}

func (f *fakeHost) write(path, content string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

// serve answers at the local API until the service is uninstalled, unless
// other is set.
func (f *fakeHost) serve(b *ipctest.Backend, other bool) {
	f.t.Helper()
	l, err := ipc.Listen(f.data.Socket)
	if err != nil {
		f.t.Fatal(err)
	}
	srv := ipc.NewServer(b, true, slog.New(slog.DiscardHandler))
	go srv.Serve(l)
	f.t.Cleanup(func() { srv.Close() })
	if !other {
		f.stopAPI = func() { srv.Close() }
	}
}

func (f *fakeHost) run(args ...string) result {
	f.t.Helper()
	var out, stderr bytes.Buffer
	code := f.runTo(&out, &stderr, args...)
	return result{code, out.String(), stderr.String()}
}

func (f *fakeHost) runTo(out, stderr interface{ Write([]byte) (int, error) }, args ...string) int {
	o := &options{}
	root := f.commands(o)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(stderr)
	ctx, cancel := context.WithTimeout(f.t.Context(), 20*time.Second)
	defer cancel()
	return o.execute(ctx, root)
}

// commands returns all commands, with those that change the service on f.
func (f *fakeHost) commands(o *options) *cobra.Command {
	root := o.root()
	for _, cmd := range o.serviceCommands(f.serviceHost) {
		old, _, err := root.Find([]string{cmd.Name()})
		if err != nil {
			f.t.Fatal(err)
		}
		root.RemoveCommand(old)
		root.AddCommand(cmd)
	}
	return root
}

// TestForeignFolder has another user make the folder of the configuration first.
func TestForeignFolder(t *testing.T) {
	f := newFakeHost(t)
	dir := filepath.Dir(f.data.Config)

	// The folders come before anything that is in them.
	f.write(f.data.Config, "{")
	if r := f.run("install"); r.code != 1 || !strings.Contains(r.stderr, "has to be right first") {
		t.Errorf("a wrong configuration file: %+v", r)
	}
	if want := []string{dir, f.data.State, filepath.Dir(f.data.Log)}; !slices.Equal(f.kept, want) {
		t.Errorf("made %q private, want %q", f.kept, want)
	}

	f.foreign = dir
	r := f.run("install")
	if want := "nothing was changed, because the daemon could not start: " + dir + " belongs to another user\n"; r != (result{1, "", want}) {
		t.Errorf("install: %+v, want %q", r, want)
	}
	f.checkCalls()

	// Removing the service works, without a look at what is in the folder.
	f.write(f.data.Config, `{"networks": [{"name": "theirs", "tailscale": {}}]}`)
	r = f.run("uninstall")
	if r.code != 0 || r.stderr != "" {
		t.Errorf("uninstall: %+v", r)
	}
	f.checkCalls("uninstall")
	r = f.run("uninstall", "--purge")
	if r.code != 1 || strings.Contains(r.stderr, "theirs") || !strings.HasSuffix(r.stderr, dir+" belongs to another user\n") {
		t.Errorf("uninstall --purge: %+v", r)
	}
	f.checkCalls("uninstall")
	if _, err := os.Stat(f.data.Config); err != nil {
		t.Errorf("deleted what is not Polynet's: %v", err)
	}
	// It does not make a folder, only to delete it.
	f.foreign, f.kept = "", nil
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if r := f.run("uninstall", "--purge"); r.code != 0 || len(f.kept) > 0 {
		t.Errorf("without a folder: %+v, made %q private", r, f.kept)
	}
}

// TestKeepPrivate checks that nothing happens to a folder on other systems than
// Windows; internal/files has the tests of what does there.
func TestKeepPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	before := filestest.Descriptor(t, dir)
	err := keepPrivate(dir)
	if after := filestest.Descriptor(t, dir); runtime.GOOS != "windows" && (err != nil || after != before) {
		t.Errorf("%v; the folder is %s, was %s", err, after, before)
	}
	// Whoever runs this on Windows owns it, but is no administrators' group.
	if runtime.GOOS == "windows" && err == nil && !strings.HasPrefix(filestest.Descriptor(t, dir), "O:BA") {
		t.Errorf("took a folder of somebody else's")
	}
}

func TestServiceCommandsRefuse(t *testing.T) {
	f := newFakeHost(t)
	for _, name := range []string{"install", "uninstall", "start", "stop"} {
		for _, flag := range []string{"--dev", "--socket=/x"} {
			r := f.run(flag, name)
			if want := "'polynet " + name + "' is for the installed service, so --dev and --socket do not work with it\n"; r != (result{1, "", want}) {
				t.Errorf("%s %s: %+v", flag, name, r)
			}
		}
	}
	f.isRoot = func() bool { return false }
	// See TestUpdate for installing without these flags.
	for _, args := range [][]string{{"install", "--allow-older"}, {"install", "--operator", "alice"}, {"install", "--operator="}, {"uninstall"}, {"start"}, {"stop"}} {
		r := f.run(args...)
		if want := "'polynet " + args[0] + "' needs " + rootWithSudo("; run it with ") + "\n"; r != (result{1, "", want}) {
			t.Errorf("%q: %+v", args, r)
		}
	}
	f.isRoot = func() bool { return true }
	f.err = errors.ErrUnsupported
	r := f.run("install")
	if r.code != 1 || r.stderr != "installing Polynet as a service works only on macOS and Windows so far; run "+sudo("polynet daemon")+" instead\n" {
		t.Errorf("not supported: %+v", r)
	}
	f.checkCalls("install " + daemon.Version())
}

func TestInstallCommand(t *testing.T) {
	version := daemon.Version()
	const lab = `{"networks": [{"name": "home", "tailscale": {}}]}`
	for _, tt := range []struct {
		name      string
		config    string
		installed service.Installed
		err       error
		want      result
	}{
		{
			"first", "", service.Installed{}, nil,
			result{0, "Working on it.\nPolynet " + version + " is installed and running. It starts by itself after every boot.\nNext, add a network: see 'polynet net add --help'.\n", ""},
		},
		{
			"update", lab, service.Installed{}, nil,
			result{0, "Working on it.\nPolynet " + version + " is installed and running. It starts by itself after every boot.\n", ""},
		},
		{
			"same", lab, service.Installed{Unchanged: true, NoCommand: errors.New("/x is something else")}, nil,
			result{0, "Working on it.\nPolynet " + version + " is installed and running already.\n", "The polynet command was not created: /x is something else\n"},
		},
		{
			"closed firewall", lab, service.Installed{NoFirewall: errors.New("the firewall is off")}, nil,
			result{0, "Working on it.\nPolynet " + version + " is installed and running. It starts by itself after every boot.\n",
				"Windows's firewall may keep other devices from connecting directly, so connections can be slower: the firewall is off\n"},
		},
		{
			"fails", lab, service.Installed{}, errors.New("version 2 did not start. The version before, 1, is running again"),
			result{1, "Working on it.\n", "version 2 did not start. The version before, 1, is running again\n"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeHost(t)
			if tt.config != "" {
				f.write(f.data.Config, tt.config)
			}
			f.installed, f.err = tt.installed, tt.err
			if got := f.run("install"); got != tt.want {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestInstallAllowOlder(t *testing.T) {
	f := newFakeHost(t)
	version := daemon.Version()
	for _, args := range [][]string{{"install"}, {"install", "--allow-older=false"}} {
		f.run(args...)
		f.checkCalls("install " + version)
	}
	if r := f.run("install", "--allow-older"); r.code != 0 {
		t.Errorf("%+v", r)
	}
	f.checkCalls("install " + version + " or older")
	if r := f.run("install", "--help"); !strings.Contains(r.out, "--allow-older ") {
		t.Errorf("the help is\n%s", r.out)
	}
}

// TestInstallReceived has the program in several places. Only in the folder where
// the service puts what it receives does it leave the polynet command alone.
func TestInstallReceived(t *testing.T) {
	f := newFakeHost(t)
	folder := filepath.Join(f.data.State, ".update")
	install := func(path string, keeps bool) {
		t.Helper()
		f.program = func() (string, error) { return path, nil }
		want := "install " + daemon.Version()
		if keeps {
			want += " without the command"
		}
		// The service runs it with exactly these arguments.
		if res := f.runJSON("install"); !res.Ok || res.Warnings != nil {
			t.Errorf("%s: %v", path, res)
		}
		f.checkCalls(want)
	}
	install(filepath.Join(f.root, "polynet"), false) // without a state directory
	if err := os.MkdirAll(f.data.State, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(f.root, "state")
	filestest.Link(t, f.data.State, link)
	for _, tt := range []struct {
		path  string
		keeps bool
	}{
		{filepath.Join(folder, "polynet"), true},
		{filepath.Join(link, ".update/polynet"), true},
		{filepath.Join(f.data.State, "polynet"), false},
		{filepath.Join(folder, "more/polynet"), false},
		{filepath.Join(f.root, "state2/.update/polynet"), false},
	} {
		f.write(tt.path, "")
		install(tt.path, tt.keeps)
	}
	install(filepath.Join(f.root, "gone/polynet"), false)
}

// TestInstallInvalidForOlder has a configuration file that this version does not
// understand. If the version that runs is a later one, the file is right, and
// nobody should be told to change it.
func TestInstallInvalidForOlder(t *testing.T) {
	for _, tt := range []struct {
		own, args string
		older     bool
	}{
		{v2, "install", true},
		{v2, "install --allow-older", false},
		{v3, "install", false},
		{"(devel)", "install", false},
	} {
		f := newFakeHost(t)
		f.version = tt.own
		f.write(f.data.Config, `{"colour": "blue"}`)
		f.serve(&ipctest.Backend{StatusFunc: func() ipc.Status { return ipc.Status{Version: v3} }}, false)
		r := f.run(strings.Fields(tt.args)...)
		want := "Nothing was changed, because the configuration file " + f.data.Config + " has to be right first:\nInvalid configuration at colour: unknown field\n"
		if tt.older {
			want = (&service.OlderError{Installed: v3, Version: tt.own}).Error() + "\n"
		}
		if r != (result{1, "", want}) {
			t.Errorf("%s of %s: %+v", tt.args, tt.own, r)
		}
		f.checkCalls()
	}
}

// TestInstallInvalidConfig checks that nothing happens to the service if the
// daemon could not start.
func TestInstallInvalidConfig(t *testing.T) {
	f := newFakeHost(t)
	f.write(f.data.Config, `{"networks": [{"name": "com", "tailscale": {"hostname": "a b"}}]}`)
	r := f.run("install")
	want := result{1, "", "Nothing was changed, because the configuration file " + f.data.Config + " has to be right first:\n" +
		"Invalid configuration at networks[0].name: a network cannot have this name, because it is a public top-level domain, like com or work, or has a special meaning, like local; choose another name\n" +
		"Invalid configuration at networks[0].tailscale.hostname: invalid value\n"}
	if r != want {
		t.Errorf("got  %+v\nwant %+v", r, want)
	}
	f.checkCalls()
}

// TestServiceAnswering checks what tells the service whether its daemon runs.
func TestServiceAnswering(t *testing.T) {
	f := newFakeHost(t)
	var version string
	var err error
	f.start = func(ctx context.Context, opts service.Options) (bool, error) {
		version, err = opts.Answering(ctx)
		return false, nil
	}
	if f.run("start"); err == nil {
		t.Error("no error without a daemon")
	}
	f.serve(&ipctest.Backend{StatusFunc: func() ipc.Status { return ipc.Status{Version: "v2\x1b"} }}, false)
	if f.run("start"); version != `v2\x1b` || err != nil {
		t.Errorf("version %q, %v", version, err)
	}
	// The error of a daemon that does not answer is not shown as it is.
	f.stopAPI()
	f.start = func(ctx context.Context, opts service.Options) (bool, error) {
		_, err := opts.Answering(ctx)
		return false, fmt.Errorf("the daemon did not start: %v", err)
	}
	if r := f.run("start"); !strings.HasPrefix(r.stderr, "the daemon did not start: ") {
		t.Errorf("%+v", r)
	}
}

func TestStartStopCommands(t *testing.T) {
	again := "It starts again after the next " + nextBoot + ", or with " + sudo("polynet start") + ".\n"
	for _, tt := range []struct {
		name    string
		already bool
		want    string
	}{
		{"start", false, "Polynet is running.\n"},
		{"start", true, "Polynet is running already.\n"},
		{"stop", false, "Polynet is stopped.\n" + again},
		{"stop", true, "Polynet is stopped already.\n" + again},
	} {
		f := newFakeHost(t)
		f.already = tt.already
		if r := f.run(tt.name); r != (result{0, "Working on it.\n" + tt.want, ""}) {
			t.Errorf("%s, already %t: %+v", tt.name, tt.already, r)
		}
		f.err = service.ErrNotInstalled
		if r := f.run(tt.name); r != (result{1, "Working on it.\n", service.ErrNotInstalled.Error() + "\n"}) {
			t.Errorf("%s when not installed: %+v", tt.name, r)
		}
		f.checkCalls(tt.name, tt.name)
	}
}

func TestUninstallCommand(t *testing.T) {
	f := newFakeHost(t)
	if r := f.run("uninstall"); r != (result{0, "Working on it.\nPolynet is removed.\n", ""}) {
		t.Errorf("without data: %+v", r)
	}
	f.write(f.data.Config, "{}")
	f.write(f.data.Log, "log")
	f.found = false
	want := result{0, "Working on it.\nPolynet is not installed.\n" +
		"Its configuration, logins and logs are still in:\n  " + filepath.Join(f.root, "Support", "Polynet") + "\n  " + filepath.Join(f.root, "Logs", "Polynet") + "\n" +
		"To delete them too, use " + sudo("polynet uninstall --purge") + ", or delete these folders yourself.\n", ""}
	if r := f.run("uninstall"); r != want {
		t.Errorf("got  %+v\nwant %+v", r, want)
	}
	for _, path := range []string{f.data.Config, f.data.Log} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
}

// fill creates what the daemon writes, and something next to it.
func (f *fakeHost) fill() (others []string) {
	f.t.Helper()
	f.write(f.data.Config, `{"networks": [{"name": "home", "tailscale": {}}, {"name": "club1", "tailscale": {}}]}`)
	f.write(filepath.Join(f.data.State, "home/tailscaled.state"), "key")
	f.write(f.data.Log, "log")
	f.write(f.data.Log+".1", "log")
	others = []string{
		filepath.Join(f.root, "Support/Other/file"), filepath.Join(f.root, "Logs/Polynet.txt"), filepath.Join(f.root, "elsewhere/file"),
	}
	for _, path := range others {
		f.write(path, "x")
	}
	// A link in Polynet's directory is removed, not what it leads to.
	filestest.Link(f.t, filepath.Join(f.root, "elsewhere"), filepath.Join(f.data.State, "link"))
	return others
}

// checkPurged checks that only Polynet's directories are gone, or nothing.
func (f *fakeHost) checkPurged(others []string, gone bool) {
	f.t.Helper()
	for _, path := range others {
		if _, err := os.Stat(path); err != nil {
			f.t.Error(err)
		}
	}
	for _, path := range []string{f.data.Config, f.data.State, f.data.Log} {
		if _, err := os.Lstat(filepath.Dir(path)); os.IsNotExist(err) != gone {
			f.t.Errorf("%s: %v, want it gone: %t", filepath.Dir(path), err, gone)
		}
	}
}

func TestPurge(t *testing.T) {
	f := newFakeHost(t)
	others := f.fill()
	networks := []ipc.NetworkStatus{
		{Name: "home", Kind: network.KindTailscale}, {Name: "lab", Kind: network.KindEasyTier},
		{Name: "gone", Kind: network.KindTailscale}, {Name: "slow", Kind: network.KindTailscale},
		{Name: "club1", Kind: network.KindTailscale, Paused: true}, {Name: "attic", Kind: network.KindEasyTier, Paused: true},
		{Name: "work", Kind: network.KindTailscale},
	}
	release := make(chan struct{})
	defer close(release)
	f.serve(&ipctest.Backend{
		StatusFunc: func() ipc.Status { return ipc.Status{Networks: networks} },
		LogoutFunc: func(name string) error {
			f.called("logout " + name)
			switch name {
			case "gone":
				return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
			case "slow":
				<-release
			}
			return nil
		},
	}, false)
	f.logoutTimeout = 300 * time.Millisecond
	r := f.run("uninstall", "--purge")
	want := result{0, "Logging out of home.\nLogging out of gone.\nLogging out of slow.\nLogging out of work.\n" +
		"Working on it.\nPolynet is removed.\nDeleted " + filepath.Join(f.root, "Support", "Polynet") + ".\nDeleted " + filepath.Join(f.root, "Logs", "Polynet") + ".\n",
		"That did not work: Network \"gone\" was not found. Remove this device from gone yourself, in its admin console.\n" +
			"That did not work: it took too long. Remove this device from slow yourself, in its admin console.\n" +
			"club1 is paused, so Polynet cannot log out of it. Remove this device from club1 yourself, in its admin console.\n"}
	if r != want {
		t.Errorf("got  %+v\nwant %+v", r, want)
	}
	f.checkCalls("logout home", "logout gone", "logout slow", "logout work", "uninstall")
	f.checkPurged(others, true)

	// Again, without anything left.
	if r := f.run("uninstall", "--purge"); r != (result{0, "Working on it.\nPolynet is removed.\n", ""}) {
		t.Errorf("again: %+v", r)
	}
}

func TestPurgeWithoutDaemon(t *testing.T) {
	for config, warning := range map[string]string{
		"":  "Polynet does not answer, so it cannot log out of your tailnets (home, club1). Remove this device from them yourself, in their admin consoles.\n",
		"{": "Polynet does not answer, so it cannot log out of your tailnets. Remove this device from them yourself, in their admin consoles.\n",
		`{"networks": [{"name": "lab", "easytier": {"networkName": "a", "networkSecret": "b", "peers": ["tcp://192.0.2.1:1"], "ipv4": "10.1.1.1/24"}}]}`: "",
	} {
		f := newFakeHost(t)
		others := f.fill()
		if config != "" {
			f.write(f.data.Config, config)
		}
		if r := f.run("uninstall", "--purge"); r.code != 0 || r.stderr != warning {
			t.Errorf("configuration %q: %+v", config, r)
		}
		f.checkPurged(others, true)
	}
}

// TestAnswering checks what the commands that change the service hear from a daemon
// that waits for a valid configuration file: that none answers, and why.
func TestAnswering(t *testing.T) {
	f := newFakeHost(t)
	ipctest.ServeWaiting(t, f.data.Socket, badProblems...)
	f.serviceHost.start = func(ctx context.Context, opts service.Options) (bool, error) {
		version, err := opts.Answering(ctx)
		waits, ok := errors.AsType[*problem.Error](err)
		if version != "" || !ok || !reflect.DeepEqual(waits.Problems, badProblems) {
			t.Errorf("version %q, error %v", version, err)
		}
		return false, nil
	}
	if r := f.run("start"); r.code != 0 {
		t.Errorf("%+v", r)
	}
}

// TestPurgeRefused checks when nothing is deleted.
func TestPurgeRefused(t *testing.T) {
	t.Run("not uninstalled", func(t *testing.T) {
		f := newFakeHost(t)
		others := f.fill()
		f.err = errors.New("process 1 is still there")
		if r := f.run("uninstall", "--purge"); r.code != 1 || !strings.HasSuffix(r.stderr, "\nprocess 1 is still there\n") {
			t.Errorf("%+v", r)
		}
		f.checkPurged(others, false)
	})
	t.Run("another daemon", func(t *testing.T) {
		f := newFakeHost(t)
		others := f.fill()
		f.serve(&ipctest.Backend{StatusFunc: func() ipc.Status { return ipc.Status{} }}, true)
		if r := f.run("uninstall", "--purge"); r.code != 1 || !strings.HasPrefix(r.stderr, "another Polynet daemon is running") {
			t.Errorf("%+v", r)
		}
		f.checkPurged(others, false)
	})
	t.Run("another daemon that waits", func(t *testing.T) {
		f := newFakeHost(t)
		others := f.fill()
		ipctest.ServeWaiting(t, f.data.Socket, badProblems...)
		if r := f.run("uninstall", "--purge"); r.code != 1 || !strings.HasSuffix(r.stderr, service.ErrOtherDaemon.Error()[:len("another Polynet daemon is running, not started by the system")]+
			", so the configuration, the logins and the logs were not deleted; stop it and run this command again\n") {
			t.Errorf("%+v", r)
		}
		f.checkPurged(others, false)
	})
	t.Run("unexpected path", func(t *testing.T) {
		f := newFakeHost(t)
		others := f.fill()
		for _, path := range []string{f.root + "/Support/config.json", "Polynet/config.json", "/config.json", ""} {
			good := f.data
			f.data.Config = path
			if r := f.run("uninstall", "--purge"); r.code != 1 || !strings.Contains(r.stderr, "is not a folder of Polynet's own") {
				t.Errorf("%q: %+v", path, r)
			}
			f.data = good
		}
		f.checkCalls()
		f.checkPurged(others, false)
	})
	t.Run("link", func(t *testing.T) {
		f := newFakeHost(t)
		others := f.fill()
		dir := filepath.Dir(f.data.Log)
		moved := filepath.Join(f.root, "elsewhere/logs")
		if err := os.Rename(dir, moved); err != nil {
			t.Fatal(err)
		}
		filestest.Link(t, moved, dir)
		if r := f.run("uninstall", "--purge"); r.code != 1 || !strings.HasSuffix(r.stderr, dir+" is not a folder, so it was left alone\n") {
			t.Errorf("%+v", r)
		}
		for _, path := range append(others, dir, filepath.Join(moved, "polynet.log")) {
			if _, err := os.Stat(path); err != nil {
				t.Error(err)
			}
		}
		if _, err := os.Stat(filepath.Dir(f.data.Config)); !os.IsNotExist(err) {
			t.Errorf("the other directory: %v", err)
		}
	})
}

// TestDataDirs has the real paths, which it does not touch.
func TestDataDirs(t *testing.T) {
	paths, err := config.DefaultPaths(false)
	if err != nil {
		t.Skip(err)
	}
	dirs, err := dataDirs(paths)
	if err != nil {
		t.Fatal(err)
	}
	if paths.Config == "/Library/Application Support/Polynet/config.json" &&
		!slices.Equal(dirs, []string{"/Library/Application Support/Polynet", "/Library/Logs/Polynet"}) {
		t.Errorf("directories %q", dirs)
	}
	for _, dir := range dirs {
		if strings.Count(dir, string(filepath.Separator)) < 2 {
			t.Errorf("directory %q", dir)
		}
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("the terminal is gone") }

func TestServiceCommandsWithoutTerminal(t *testing.T) {
	f := newFakeHost(t)
	others := f.fill()
	for _, args := range [][]string{{"install"}, {"stop"}, {"start"}, {"uninstall", "--purge"}} {
		if code := f.runTo(brokenWriter{}, brokenWriter{}, args...); code != 0 {
			t.Errorf("%q: exit code %d", args, code)
		}
	}
	f.checkCalls("install "+daemon.Version(), "stop", "start", "uninstall")
	f.checkPurged(others, true)
}
