//go:build systest

package service

// System tests: the real Service Control Manager, folders, firewall and PATH. Run
// them only in a disposable Windows VM without Polynet, with POLYNET_SYSTEST=1:
// TestSystem as an administrator, TestSystemAccounts as the system.
//
//	GOOS=windows go test -c -tags systest -o service.exe ./internal/service
//	service.exe -test.v -test.run TestSystem$
//
// The versions of the program are copies of this test with a line at the end that
// says the version and what its daemon does.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/osnet/wintun"
)

// systemAddr is where the daemons of these tests answer with their version.
const systemAddr = "127.0.0.1:47831"

var systemMark = regexp.MustCompile(`\npolynet-systest version=(\S+) daemon=(\S+)\n$`)

func init() { actors = append(actors, systemActor) }

// systemActor is the program that the system tests install.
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
	f.Seek(-200, io.SeekEnd)
	end, _ := io.ReadAll(f)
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
	if behavior == "dies" {
		os.Exit(3) // before it has talked to Windows
	}
	err = Run(context.Background(), func(ctx context.Context, ready func()) error {
		switch behavior {
		case "exits":
			return errors.New("broken")
		case "silent":
			ready()
			<-ctx.Done()
			return nil
		}
		l, err := net.Listen("tcp", systemAddr)
		if err != nil {
			return err
		}
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				io.WriteString(conn, version)
				conn.Close()
			}
		}()
		ready()
		if behavior == "brief" {
			time.Sleep(time.Second)
			os.Exit(7)
		}
		<-ctx.Done()
		l.Close()
		switch behavior {
		case "slow":
			time.Sleep(3 * time.Second)
		case "stuck":
			time.Sleep(time.Hour)
		case "unwilling":
			return errors.New("broken")
		}
		return nil
	})
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func systemAnswering(ctx context.Context) (string, error) {
	conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", systemAddr)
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

type systemTest struct {
	t    *testing.T
	dir  string // for downloads
	opts Options
	m    *manager // to look at things
	path string   // PATH before
	kind uint32   // its type in the registry
}

func newSystemTest(t *testing.T) *systemTest {
	t.Helper()
	if os.Getenv("POLYNET_SYSTEST") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires POLYNET_SYSTEST=1 and an administrator in a disposable VM")
	}
	s := &systemTest{t: t, dir: t.TempDir()}
	s.opts = Options{Answering: systemAnswering, Progress: func(line string) { t.Log("  " + line) }}
	var err error
	if s.m, err = newManager(Options{}); err != nil {
		t.Fatal(err)
	}
	// Before anything else: this must not touch an installed Polynet.
	if exists(s.m.folder()) || Status(t.Context()) != NotInstalled {
		t.Fatalf("%s is there already, or the service is; this test needs a computer without Polynet", s.m.folder())
	}
	s.path, s.kind = s.pathList()
	t.Cleanup(func() {
		// Only does something if the test failed.
		if _, err := Uninstall(context.Background(), s.opts); err != nil {
			t.Errorf("cleaning up: %v", err)
		}
	})
	return s
}

func (s *systemTest) pathList() (list string, kind uint32) {
	k, err := registry.OpenKey(s.m.path.root, s.m.path.key, registry.QUERY_VALUE)
	if err != nil {
		s.t.Fatal(err)
	}
	defer k.Close()
	list, kind, err = k.GetStringValue(pathValue)
	if err != nil {
		s.t.Fatal(err)
	}
	return list, kind
}

func (s *systemTest) checkPath(want string) {
	s.t.Helper()
	if got, kind := s.pathList(); got != want || kind != s.kind {
		s.t.Errorf("PATH is %q, of type %d; want %q, %d", got, kind, want, s.kind)
	}
}

// firewallRules returns the rules with our name, as netsh says it.
func (s *systemTest) firewallRules() string {
	out, _ := exec.Command("netsh.exe", "advfirewall", "firewall", "show", "rule", "name="+firewallRule, "verbose").CombinedOutput()
	return string(out)
}

func (s *systemTest) checkNothingLeft() {
	s.t.Helper()
	if exists(s.m.folder()) {
		s.t.Errorf("%s is still there", s.m.folder())
	}
	if got := Status(s.t.Context()); got != NotInstalled {
		s.t.Errorf("the service is %v", got)
	}
	s.checkPath(s.path)
	if got := s.firewallRules(); strings.Contains(got, s.m.program.path) {
		s.t.Errorf("there is a firewall rule:\n%s", got)
	}
}

