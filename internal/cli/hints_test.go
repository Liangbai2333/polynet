package cli

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/logs"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
)

// installedService is the options of a command that talks to the installed
// service in the given state, with every file in temporary directories. Until
// its socket is replaced, no daemon answers.
func installedService(t *testing.T, state service.State) (*options, *config.Paths) {
	t.Helper()
	dir := t.TempDir()
	paths := &config.Paths{
		Config: filepath.Join(dir, "etc", "config.json"),
		State:  filepath.Join(dir, "state"),
		Log:    filepath.Join(dir, "log", "polynet.log"),
		Socket: ipctest.SocketPath(t),
	}
	for _, d := range []string{filepath.Dir(paths.Config), filepath.Dir(paths.Log)} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return &options{
		openURL: func(string) error { t.Error("unexpected browser"); return nil },
		paths: func(dev bool) (config.Paths, error) {
			if dev {
				t.Error("asked for the dev paths")
			}
			return *paths, nil
		},
		serviceStatus: func(ctx context.Context) service.State {
			if d, ok := ctx.Deadline(); !ok || time.Until(d) > 2*time.Second {
				t.Error("asking for the state is not bounded by 2 seconds")
			}
			return state
		},
	}, paths
}

// noState makes asking for the service's state a failure.
func noState(t *testing.T, o *options) {
	o.serviceStatus = func(context.Context) service.State {
		t.Error("asked for the service's state")
		return service.Stopped
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

var (
	notInstalledHint = "The Polynet background service is not installed. Run " + sudo("polynet install") + ".\n"
	stoppedHint      = "The Polynet background service is not running. Run " + sudo("polynet start") + ".\n" +
		loginItemsHint
	exitsHint   = "The Polynet background service exits as soon as it starts. Run " + sudo("polynet logs") + " to see why.\n"
	runningHint = "The Polynet background service is running but did not answer. Try again in a few seconds, and run " + sudo("polynet logs") + " to see what it is doing.\n"
	unknownHint = "Cannot connect to the Polynet daemon. Start it with " + sudo("polynet daemon") + ".\n"
	devHint     = "Cannot connect to the Polynet daemon. Start it with 'polynet daemon --dev' and use --dev on client commands.\n"
)

const badConfig = `{"networks": [{"name": "com", "tailscale": {"hostname": "a b"}}]}`

func TestConnectHint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		state  service.State
		config string // "" for no file
		want   string
	}{
		{"not installed", service.NotInstalled, badConfig, notInstalledHint},
		{"stopped", service.Stopped, badConfig, stoppedHint},
		{"failing", service.Failing, "", exitsHint},
		// The daemon itself says so if that is why; see TestWaitingHint.
		{"failing, bad config", service.Failing, badConfig, exitsHint},
		{"running", service.Running, badConfig, runningHint},
		{"unknown", service.Unknown, badConfig, unknownHint},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o, paths := installedService(t, tc.state)
			if tc.config != "" {
				write(t, paths.Config, tc.config)
			}
			r := invoke(t, o, "", "", "status")
			if r.code != 1 || r.out != "" || r.stderr != tc.want {
				t.Errorf("exit code %d, stdout %q, stderr:\n%s\nwant:\n%s", r.code, r.out, r.stderr, tc.want)
			}
		})
	}

	t.Run("dev", func(t *testing.T) {
		o, paths := installedService(t, service.Stopped)
		noState(t, o)
		o.paths = func(dev bool) (config.Paths, error) { return *paths, nil }
		if r := invoke(t, o, "", "", "--dev", "status"); r.code != 1 || r.stderr != devHint {
			t.Errorf("exit code %d, stderr %q", r.code, r.stderr)
		}
	})

	t.Run("socket", func(t *testing.T) {
		o, _ := installedService(t, service.Stopped)
		noState(t, o)
		path := ipctest.SocketPath(t)
		for _, args := range [][]string{{"status"}, {"--dev", "status"}} {
			want := "Cannot connect to the Polynet daemon at " + path + ".\n"
			if r := invoke(t, o, path, "", args...); r.code != 1 || r.stderr != want {
				t.Errorf("%q: exit code %d, stderr %q", args, r.code, r.stderr)
			}
		}
	})

	// Commands with a stream get the same hint.
	t.Run("login", func(t *testing.T) {
		o, _ := installedService(t, service.NotInstalled)
		if r := invoke(t, o, "", "", "login", "home"); r.code != 1 || r.stderr != notInstalledHint {
			t.Errorf("exit code %d, stderr %q", r.code, r.stderr)
		}
	})
}

