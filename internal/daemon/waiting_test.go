package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/core"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
)

const (
	// A name that cannot be, and a setting that does not exist.
	twoMistakes = `{"networks": [{"name": "com", "tailscale": {"hostnme": "a"}}]}`
	oneMistake  = `{"networks": [{"name": "com", "tailscale": {}}]}`
	noMistake   = `{"networks": [{"name": "home", "tailscale": {"controlUrl": "http://127.0.0.1:1"}}]}`
)

// lookOften has daemons look at their configuration files more often until the test
// ends.
func lookOften(t *testing.T) {
	old := configInterval
	t.Cleanup(func() { configInterval = old }) // after those of the daemons
	configInterval = 20 * time.Millisecond
}

// mistakes are the problems that the daemon has with its configuration file, as
// "field: reason".
func mistakes(err error) (out []string) {
	for _, p := range ipc.ConfigProblems(err) {
		out = append(out, p.Params["field"]+": "+p.Params["reason"])
	}
	return out
}

// waitMistakes waits until the daemon says that these are the mistakes in its
// configuration file.
func (r *running) waitMistakes(want ...string) {
	r.t.Helper()
	c := r.client()
	for began := time.Now(); ; time.Sleep(5 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := c.GetStatus(ctx, &pb.GetStatusRequest{})
		cancel()
		if slices.Equal(mistakes(err), want) {
			return
		}
		select {
		case err := <-r.done:
			r.done <- err
			r.t.Fatalf("the daemon stopped: %v\n%s", err, r.stderr)
		default:
		}
		if time.Since(began) > 30*time.Second {
			r.t.Fatalf("GetStatus says %v, want the mistakes %q", err, want)
		}
	}
}