// download makes a version of the program and returns its path.
func (s *systemTest) download(version, behavior string) string {
	s.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		s.t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		s.t.Fatal(err)
	}
	path := filepath.Join(s.dir, "polynet-"+version+".exe")
	program = fmt.Appendf(program, "\npolynet-systest version=%s daemon=%s\n", version, behavior)
	if err := os.WriteFile(path, program, 0o755); err != nil {
		s.t.Fatal(err)
	}
	return path
}

func (s *systemTest) install(version, behavior string) (Installed, error) {
	s.t.Helper()
	path := s.download(version, behavior)
	start := time.Now()
	res, err := Install(s.t.Context(), path, version, s.opts)
	s.t.Logf("installing %s, whose daemon is %s: %.1f s, %+v, %v", version, behavior, time.Since(start).Seconds(), res, err)
	return res, err
}

func (s *systemTest) mustInstall(version, behavior string) int {
	s.t.Helper()
	if res, err := s.install(version, behavior); err != nil || res != (Installed{}) {
		s.t.Fatalf("installing %s: %+v, %v", version, res, err)
	}
	return s.checkRuns(version)
}

// checkRuns checks that version is installed as it should be, and runs. It returns
// its process.
func (s *systemTest) checkRuns(version string) int {
	s.t.Helper()
	if got, err := systemAnswering(s.t.Context()); got != version {
		s.t.Errorf("version %q answers (%v), want %s", got, err, version)
	}
	if got := Status(s.t.Context()); got != Running {
		s.t.Errorf("the service is %v", got)
	}
	want, err := os.ReadFile(filepath.Join(s.dir, "polynet-"+version+".exe"))
	if err != nil {
		s.t.Fatal(err)
	}
	if got, err := os.ReadFile(s.m.program.path); err != nil || !bytes.Equal(got, want) {
		s.t.Errorf("the installed program is not version %s: %v", version, err)
	}
	if got, err := os.ReadFile(s.m.dll.path); err != nil || !bytes.Equal(got, wintun.DLL) {
		s.t.Errorf("the library has %d bytes, %v", len(got), err)
	}
	if ok, err := s.m.settled(); !ok || err != nil {
		c, _, _ := s.m.services.settings()
		s.t.Errorf("the service is set up like %+v, %v", c, err)
	}
	for _, path := range []string{s.m.folder(), s.m.program.path, s.m.dll.path} {
		if err := files.CheckShared(path, false); err != nil {
			s.t.Error(err)
		}
		if got := filestest.Descriptor(s.t, path); !strings.HasPrefix(got, "O:BA") && !strings.HasPrefix(got, "O:SY") {
			s.t.Errorf("%s: %s", path, got)
		}
	}
	s.checkPath(s.path + ";" + s.m.folder())
	if got := s.firewallRules(); strings.Count(got, s.m.program.path) != 1 {
		s.t.Errorf("the firewall's rules:\n%s", got)
	}
	r, err := s.m.services.report()
	if err != nil || r.pid == 0 {
		s.t.Fatalf("%+v, %v", r, err)
	}
	return r.pid
}

func (s *systemTest) names() []string {
	entries, _ := os.ReadDir(s.m.folder())
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestSystem(t *testing.T) {
	s := newSystemTest(t)
	ctx := t.Context()

	// A first version that does not run leaves nothing.
	for _, behavior := range []string{"exits", "dies"} {
		if _, err := s.install("0-"+behavior, behavior); err == nil || !strings.HasSuffix(err.Error(), "Nothing is installed now") {
			t.Errorf("a first version that %s: %v", behavior, err)
		}
		s.checkNothingLeft()
	}
	if _, err := Start(ctx, s.opts); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("starting without a service: %v", err)
	}

	pid := s.mustInstall("1", "slow")
	// Again, also from the installed program.
	for _, path := range []string{filepath.Join(s.dir, "polynet-1.exe"), s.m.program.path} {
		if res, err := Install(ctx, path, "1", s.opts); err != nil || res != (Installed{Unchanged: true}) {
			t.Errorf("installing %s again: %+v, %v", path, res, err)
		}
		if got := s.checkRuns("1"); got != pid {
			t.Errorf("the daemon was restarted: process %d, then %d", pid, got)
		}
	}

	// Somebody runs the installed program meanwhile.
	end := startProgram(t, s.m.program.path)
	s.mustInstall("2", "good")
	if names := s.names(); len(names) != 3 || !strings.HasPrefix(names[0], oldPrefix) {
		t.Errorf("there is %q", names)
	}
	end()
	if err := CleanUp(); err != nil {
		t.Error(err)
	}
	if names := s.names(); !slices.Equal(names, []string{"polynet.exe", "wintun.dll"}) {
		t.Errorf("after cleaning up, there is %q", names)
	}

	// The version before runs again.
	for _, behavior := range []string{"exits", "brief"} {
		if _, err := s.install("3-"+behavior, behavior); err == nil || !strings.HasSuffix(err.Error(), "The version before, 2, is running again") {
			t.Errorf("a version that %s: %v", behavior, err)
		}
		s.checkRuns("2")
	}

	if found, err := Uninstall(ctx, s.opts); !found || err != nil {
		t.Errorf("uninstall: %t, %v", found, err)
	}
	s.checkNothingLeft()
	if found, err := Uninstall(ctx, s.opts); found || err != nil {
		t.Errorf("uninstall again: %t, %v", found, err)
	}
}