// badProblems are what is wrong with badConfig, and waitingText what the commands
// say about that, with CONFIG for " " and the path of the file, if it is known.
var badProblems = []problem.Problem{
	{Code: problem.InvalidConfig, Params: map[string]string{"field": "networks[0].name", "reason": problem.ReasonReservedName}},
	{Code: problem.InvalidConfig, Params: map[string]string{"field": "networks[0].tailscale.hostname", "reason": problem.ReasonInvalid}},
}

const waitingText = "Polynet cannot start, because its configuration fileCONFIG has errors:\n" +
	"Invalid configuration at networks[0].name: a network cannot have this name, because it is a public top-level domain, like com or work, or has a special meaning, like local; choose another name\n" +
	"Invalid configuration at networks[0].tailscale.hostname: invalid value\n" +
	"Once the file is fixed, Polynet starts by itself within a few seconds.\n"

// TestWaitingHint has a daemon that waits until its configuration file is valid.
// Every command says so, also one that has settings itself.
func TestWaitingHint(t *testing.T) {
	o, paths := installedService(t, service.Running)
	noState(t, o)
	ipctest.ServeWaiting(t, paths.Socket, badProblems...)
	want := strings.ReplaceAll(waitingText, "CONFIG", " "+paths.Config)
	for _, command := range []string{"status", "net list", "net add home --type tailscale", "net remove home", "login home", "logout home",
		"pause home", "resume home", "inbound home on", "resolve nas", "reload"} {
		if r := invoke(t, o, "", "", strings.Fields(command)...); r != (result{1, "", want}) {
			t.Errorf("%s: exit code %d, stdout %q, stderr:\n%s\nwant:\n%s", command, r.code, r.out, r.stderr, want)
		}
	}
	if r := invoke(t, o, "", "", "version"); r != (result{1, "Client: " + daemon.Version() + "\n", want}) {
		t.Errorf("version: %+v", r)
	}

	// Problems are JSON with --json, like those of the API.
	r := invoke(t, o, "", "", "status", "--json")
	lines := strings.Split(strings.TrimSuffix(r.stderr, "\n"), "\n")
	var p pb.Problem
	if r.code != 1 || r.out != "" || len(lines) != 4 || protojson.Unmarshal([]byte(lines[1]), &p) != nil || p.Code != "invalid_config" || p.Params["field"] != "networks[0].name" {
		t.Errorf("--json: exit code %d, stderr:\n%s", r.code, r.stderr)
	}

	// Nobody knows where another daemon has its file.
	if r := invoke(t, o, paths.Socket, "", "status"); r != (result{1, "", strings.ReplaceAll(waitingText, "CONFIG", "")}) {
		t.Errorf("--socket: %+v", r)
	}
}

// TestWrongSettings: the same problems about what the user has typed are no reason
// to look at the file.
func TestWrongSettings(t *testing.T) {
	path := serve(t, &ipctest.Backend{AddFunc: func(config.Network) error { return &problem.Error{Problems: badProblems[:1]} }})
	r := invoke(t, &options{}, path, "", "net", "add", "com", "--type", "tailscale")
	if want := strings.Split(waitingText, "\n")[1] + "\n"; r != (result{1, "", want}) {
		t.Errorf("%+v, want %q", r, want)
	}
}

