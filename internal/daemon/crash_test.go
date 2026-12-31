package daemon

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/logs"
)

const (
	crashEnv     = "POLYNET_TEST_CRASH" // the files of the daemon that the child runs
	crashMessage = "crash for the test 4f1c"
)

// crashChild runs a daemon and then crashes, as a bug in any goroutine would.
func crashChild(dir, socket string) {
	paths := config.Paths{
		Config: filepath.Join(dir, "etc", "config.json"),
		State:  filepath.Join(dir, "state"),
		Log:    filepath.Join(dir, "log", "polynet.log"),
		Socket: socket,
	}
	go Run(context.Background(), Options{Dev: true, paths: &paths, Stderr: io.Discard})
	for {
		if socketThere(socket) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	go func() { panic(crashMessage) }()
	select {}
}

func TestCrashOutput(t *testing.T) {
	if dir := os.Getenv(crashEnv); dir != "" {
		crashChild(dir, os.Getenv(crashEnv+"_SOCKET"))
	}
	paths := testPaths(t)
	current, previous := logs.CrashFiles(paths.Log)
	if filepath.Dir(current) != filepath.Dir(paths.Log) || filepath.Dir(previous) != filepath.Dir(paths.Log) {
		t.Fatalf("crash files %s and %s are not next to the log %s", current, previous, paths.Log)
	}
	contents := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	crash := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCrashOutput$")
		cmd.Env = append(os.Environ(), crashEnv+"="+filepath.Dir(filepath.Dir(paths.Log)), crashEnv+"_SOCKET="+paths.Socket)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), crashMessage) {
			t.Fatalf("the child did not crash: %v\n%s", err, out)
		}
		// The child got as far as its socket, so the next daemon must not
		// mistake it for its own.
		os.Remove(paths.Socket)
	}
	checkFile := func(path string) {
		t.Helper()
		if got := contents(path); !strings.Contains(got, "panic: "+crashMessage) || !strings.Contains(got, "crashChild") {
			t.Errorf("%s lacks the crash:\n%s", path, got)
		}
		filestest.Private(t, path)
	}
	const warning = `level=WARN msg="the daemon crashed before" crashOutput=`
	warnings := func() int { return strings.Count(readLog(t, paths), warning+previous+"\n") }

	crash()
	checkFile(current)
	if _, err := os.Stat(previous); err == nil {
		t.Error("the first daemon put something aside")
	}

	// The next daemon puts the crash output aside and says so.
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
	checkFile(previous)
	if got := contents(current); got != "" {
		t.Errorf("crash.log after a new start: %q", got)
	}
	if n := warnings(); n != 1 {
		t.Errorf("%d warnings in the log:\n%s", n, readLog(t, paths))
	}

	// Nothing to do after a daemon that stopped normally.
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
	checkFile(previous)
	if n := warnings(); n != 1 {
		t.Errorf("after a normal stop, %d warnings", n)
	}

	// A later crash replaces the earlier one.
	if err := os.WriteFile(previous, []byte("an older crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	crash()
	first := start(t, paths, Options{})
	checkFile(previous)
	if strings.Contains(contents(previous), "an older crash") {
		t.Error("the older crash output is still there")
	}

	// A second daemon must leave the files of the one that runs alone.
	if err := os.WriteFile(current, []byte("being written"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := contents(previous)
	if err := launch(t, paths, Options{}).wait(); err == nil || !strings.Contains(err.Error(), "another polynet daemon is running") {
		t.Fatalf("second daemon: %v", err)
	}
	if contents(current) != "being written" || contents(previous) != before {
		t.Error("the second daemon changed the crash files")
	}
	if err := first.stop(); err != nil {
		t.Fatal(err)
	}
}

// TestCrashOutputUnavailable checks that the daemon starts when it cannot
// record crashes.
func TestCrashOutputUnavailable(t *testing.T) {
	paths := testPaths(t)
	current, previous := logs.CrashFiles(paths.Log)
	if err := os.MkdirAll(current, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
	if log := readLog(t, paths); !strings.Contains(log, `level=WARN msg="cannot record crashes"`) {
		t.Errorf("no warning:\n%s", log)
	}
	if _, err := os.Stat(previous); err == nil {
		t.Error("renamed something that is not a crash output")
	}
}

// TestCrashOutputNotRenamed checks that crash output that cannot be put aside
// is kept.
func TestCrashOutputNotRenamed(t *testing.T) {
	paths := testPaths(t)
	current, previous := logs.CrashFiles(paths.Log)
	// A directory with something in it is not replaced by a file.
	if err := os.MkdirAll(filepath.Join(previous, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(current, []byte("an earlier crash"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(current); err != nil || string(b) != "an earlier crash" {
		t.Errorf("crash.log: %q, %v", b, err)
	}
	if log := readLog(t, paths); !strings.Contains(log, `level=WARN msg="the daemon crashed before, and its crash output cannot be renamed"`) {
		t.Errorf("no warning:\n%s", log)
	}
}

// TestLogDirectory checks that the log's directory becomes private, and that
// the daemon does not write through a link there.
func TestLogDirectory(t *testing.T) {
	paths := testPaths(t)
	dir := filepath.Dir(paths.Log)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	filestest.Share(t, dir)
	other := filepath.Join(filepath.Dir(dir), "other")
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	current, _ := logs.CrashFiles(paths.Log)
	if runtime.GOOS == "windows" {
		// Not everybody may make symbolic links there, but these. The daemon does
		// not start with what others can have put into the directory.
		if err := os.Link(other, current); err != nil {
			t.Fatal(err)
		}
		before := filestest.Descriptor(t, other)
		if err := launch(t, paths, Options{}).wait(); err == nil || !strings.Contains(err.Error(), current+" is a link") {
			t.Errorf("Run: %v", err)
		}
		if after := filestest.Descriptor(t, other); after != before {
			t.Errorf("the target of the link changed from %s to %s", before, after)
		}
		return
	}
	if err := os.Symlink(other, current); err != nil {
		t.Fatal(err)
	}
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, dir)
	if info, err := os.Stat(other); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("the target of the link: %v, %v; want mode 0644", info.Mode(), err)
	}
	if log := readLog(t, paths); !strings.Contains(log, `level=WARN msg="cannot record crashes"`) {
		t.Errorf("no warning:\n%s", log)
	}
}