// replaceConfig puts another file in the place of the configuration file, as most
// editors do.
func replaceConfig(t *testing.T, paths config.Paths, content string) {
	t.Helper()
	writeConfig(t, paths.Config+".new", content)
	if err := os.Rename(paths.Config+".new", paths.Config); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidConfig(t *testing.T) {
	const secret = "daemon-test-secret-81c2"
	for _, tt := range []struct {
		content string
		want    []string
		detail  string
	}{
		{
			`{"networks": [{"name": "com", "tailscale": {}}, {"name": "lab", "easytier": {"networkName": "n", "networkSecret": "` + secret + `", "peers": ["ws://x:1"], "ipv4": "10.0.0.1/32"}}]}`,
			[]string{"networks[0].name: reserved_name", "networks[1].easytier.peers[0]: invalid", "networks[1].easytier.ipv4: invalid"}, "",
		},
		{
			"{\"networks\": [{\"name\": \"lab\", \"easytier\": {\"networkSecret\": " + secret + "}}]}",
			[]string{": syntax"}, "line 1, column",
		},
	} {
		paths := testPaths(t)
		writeFirstConfig(t, paths, tt.content)
		r := launch(t, paths, Options{})
		r.waitMistakes(tt.want...)
		_, err := r.client().GetStatus(t.Context(), &pb.GetStatusRequest{})
		ps := ipc.ConfigProblems(err)
		if !strings.Contains(ps[0].Params["detail"], tt.detail) {
			t.Errorf("problems %v lack %q", ps, tt.detail)
		}
		for _, p := range ps {
			if strings.Contains(p.String(), secret) {
				t.Errorf("%v contains the secret", p)
			}
		}
		if err := r.stop(); err != nil {
			t.Errorf("Run: %v", err)
		}
		if socketThere(paths.Socket) {
			t.Error("there is a socket after stopping")
		}
		log := readLog(t, paths)
		if strings.Contains(log, secret) || strings.Contains(r.stderr.String(), secret) {
			t.Errorf("the secret is in the log:\n%s", log)
		}
		for _, want := range append(tt.want, paths.Config, "polynet daemon stopped") {
			if !strings.Contains(log, strings.TrimPrefix(want, ":")) {
				t.Errorf("no %q in the log:\n%s", want, log)
			}
		}
	}
}

// TestWaitForConfig corrects one mistake after the other. Until none is left,
// nothing is started, and then everything is, once.
func TestWaitForConfig(t *testing.T) {
	lookOften(t)
	paths := testPaths(t)
	writeFirstConfig(t, paths, twoMistakes)
	var valid atomic.Bool
	var opened, ready atomic.Int32
	dev := newFakeTUN()
	r := launch(t, paths, Options{root: asRoot, Ready: func() { ready.Add(1) }, OpenTUN: func(cfg *config.Config, _ *slog.Logger) (core.TUN, error) {
		opened.Add(1)
		if !valid.Load() || len(cfg.Networks) != 1 || cfg.Networks[0].Name != "home" {
			t.Errorf("opened a TUN for %+v", cfg)
		}
		if socketThere(paths.Socket) {
			t.Error("the API that only says what is wrong is still there")
		}
		return dev, nil
	}})
	r.waitMistakes("networks[0].tailscale.hostnme: unknown_field", "networks[0].name: reserved_name")
	if n := ready.Load(); n != 1 {
		t.Errorf("while it waits, it was ready %d times", n)
	}
	replaceConfig(t, paths, oneMistake)
	r.waitMistakes("networks[0].name: reserved_name")
	// In place, which is the same file.
	writeConfig(t, paths.Config, twoMistakes)
	r.waitMistakes("networks[0].tailscale.hostnme: unknown_field", "networks[0].name: reserved_name")
	if _, err := acquireLock(filepath.Join(paths.State, lockName)); err == nil {
		t.Error("another daemon could start")
	}
	entries, err := os.ReadDir(paths.State)
	if err != nil || len(entries) != 1 || entries[0].Name() != lockName {
		t.Errorf("in the state directory: %v, %v", entries, err)
	}
	if n := opened.Load(); n != 0 {
		t.Errorf("opened %d TUNs", n)
	}

	valid.Store(true)
	replaceConfig(t, paths, noMistake)
	r.waitReady()
	if s := status(t, r.client()); len(s.Networks) != 1 || s.Networks[0].Name != "home" || !s.Forwarding.Enabled {
		t.Errorf("status %v", s)
	}
	if opened.Load() != 1 || ready.Load() != 1 {
		t.Errorf("opened %d TUNs, and it was ready %d times", opened.Load(), ready.Load())
	}
	if err := r.stop(); err != nil {
		t.Error(err)
	}
	if !dev.isClosed() || socketThere(paths.Socket) {
		t.Error("the TUN is still open, or the socket still there")
	}
	// Each time only once.
	if log := readLog(t, paths); strings.Count(log, "waiting for a valid configuration file") != 3 {
		t.Errorf("log:\n%s", log)
	}
}

// TestConfigGone: without a file there are no networks, as always.
func TestConfigGone(t *testing.T) {
	lookOften(t)
	paths := testPaths(t)
	writeFirstConfig(t, paths, oneMistake)
	r := launch(t, paths, Options{})
	r.waitMistakes("networks[0].name: reserved_name")
	if err := os.Remove(paths.Config); err != nil {
		t.Fatal(err)
	}
	r.waitReady()
	if s := status(t, r.client()); len(s.Networks) != 0 {
		t.Errorf("networks %v", s.Networks)
	}
}

// TestConfigUnreadable: with another error than mistakes in the file, the daemon
// ends, and the system starts it again.
func TestConfigUnreadable(t *testing.T) {
	lookOften(t)
	paths := testPaths(t)
	writeFirstConfig(t, paths, oneMistake)
	r := launch(t, paths, Options{})
	r.waitMistakes("networks[0].name: reserved_name")
	if err := errors.Join(os.Remove(paths.Config), os.Mkdir(paths.Config, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := r.wait(); err == nil || !strings.Contains(err.Error(), "reading the configuration file") {
		t.Errorf("Run: %v", err)
	}
	if socketThere(paths.Socket) {
		t.Error("there is a socket after stopping")
	}
	if log := readLog(t, paths); !strings.Contains(log, "cannot start") {
		t.Errorf("log:\n%s", log)
	}
	// The lock is released.
	if err := os.Remove(paths.Config); err != nil {
		t.Fatal(err)
	}
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Error(err)
	}
}

// TestStopWaiting: it does not take until the next look at the file.
func TestStopWaiting(t *testing.T) {
	old := configInterval
	t.Cleanup(func() { configInterval = old })
	configInterval = time.Hour
	paths := testPaths(t)
	writeFirstConfig(t, paths, oneMistake)
	r := launch(t, paths, Options{trace: func(step string) { t.Errorf("step %q", step) }})
	r.waitMistakes("networks[0].name: reserved_name")
	stream, err := r.client().WatchStatus(t.Context(), &pb.WatchStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	began := time.Now()
	if err := r.stop(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("stopping took %v", took)
	}
	if socketThere(paths.Socket) {
		t.Error("there is a socket after stopping")
	}
}

// TestWaitingStderr: a daemon in a terminal says there why nothing happens, once.
func TestWaitingStderr(t *testing.T) {
	for _, dev := range []bool{true, false} {
		paths := testPaths(t) // on Windows, the folders belong to somebody else in dev mode
		writeFirstConfig(t, paths, oneMistake)
		var stderr syncBuffer
		ctx, cancel := context.WithCancel(t.Context())
		if err := Run(ctx, Options{Dev: dev, paths: &paths, root: asRoot, Stderr: &stderr, Ready: cancel}); err != nil {
			t.Error(err)
		}
		if n := strings.Count(stderr.String(), "networks[0].name: reserved_name"); n != 1 {
			t.Errorf("dev %t: it says %d times what is wrong:\n%s", dev, n, stderr.String())
		}
	}
}

// TestWatched goes through what editors do between two looks at the file.
func TestWatched(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	put := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := func(when time.Time) {
		t.Helper()
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	hour := time.Now().Truncate(time.Hour)
	put(path, "one")
	at(hour)
	w := watch(path)
	for _, tt := range []struct {
		name   string
		change func()
		want   bool
	}{
		{"nothing", func() {}, false},
		{"emptied", func() { put(path, "") }, false},
		{"written", func() { put(path, "two"); at(hour) }, false},
		{"which is as before", func() {}, false},
		{"another time", func() { at(hour.Add(time.Second)) }, false},
		{"settled", func() {}, true},
		{"read", func() {}, false},
		{"another size", func() { put(path, "three"); at(hour.Add(time.Second)) }, false},
		{"settled", func() {}, true},
		{"another file", func() {
			put(path+".new", "seven")
			if err := os.Rename(path+".new", path); err != nil {
				t.Fatal(err)
			}
			at(hour.Add(time.Second))
		}, false},
		{"settled", func() {}, true},
		{"gone", func() { os.Remove(path) }, false},
		{"there again", func() { put(path, "eight"); at(hour) }, false},
		{"gone again", func() { os.Remove(path) }, false},
		{"for good", func() {}, true},
		{"still", func() {}, false},
		{"a directory", func() { os.Mkdir(path, 0o700) }, false},
		{"settled", func() {}, true},
	} {
		tt.change()
		if got := w.changed(); got != tt.want {
			t.Errorf("%s: changed is %t", tt.name, got)
		}
	}
}

// TestWaitCleansDNS has the service wait after a daemon that was killed. What that
// left in the DNS settings goes, once. That can take a while, and the daemon answers
// meanwhile, but does not start: it would lose its own settings.
func TestWaitCleansDNS(t *testing.T) {
	lookOften(t)
	for _, failure := range []error{nil, errors.New("access denied")} {
		paths := testPaths(t)
		writeFirstConfig(t, paths, oneMistake)
		release := make(chan struct{})
		var cleaned, opened atomic.Int32
		dev := newFakeTUN()
		r := launch(t, paths, Options{
			root: asRoot, service: func() bool { return true }, cleanUp: func() error { return nil },
			cleanDNS: func() error {
				cleaned.Add(1)
				<-release
				return failure
			},
			OpenTUN: func(*config.Config, *slog.Logger) (core.TUN, error) {
				opened.Add(1)
				return dev, nil
			},
		})
		r.waitMistakes("networks[0].name: reserved_name")
		replaceConfig(t, paths, twoMistakes)
		r.waitMistakes("networks[0].tailscale.hostnme: unknown_field", "networks[0].name: reserved_name")
		replaceConfig(t, paths, noMistake)
		for began := time.Now(); socketThere(paths.Socket); time.Sleep(5 * time.Millisecond) {
			if time.Since(began) > 30*time.Second {
				t.Fatal("it does not see that the file is right")
			}
		}
		time.Sleep(100 * time.Millisecond)
		if n := opened.Load(); n != 0 {
			t.Error("it started while the DNS settings were being cleaned")
		}
		close(release)
		r.waitReady()
		if cleaned.Load() != 1 || opened.Load() != 1 {
			t.Errorf("cleaned %d times, and opened %d TUNs", cleaned.Load(), opened.Load())
		}
		if err := r.stop(); err != nil {
			t.Error(err)
		}
		if log := readLog(t, paths); strings.Contains(log, "access denied") != (failure != nil) {
			t.Errorf("with the error %v, the log is\n%s", failure, log)
		}
	}
}

// TestStopWhileCleaning: whoever stops the daemon does not wait for that. Its process
// ends, and there is nothing left that could start.
func TestStopWhileCleaning(t *testing.T) {
	paths := testPaths(t)
	writeFirstConfig(t, paths, oneMistake)
	release := make(chan struct{})
	defer close(release)
	r := launch(t, paths, Options{service: func() bool { return true }, cleanDNS: func() error { <-release; return nil }})
	r.waitMistakes("networks[0].name: reserved_name")
	began := time.Now()
	if err := r.stop(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("stopping took %v", took)
	}
}

// TestDNSLeftAlone: only the service cleans up, and only if it has to wait. The start
// itself takes over what is there.
func TestDNSLeftAlone(t *testing.T) {
	never := func() error { t.Error("cleaned the DNS settings"); return nil }
	for _, dev := range []bool{true, false} {
		paths := testPaths(t)
		writeFirstConfig(t, paths, oneMistake)
		ctx, cancel := context.WithCancel(t.Context())
		// By the time that it stops, cleaning would have begun.
		if err := Run(ctx, Options{Dev: dev, paths: &paths, root: asRoot, Stderr: new(syncBuffer), cleanDNS: never, Ready: func() {
			time.AfterFunc(50*time.Millisecond, cancel)
		}}); err != nil {
			t.Error(err)
		}
	}
	paths := testPaths(t)
	r := start(t, paths, Options{service: func() bool { return true }, cleanUp: func() error { return nil }, cleanDNS: never})
	if err := r.stop(); err != nil {
		t.Error(err)
	}
}