// TestLogsWaiting: the log of a daemon that waits is only in the file.
func TestLogsWaiting(t *testing.T) {
	o, paths := installedService(t, service.Running)
	noState(t, o)
	ipctest.ServeWaiting(t, paths.Socket, badProblems...)
	writeLog(t, paths.Log, 3)
	hint := strings.ReplaceAll(waitingText, "CONFIG", " "+paths.Config)
	if r := invoke(t, o, "", "", "logs"); r.code != 0 || r.stderr != "" || !strings.Contains(r.out, "entry 2") {
		t.Errorf("logs: %+v", r)
	}
	want := "The Polynet daemon has not started yet, so new entries cannot be followed.\n" + hint
	if r := invoke(t, o, "", "", "logs", "-f"); r.code != 1 || r.stderr != want || !strings.Contains(r.out, "entry 2") {
		t.Errorf("logs -f: %+v, want %s", r, want)
	}
	filestest.Unreadable(t, paths.Log)
	want = "Cannot read the log file " + paths.Log + ". Reading it needs " + rootWithSudo(": run this command with ") + ".\n" + hint
	if r := invoke(t, o, "", "", "logs"); r != (result{1, "", want}) {
		t.Errorf("unreadable: %+v, want %s", r, want)
	}
}

func TestVersionWarning(t *testing.T) {
	const other = "v0.0.1-other\x1b[31m\nforged"
	warning := "Warning: the Polynet background service is version " + `v0.0.1-other\x1b[31m\nforged` +
		", but this command is version " + daemon.Version() + ". To update the service, run " + sudo("polynet install") + ".\n"
	commands := []string{"status", "net list", "login home", "version"}
	for _, version := range []string{other, daemon.Version()} {
		o, paths := installedService(t, service.Running)
		paths.Socket = serve(t, &ipctest.Backend{
			StatusFunc: func() ipc.Status {
				s := status()
				s.Version = version
				return s
			},
			SubscribeFunc: func() (<-chan struct{}, func()) { return nil, func() {} },
			LoginFunc:     func(string, string) error { return nil },
		})
		want := ""
		if version == other {
			want = warning
		}
		for _, command := range commands {
			for _, args := range [][]string{strings.Fields(command), append(strings.Fields(command), "--json")} {
				r := invoke(t, o, "", "", args...)
				if r.code != 0 || r.stderr != want {
					t.Errorf("%q with version %q: exit code %d, stderr:\n%q\nwant\n%q", args, version, r.code, r.stderr, want)
				}
				if strings.Contains(r.out, "Warning") {
					t.Errorf("%q: warning on stdout", args)
				}
				if !slices.Contains(args, "--json") {
					continue
				}
				for line := range strings.Lines(r.out) {
					var v structpb.Struct
					if protojson.Unmarshal([]byte(line), &v) != nil {
						t.Errorf("%q: not JSON: %s", args, line)
					}
				}
			}
		}

		if version != other {
			continue
		}
		// Not for a daemon that --socket or --dev names.
		if r := invoke(t, o, paths.Socket, "", "status"); r.code != 0 || r.stderr != "" {
			t.Errorf("--socket: exit code %d, stderr %q", r.code, r.stderr)
		}
		o.paths = func(bool) (config.Paths, error) { return *paths, nil }
		noState(t, o)
		for _, command := range commands {
			if r := invoke(t, o, "", "", append([]string{"--dev"}, strings.Fields(command)...)...); r.code != 0 || r.stderr != "" {
				t.Errorf("--dev %s: exit code %d, stderr %q", command, r.code, r.stderr)
			}
		}
	}
}

// TestVersionWarningOrder: only a service that is older gets an update.
func TestVersionWarningOrder(t *testing.T) {
	var (
		asRoot  = "To update the service, run " + sudo("polynet install") + "."
		noSudo  = "To update the service, run 'polynet install'; if that does not work, run " + sudo("polynet install") + "."
		replace = "This command is older; replace it with the newer version."
	)
	for _, tt := range []struct {
		running, own string
		signed       bool
		want         string
	}{
		{v1, v2, true, noSudo},
		{v1, v2, false, asRoot},
		{v3, v2, true, replace},
		{v3, v2, false, replace},
		// These cannot be compared.
		{"(devel) abc", v2, true, asRoot},
		{v2, "(devel) abc", false, asRoot},
		{v2, v2 + "+dirty", true, asRoot},
	} {
		want := "Warning: the Polynet background service is version " + tt.running + ", but this command is version " + tt.own + ". " + tt.want
		if got := versionWarning(tt.running, tt.own, tt.signed); got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}

	program := filepath.Join(t.TempDir(), "polynet")
	if signed(program) {
		t.Error("a signature of nothing")
	}
	write(t, program, "")
	if signed(program) {
		t.Error("a signature that is not there")
	}
	write(t, program+".sig", "")
	if !signed(program) {
		t.Error("no signature")
	}
}

