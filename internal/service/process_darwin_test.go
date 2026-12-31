package service

import (
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// sleeperEnv makes this binary do nothing until its input ends.
const sleeperEnv = "POLYNET_TEST_SLEEPER"

func init() {
	actors = append(actors, func() {
		if os.Getenv(sleeperEnv) != "" {
			io.Copy(io.Discard, os.Stdin)
			os.Exit(0)
		}
	})
}

// TestDaemons looks for processes of this user that this test started, which
// stand for those of root that launchd started.
func TestDaemons(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	start := func(path string, args ...string) *exec.Cmd {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("/bin/cp", exe, path).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		cmd := exec.Command(path, args...)
		cmd.Env = append(os.Environ(), sleeperEnv+"=1")
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			stdin.Close()
			cmd.Wait()
		})
		return cmd
	}
	program := filepath.Join(dir, "polynet")
	me, uid := os.Getpid(), uint32(os.Getuid())
	check := func(what string, parent int, uid uint32, want ...int) {
		t.Helper()
		got, err := daemons(program, parent, uid)
		slices.Sort(got)
		slices.Sort(want)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: processes %v, %v; want %v", what, got, err, want)
		}
	}
	check("nothing runs", me, uid)

	start(program, "logs", "daemon")                    // not the daemon
	start(program)                                      // no command
	start(filepath.Join(dir, "x", "polynet"), "daemon") // another program
	first := start(program, "daemon")
	check("one", me, uid, first.Process.Pid)
	second := start(program, "daemon")
	check("two", me, uid, first.Process.Pid, second.Process.Pid)
	check("another parent", me+1, uid)
	check("another user", me, uid+1)

	// It counts even when it was renamed, and until it is completely gone.
	if err := os.Rename(program, program+".old"); err != nil {
		t.Fatal(err)
	}
	check("renamed", me, uid, first.Process.Pid, second.Process.Pid)
	second.Process.Kill()
	second.Wait()
	first.Process.Kill()
	time.Sleep(50 * time.Millisecond)
	check("killed", me, uid, first.Process.Pid)
	first.Wait()
	check("gone", me, uid)
}

func TestRunsDaemon(t *testing.T) {
	args := func(count uint32, rest string) []byte {
		return append(binary.NativeEndian.AppendUint32(nil, count), rest...)
	}
	for _, tt := range []struct {
		args []byte
		want bool
	}{
		{args(2, "/p\x00\x00\x00\x00/p\x00daemon\x00PATH=/bin\x00"), true},
		{args(3, "/p\x00polynet\x00daemon\x00--debug\x00"), true},
		{args(1, "/p\x00/p\x00daemon\x00"), false}, // the environment
		{args(2, "/p\x00/p\x00status\x00"), false},
		{args(2, "/q\x00/p\x00daemon\x00"), false},
		{args(2, "/p"), false},
		{args(2, ""), false},
		{nil, false},
	} {
		if got := runsDaemon(tt.args, "/p"); got != tt.want {
			t.Errorf("%q: %t", tt.args, got)
		}
	}
}

// TestPlistSyntax has macOS check the service file, which it only reads.
func TestPlistSyntax(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.plist")
	if err := os.WriteFile(path, plistContent(programPath), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/plutil", "-lint", path).CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
	out, err := exec.Command("/usr/bin/plutil", "-extract", "ProgramArguments", "json", "-o", "-", path).Output()
	if want := `["\/Library\/PrivilegedHelperTools\/polynet","daemon"]`; err != nil || string(out) != want {
		t.Errorf("arguments %s, %v; want %s", out, err, want)
	}
}

// TestPaths checks the real manager without using it.
func TestPaths(t *testing.T) {
	m, err := newManager(Options{})
	if err != nil {
		t.Fatal(err)
	}
	if m.program.path != "/Library/PrivilegedHelperTools/polynet" ||
		m.plist.path != "/Library/LaunchDaemons/io.github.liangbai2333.polynet.plist" ||
		m.link != "/usr/local/bin/polynet" || m.uid != 0 || m.gid != 0 || m.top != "/" {
		t.Errorf("%+v", m)
	}
}
