//go:build systest

package service

// System test: the real launchd and the real paths. Run it only in a
// disposable macOS VM without Polynet, as root and with POLYNET_SYSTEST=1:
//
//	go test -c -tags systest -o service.systest ./internal/service
//	sudo POLYNET_SYSTEST=1 ./service.systest -test.v -test.run TestSystem
//
// It takes about five minutes. The versions of the program are copies of
// this test binary with a line at the end that says the version and what its
// daemon does. macOS runs a program that has more at the end than what is
// signed (tried on macOS 27.0.1).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// systemSocket is where the daemons of this test answer with their version.
const systemSocket = "/var/run/polynet-service-systest.sock"

var systemMark = regexp.MustCompile(`\npolynet-systest version=(\S+) daemon=(\S+)\n$`)

func init() { actors = append(actors, systemActor) }

// systemActor is the program that the system test installs.
func systemActor() {
	if len(os.Args) != 2 || os.Args[1] != "version" && os.Args[1] != "daemon" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	f, err := os.Open(exe)
	if err != nil {
		panic(err)
	}
	if _, err := f.Seek(-200, io.SeekEnd); err != nil {
		panic(err)
	}
	end, err := io.ReadAll(f)
	if err != nil {
		panic(err)
	}
	f.Close()
	mark := systemMark.FindSubmatch(end)
	if mark == nil {
		return
	}
	version, behavior := string(mark[1]), string(mark[2])
	if os.Args[1] == "version" {
		fmt.Println("Client:", version)
		os.Exit(0)
	}

	switch behavior {
	case "exits":
		os.Exit(1)
	case "silent":
		time.Sleep(time.Hour) // SIGTERM ends it; select{} would be a deadlock
	case "stuck":
		signal.Ignore(syscall.SIGTERM)
	case "slow":
		// Like a daemon that takes a while to leave its networks.
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		go func() {
			<-term
			os.Remove(systemSocket)
			time.Sleep(3 * time.Second)
			os.Exit(0)
		}()
	}
	os.Remove(systemSocket)
	l, err := net.Listen("unix", systemSocket)
	if err != nil {
		panic(err)
	}
	if behavior == "brief" {
		time.AfterFunc(time.Second, func() { os.Exit(1) })
	}
	for {
		conn, err := l.Accept()
		if err != nil {
			panic(err)
		}
		io.WriteString(conn, version)
		conn.Close()
	}
}

func systemAnswering(ctx context.Context) (string, error) {
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", systemSocket)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(time.Second))
	version, err := io.ReadAll(conn)
	if err == nil && len(version) == 0 {
		err = errors.New("no answer")
	}
	return string(version), err
}

type system struct {
	t      *testing.T
	dir    string // for downloads
	opts   Options
	before map[string][]string // the directories that Install writes to
}

// systemDirs are listed to see what is left behind.
var systemDirs = []string{filepath.Dir(plistPath), filepath.Dir(programPath), filepath.Dir(commandPath)}

func newSystem(t *testing.T) *system {
	t.Helper()
	if os.Getenv("POLYNET_SYSTEST") != "1" || os.Geteuid() != 0 {
		t.Skip("requires POLYNET_SYSTEST=1 and root in a disposable VM")
	}
	// Before anything else: this must not touch an installed Polynet.
	for _, path := range []string{plistPath, programPath, commandPath, systemSocket} {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s is there already (%v); this test needs a computer without Polynet", path, err)
		}
	}
	if code, out, err := runLaunchctl(t.Context(), "print", "system/"+label); err != nil || code != exitNotFound {
		t.Fatalf("launchd has the service already: exit code %d, %v: %s", code, err, out)
	}
	s := &system{t: t, dir: t.TempDir(), before: map[string][]string{}}
	s.opts = Options{Answering: systemAnswering, Progress: func(line string) { t.Log("  " + line) }}
	for _, dir := range systemDirs {
		s.before[dir] = s.names(dir)
	}
	t.Cleanup(func() {
		// Only does something if the test failed.
		if _, err := Uninstall(context.Background(), s.opts); err != nil {
			t.Errorf("cleaning up: %v", err)
		}
		os.Remove(systemSocket)
		for _, dir := range systemDirs {
			if s.before[dir] == nil {
				os.Remove(dir) // if it is empty
			}
		}
	})
	return s
}