// writeLog fills the log at path with n entries and returns them.
func writeLog(t *testing.T, path string, n int) []ipc.LogEntry {
	t.Helper()
	l, err := logs.Open(logs.Options{Path: path, Recent: n})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	for i := range n {
		l.Logger().Warn("entry "+strconv.Itoa(i), "network", "home", "detail", "two words\x1b")
	}
	var es []ipc.LogEntry
	for _, e := range l.Recent(n) {
		es = append(es, ipc.LogEntry(e))
	}
	return es
}

// TestLogsWithoutDaemon checks that logs shows the file as it shows what the
// daemon sends.
func TestLogsWithoutDaemon(t *testing.T) {
	o, paths := installedService(t, service.Stopped)
	o.location = time.FixedZone("test", -8*60*60)
	entries := writeLog(t, paths.Log, 250)
	daemonSocket := serve(t, &ipctest.Backend{LogsFunc: func(n int, _ bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
		return entries[max(len(entries)-n, 0):], nil, func() {}
	}})

	for _, args := range [][]string{{"logs"}, {"logs", "-n", "3"}, {"logs", "-n", "0"}, {"logs", "-n", "500"}} {
		want := invoke(t, o, daemonSocket, "", args...)
		r := invoke(t, o, "", "", args...)
		if r.code != 0 || r.stderr != "" || r.out != want.out || want.code != 0 || want.out == "" {
			t.Errorf("%q: exit code %d, stderr %q, output:\n%s\nwith the daemon:\n%s", args, r.code, r.stderr, r.out, want.out)
		}
	}
	r := invoke(t, o, "", "", "logs", "-n", "2", "--json")
	var res pb.ReadLogsResponse
	if r.code != 0 || protojson.Unmarshal([]byte(r.out), &res) != nil || len(res.Entries) != 2 ||
		res.Entries[1].Message != "entry 249" || res.Entries[1].Level != "WARN" || res.Entries[1].Attrs["detail"] != "two words\x1b" ||
		!res.Entries[1].Time.AsTime().Equal(entries[249].Time.Truncate(time.Millisecond)) {
		t.Errorf("--json: exit code %d: %s", r.code, r.out)
	}
}

func TestLogsLimit(t *testing.T) {
	o, paths := installedService(t, service.Stopped)
	writeLog(t, paths.Log, maxLogLines+5)
	r := invoke(t, o, "", "", "logs", "-n", "20000")
	if n := strings.Count(r.out, "\n"); r.code != 0 || n != maxLogLines {
		t.Errorf("exit code %d, %d lines", r.code, n)
	}
	// Past one message, --json sends several, like the daemon.
	r = invoke(t, o, "", "", "logs", "-n", "150", "--json")
	if n := strings.Count(r.out, "\n"); r.code != 0 || n != 2 {
		t.Errorf("--json: exit code %d, %d messages", r.code, n)
	}
}

func TestLogsFollowWithoutDaemon(t *testing.T) {
	for _, tc := range []struct {
		state service.State
		dev   bool
		want  string
	}{
		{service.Stopped, false, "The Polynet daemon is not running, so new entries cannot be followed.\n" + stoppedHint},
		{service.Running, false, "The Polynet daemon is not answering, so new entries cannot be followed.\n" + runningHint},
		{service.Unknown, true, "The Polynet daemon is not running, so new entries cannot be followed.\n" + devHint},
	} {
		o, paths := installedService(t, tc.state)
		writeLog(t, paths.Log, 3)
		args := []string{"logs", "-f"}
		if tc.dev {
			noState(t, o)
			o.paths = func(dev bool) (config.Paths, error) {
				if !dev {
					t.Error("asked for the system's paths")
				}
				return *paths, nil
			}
			args = append(args, "--dev")
		}
		r := invoke(t, o, "", "", args...)
		if r.code != 1 || r.stderr != tc.want || strings.Count(r.out, "\n") != 3 || !strings.Contains(r.out, "entry 2") {
			t.Errorf("%v: exit code %d, output:\n%s\nstderr:\n%s\nwant:\n%s", tc.state, r.code, r.out, r.stderr, tc.want)
		}
	}
}