// TestSystemStop stops daemons that do not want to, and those that Windows is about
// to start again.
func TestSystemStop(t *testing.T) {
	s := newSystemTest(t)
	ctx := t.Context()
	stop := func(what string) {
		t.Helper()
		start := time.Now()
		if already, err := Stop(ctx, s.opts); already || err != nil {
			t.Errorf("%s: %t, %v", what, already, err)
		}
		t.Logf("stopping %s: %.1f s", what, time.Since(start).Seconds())
		// After a failure, Windows would start it within 10 seconds.
		for range 24 {
			if r, err := s.m.services.report(); err != nil || r.state == svc.Running || r.failed {
				t.Fatalf("%s: it is back: %+v, %v", what, r, err)
			}
			time.Sleep(500 * time.Millisecond)
		}
		if got := Status(ctx); got != Stopped {
			t.Errorf("%s: the service is %v", what, got)
		}
		if already, err := Stop(ctx, s.opts); !already || err != nil {
			t.Errorf("%s, again: %t, %v", what, already, err)
		}
	}
	start := func(version string) int {
		t.Helper()
		if already, err := Start(ctx, s.opts); already || err != nil {
			t.Fatalf("start: %t, %v", already, err)
		}
		return s.checkRuns(version)
	}

	pid := s.mustInstall("1", "unwilling")
	stop("one that fails then")
	if again := start("1"); again == pid {
		t.Error("it is the same process")
	}
	pid = s.checkRuns("1")
	if already, err := Start(ctx, s.opts); !already || err != nil || s.checkRuns("1") != pid {
		t.Errorf("start again: %t, %v", already, err)
	}

	// One that has failed several times, so that Windows waits.
	for range 3 {
		r, err := s.m.services.report()
		if err != nil {
			t.Fatal(err)
		}
		if err := s.m.services.end(r.pid); err != nil {
			t.Fatal(err)
		}
		time.Sleep(1500 * time.Millisecond)
	}
	if got := Status(ctx); got != Failing {
		t.Errorf("after three failures, the service is %v", got)
	}
	stop("one that is to start again")
	start("1")
}

// TestSystemStuck has a daemon that does not stop, and has to be killed.
func TestSystemStuck(t *testing.T) {
	s := newSystemTest(t)
	s.mustInstall("1", "stuck")
	s.mustInstall("2", "good")
	if r, err := s.m.services.report(); err != nil || r.failed {
		t.Errorf("%+v, %v", r, err)
	}
}

// TestSystemKilled measures how long it takes until there is a daemon again.
func TestSystemKilled(t *testing.T) {
	s := newSystemTest(t)
	pid := s.mustInstall("1", "good")
	var gaps []string
	for i := range 3 {
		if i > 0 {
			time.Sleep(5 * time.Second)
		}
		if err := s.m.services.end(pid); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for {
			if v, err := systemAnswering(t.Context()); err == nil && v == "1" {
				break
			}
			if time.Since(start) > 20*time.Second {
				t.Fatal("it does not come back")
			}
		}
		gaps = append(gaps, time.Since(start).Round(time.Millisecond).String())
		if again := s.checkRuns("1"); again == pid {
			t.Fatal("it is the same process")
		} else {
			pid = again
		}
	}
	t.Logf("back after %q", gaps)
}