// names returns what is in dir, nil if there is no such directory.
func (s *system) names(dir string) []string {
	s.t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		s.t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// checkNothingLeft checks that everything is as it was, except that empty
// directories may be new.
func (s *system) checkNothingLeft() {
	s.t.Helper()
	for _, dir := range systemDirs {
		if got := s.names(dir); len(got) != len(s.before[dir]) || !slices.Equal(got, s.before[dir]) && len(got) > 0 {
			s.t.Errorf("%s has %q, had %q", dir, got, s.before[dir])
		}
	}
	if pids, err := daemons(programPath, 1, 0); err != nil || len(pids) > 0 {
		s.t.Errorf("daemons %v, %v", pids, err)
	}
	if got := Status(s.t.Context()); got != NotInstalled {
		s.t.Errorf("the service is %v", got)
	}
}

// download makes a version of the program and returns its path.
func (s *system) download(version, behavior string) string {
	s.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		s.t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		s.t.Fatal(err)
	}
	path := filepath.Join(s.dir, "polynet-"+version)
	program = fmt.Appendf(program, "\npolynet-systest version=%s daemon=%s\n", version, behavior)
	if err := os.WriteFile(path, program, 0o755); err != nil {
		s.t.Fatal(err)
	}
	return path
}

func (s *system) install(version, behavior string) (Installed, error) {
	s.t.Helper()
	path := s.download(version, behavior)
	start := time.Now()
	res, err := Install(s.t.Context(), path, version, s.opts)
	s.t.Logf("installing %s, whose daemon is %s: %.1f s, %+v, %v", version, behavior, time.Since(start).Seconds(), res, err)
	return res, err
}

func (s *system) mustInstall(version, behavior string) {
	s.t.Helper()
	res, err := s.install(version, behavior)
	if err != nil || res.Unchanged || res.NoCommand != nil {
		s.t.Fatalf("installing %s: %+v, %v", version, res, err)
	}
	s.checkRuns(version)
}

// checkRuns checks that version is installed as it should be, and runs. It
// returns its process.
func (s *system) checkRuns(version string) int {
	s.t.Helper()
	if got, err := systemAnswering(s.t.Context()); got != version {
		s.t.Errorf("version %q answers (%v), want %s", got, err, version)
	}
	if got := Status(s.t.Context()); got != Running {
		s.t.Errorf("the service is %v", got)
	}
	want, err := os.ReadFile(filepath.Join(s.dir, "polynet-"+version))
	if err != nil {
		s.t.Fatal(err)
	}
	if got, err := os.ReadFile(programPath); err != nil || !bytes.Equal(got, want) {
		s.t.Errorf("the installed program is not version %s: %v", version, err)
	}
	if got, err := os.ReadFile(plistPath); err != nil || !bytes.Equal(got, plistContent(programPath)) {
		s.t.Errorf("the plist is %s, %v", got, err)
	}
	for path, mode := range map[string]fs.FileMode{
		programPath: 0o755, plistPath: 0o644, filepath.Dir(programPath): fs.ModeDir | 0o755,
	} {
		info, err := os.Lstat(path)
		if err != nil {
			s.t.Error(err)
			continue
		}
		stat := info.Sys().(*syscall.Stat_t)
		if info.Mode()&^fs.ModeSticky != mode || stat.Uid != 0 || stat.Gid != 0 {
			s.t.Errorf("%s has mode %v, owner %d:%d; want %v, 0:0", path, info.Mode(), stat.Uid, stat.Gid, mode)
		}
	}
	if target, err := os.Readlink(commandPath); target != programPath {
		s.t.Errorf("%s leads to %q, %v", commandPath, target, err)
	}
	for _, name := range s.names(filepath.Dir(programPath)) {
		if strings.HasPrefix(name, ".polynet") {
			s.t.Errorf("%s is left", name)
		}
	}
	pids, err := daemons(programPath, 1, 0)
	if err != nil || len(pids) != 1 {
		s.t.Fatalf("daemons %v, %v", pids, err)
	}
	return pids[0]
}