func TestLogsUnreadable(t *testing.T) {
	o, paths := installedService(t, service.NotInstalled)
	r := invoke(t, o, "", "", "logs")
	want := "There is no log file at " + paths.Log + ".\n" + notInstalledHint
	if r.code != 1 || r.out != "" || r.stderr != want {
		t.Errorf("no file: exit code %d, stderr %q", r.code, r.stderr)
	}

	writeLog(t, paths.Log, 1)
	filestest.Unreadable(t, paths.Log)
	for _, args := range [][]string{{"logs"}, {"logs", "-f"}} {
		r = invoke(t, o, "", "", args...)
		want = "Cannot read the log file " + paths.Log + ". Reading it needs " + rootWithSudo(": run this command with ") + ".\n" + notInstalledHint
		if r.code != 1 || r.out != "" || r.stderr != want {
			t.Errorf("%q, no permission: exit code %d, stderr %q", args, r.code, r.stderr)
		}
	}
}

func TestLogsCrashOutput(t *testing.T) {
	o, paths := installedService(t, service.Failing)
	writeLog(t, paths.Log, 1)
	current, previous := logs.CrashFiles(paths.Log)
	o.location = time.FixedZone("test", -8*60*60)
	const (
		said = "The daemon has crashed. What it printed then is in "
		at   = " (2026-12-24T16:00:00-08:00)"
	)
	for _, tc := range []struct {
		current, previous, want string
	}{
		{"", "", ""},
		{"panic", "", said + current + at + ".\n"},
		{"", "panic", said + previous + at + ".\n"},
		{"panic", "panic", said + current + at + " and " + previous + at + ".\n"},
	} {
		write(t, current, tc.current)
		write(t, previous, tc.previous)
		for _, path := range []string{current, previous} {
			if err := os.Chtimes(path, time.Time{}, time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)); err != nil {
				t.Fatal(err)
			}
		}
		if r := invoke(t, o, "", "", "logs"); r.code != 0 || r.stderr != tc.want || r.out == "" {
			t.Errorf("%q, %q: exit code %d, stderr %q, want %q", tc.current, tc.previous, r.code, r.stderr, tc.want)
		}
	}
	// It comes last.
	if r := invoke(t, o, "", "", "logs", "-f"); !strings.HasSuffix(r.stderr, said+current+at+" and "+previous+at+".\n") {
		t.Errorf("-f: stderr %q", r.stderr)
	}
}

// TestLogsNotFromFile checks the cases in which the log file is not read.
func TestLogsNotFromFile(t *testing.T) {
	o, paths := installedService(t, service.Running)
	writeLog(t, paths.Log, 3)

	// --socket names a daemon whose log is not known.
	r := invoke(t, o, ipctest.SocketPath(t), "", "logs")
	if r.code != 1 || r.out != "" || !strings.HasPrefix(r.stderr, "Cannot connect to the Polynet daemon at ") {
		t.Errorf("--socket: exit code %d, output %q, stderr %q", r.code, r.out, r.stderr)
	}

	// A connection that breaks after entries have come is not started over
	// from the file.
	paths.Socket = (&fakeDaemon{
		entries: []*pb.LogEntry{{Message: "from the daemon", Level: slog.LevelInfo.String()}},
		logsErr: connect.NewError(connect.CodeUnavailable, "gone"),
	}).serve(t)
	r = invoke(t, o, "", "", "logs")
	if r.code != 1 || strings.Count(r.out, "\n") != 1 || !strings.Contains(r.out, "from the daemon") {
		t.Errorf("broken stream: exit code %d, output %q, stderr %q", r.code, r.out, r.stderr)
	}

	// Another error from the daemon is shown as it is.
	paths.Socket = (&fakeDaemon{logsErr: connect.NewError(connect.CodePermissionDenied, "no")}).serve(t)
	if r = invoke(t, o, "", "", "logs"); r.code != 1 || strings.Contains(r.out, "entry") || !strings.Contains(r.stderr, "no") {
		t.Errorf("error: exit code %d, output %q, stderr %q", r.code, r.out, r.stderr)
	}
}