// TestSystemAccounts tries what other accounts may do with the service and its
// folder.
func TestSystemAccounts(t *testing.T) {
	if args := filestest.Part(); args != nil {
		systemPart(args)
		return
	}
	a := filestest.NewAccounts(t)
	s := newSystemTest(t)
	s.mustInstall("1", "good")
	own := filepath.Join(t.TempDir(), "theirs.exe")
	if err := os.WriteFile(own, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	const none = "denied"
	for name, tt := range map[string]struct {
		token windows.Token
		can   string
	}{
		"standard":              {a.Standard, none},
		"standard, network":     {a.StandardNetwork, none},
		"administrator":         {a.Limited, none},
		"elevated":              {a.Elevated, "all"},
		"administrator, remote": {a.AdminNetwork, "all"},
	} {
		got := filestest.Run(t, tt.token, "TestSystemAccounts", "look")
		if want := "status running, settings " + s.m.settings.command + ", access all: " + map[string]string{none: "denied", "all": "allowed"}[tt.can]; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		if tt.can == "all" {
			continue
		}
		for line := range strings.Lines(filestest.Run(t, tt.token, "TestSystemAccounts", "change", s.m.folder())) {
			if !strings.HasSuffix(strings.TrimSpace(line), ": denied") {
				t.Errorf("%s: %s", name, line)
			}
		}
		s.checkRuns("1")
	}
	if names := s.names(); !slices.Equal(names, []string{"polynet.exe", "wintun.dll"}) {
		t.Errorf("there is %q", names)
	}
}

// systemPart is what an account does in TestSystemAccounts.
func systemPart(args []string) {
	verdict := func(err error) string {
		switch {
		case err == nil:
			return "allowed"
		case errors.Is(err, windows.ERROR_ACCESS_DENIED):
			return "denied"
		}
		return err.Error()
	}
	real := new(system)
	if args[0] == "look" {
		var command string
		_, err := real.open(windows.SERVICE_QUERY_CONFIG, func(service *mgr.Service) error {
			c, err := service.Config()
			command = c.BinaryPathName
			return err
		})
		_, all := real.open(windows.SERVICE_ALL_ACCESS, func(*mgr.Service) error { return nil })
		if err != nil {
			command = err.Error()
		}
		filestest.Say("status %v, settings %s, access all: %s", Status(context.Background()), command, verdict(all))
		return
	}
	folder := args[1]
	try := func(what string, err error) { filestest.Say("%s: %s", what, verdict(err)) }
	for what, access := range map[string]uint32{
		"stop": windows.SERVICE_STOP, "start": windows.SERVICE_START, "pause": windows.SERVICE_PAUSE_CONTINUE, "configure": windows.SERVICE_CHANGE_CONFIG,
		"delete": windows.DELETE, "change who may": windows.WRITE_DAC, "own": windows.WRITE_OWNER, "send it something": windows.SERVICE_USER_DEFINED_CONTROL,
	} {
		_, err := real.open(access, func(*mgr.Service) error { return nil })
		try(what, err)
	}
	_, err := withManager(windows.SC_MANAGER_CREATE_SERVICE, func(windows.Handle) (bool, error) { return true, nil })
	try("create a service", err)
	try("mark it as stopped", markStopped(registry.LOCAL_MACHINE, serviceKey, true))
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, systemPath().key, registry.SET_VALUE)
	if err == nil {
		k.Close()
	}
	try("change PATH", err)

	program := filepath.Join(folder, programName)
	for _, name := range []string{programName, wintun.FileName} {
		path := filepath.Join(folder, name)
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err == nil {
			f.Close()
		}
		try("write to "+name, err)
		try("rename "+name, os.Rename(path, path+"2"))
		try("delete "+name, os.Remove(path))
		try("link "+name, os.Link(path, filepath.Join(os.TempDir(), "link")))
	}
	for _, name := range []string{"version.dll", ".polynet.new.exe", ".polynet.old.exe", lockName} {
		try("add "+name, os.WriteFile(filepath.Join(folder, name), nil, 0o600))
	}
	try("add a folder", os.Mkdir(filepath.Join(folder, "x"), 0o700))
	try("rename the folder", os.Rename(folder, folder+"2"))
	try("make another folder there", os.Mkdir(filepath.Join(filepath.Dir(folder), "Polynet2"), 0o700))
	name, _ := windows.UTF16PtrFromString(program)
	h, err := windows.CreateFile(name, windows.WRITE_DAC, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, 0, 0)
	if err == nil {
		windows.CloseHandle(h)
	}
	try("change who may change the program", err)
	r, err := real.report()
	if err != nil {
		try("look", err)
	}
	h, err = windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(r.pid))
	if err == nil {
		windows.CloseHandle(h)
	}
	try("kill the daemon", err)
}