func TestSystem(t *testing.T) {
	s := newSystem(t)
	ctx := t.Context()

	// A first version that does not run leaves nothing.
	for _, behavior := range []string{"exits", "silent"} {
		if _, err := s.install("0-"+behavior, behavior); err == nil || !strings.HasSuffix(err.Error(), "Nothing is installed now") {
			t.Errorf("a first version that %s: %v", behavior, err)
		}
		s.checkNothingLeft()
	}
	if _, err := Start(ctx, s.opts); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("starting without a service: %v", err)
	}
	if _, err := Stop(ctx, s.opts); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("stopping without a service: %v", err)
	}

	s.mustInstall("1", "slow")
	pid := s.checkRuns("1")
	// Again, also from the installed program.
	for _, path := range []string{filepath.Join(s.dir, "polynet-1"), commandPath} {
		if res, err := Install(ctx, path, "1", s.opts); err != nil || !res.Unchanged {
			t.Errorf("installing %s again: %+v, %v", path, res, err)
		}
		if got := s.checkRuns("1"); got != pid {
			t.Errorf("the daemon was restarted: process %d, then %d", pid, got)
		}
	}
	// It takes 3 seconds to stop. launchd refuses the new one until then.
	s.mustInstall("2", "stuck")

	// The version before runs again, although it has to be killed first.
	for _, behavior := range []string{"exits", "silent", "brief"} {
		if _, err := s.install("3-"+behavior, behavior); err == nil || !strings.HasSuffix(err.Error(), "The version before, 2, is running again") {
			t.Errorf("a version that %s: %v", behavior, err)
		}
		s.checkRuns("2")
	}
	s.mustInstall("4", "slow")

	if already, err := Stop(ctx, s.opts); already || err != nil {
		t.Errorf("stop: %t, %v", already, err)
	}
	if pids, err := daemons(programPath, 1, 0); err != nil || len(pids) > 0 {
		t.Errorf("after stopping: daemons %v, %v", pids, err)
	}
	if got := Status(ctx); got != Stopped {
		t.Errorf("after stopping, the service is %v", got)
	}
	if already, err := Stop(ctx, s.opts); !already || err != nil {
		t.Errorf("stop again: %t, %v", already, err)
	}
	// launchd refuses a service that is disabled.
	if code, out, err := runLaunchctl(ctx, "disable", "system/"+label); err != nil || code != 0 {
		t.Errorf("disabling: exit code %d, %v: %s", code, err, out)
	}
	if already, err := Start(ctx, s.opts); already || err != nil {
		t.Errorf("start: %t, %v", already, err)
	}
	pid = s.checkRuns("4")
	if already, err := Start(ctx, s.opts); !already || err != nil {
		t.Errorf("start again: %t, %v", already, err)
	}
	if got := s.checkRuns("4"); got != pid {
		t.Errorf("starting again restarted the daemon: process %d, then %d", pid, got)
	}

	// Stopping that was interrupted, right before the next command.
	if code, out, err := runLaunchctl(ctx, "bootout", "system/"+label); err != nil || code != 0 {
		t.Errorf("bootout: exit code %d, %v: %s", code, err, out)
	}
	if already, err := Start(ctx, s.opts); already || err != nil {
		t.Errorf("start while it is stopping: %t, %v", already, err)
	}
	s.checkRuns("4")

	if found, err := Uninstall(ctx, s.opts); !found || err != nil {
		t.Errorf("uninstall: %t, %v", found, err)
	}
	s.checkNothingLeft()
	if found, err := Uninstall(ctx, s.opts); found || err != nil {
		t.Errorf("uninstall again: %t, %v", found, err)
	}
	s.checkNothingLeft()
}
