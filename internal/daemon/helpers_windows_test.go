package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
)

// socketThere reports whether there is a pipe called path. The error of a pipe
// that is there can be that it is busy.
func socketThere(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// signals is empty: Windows has only what a terminal sends to all its programs.
// See TestStopTerminal.
var signals []string

func raise(t *testing.T, sig syscall.Signal) { t.Fatalf("nothing sends %v", sig) }

const terminalEnv = "POLYNET_TEST_TERMINAL" // the directory of the daemon that the child runs

// TestStopTerminal stops a daemon in a process of its own like Ctrl+C in its
// terminal does. It is Ctrl+Break, which can go to one process, and is the same to
// a Go program.
func TestStopTerminal(t *testing.T) {
	if dir := os.Getenv(terminalEnv); dir != "" {
		paths := config.Paths{
			Config: filepath.Join(dir, "etc", "config.json"),
			State:  filepath.Join(dir, "state"),
			Log:    filepath.Join(dir, "log", "polynet.log"),
			Socket: os.Getenv(terminalEnv + "_SOCKET"),
		}
		fmt.Println("Run:", Run(context.Background(), Options{Dev: true, paths: &paths, Stderr: io.Discard}))
		return
	}
	kernel32 := windows.NewLazySystemDLL("kernel32.dll")
	kernel32.NewProc("AllocConsole").Call() // if there is none yet

	paths := testPaths(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestStopTerminal$")
	cmd.Env = append(os.Environ(), terminalEnv+"="+filepath.Dir(paths.State), terminalEnv+"_SOCKET="+paths.Socket)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	var out syncBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	r := &running{t: t, paths: paths, done: make(chan error, 1), stderr: &out}
	r.waitReady()
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(cmd.Process.Pid)); err != nil {
		cancel()
		t.Error(err)
	}
	if err := cmd.Wait(); err != nil || !strings.Contains(out.String(), "Run: <nil>") {
		t.Errorf("%v\n%s", err, out.String())
	}
	if log := readLog(t, paths); !strings.Contains(log, `msg="polynet daemon stopped"`) {
		t.Errorf("log:\n%s", log)
	}
}

// TestReloadMovedFile reloads a configuration file that was moved into the folder
// and lets everybody in.
func TestReloadMovedFile(t *testing.T) {
	paths := testPaths(t)
	r := start(t, paths, Options{})
	moved := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(moved, []byte(`{"operators": ["alice"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	filestest.Share(t, moved)
	if err := os.Rename(moved, paths.Config); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client().Reload(t.Context(), &pb.ReloadRequest{}); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, paths.Config)
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
}

// TestWaitingMovedFile fixes the configuration, while the daemon waits for that, with
// a file that was moved into the folder and lets everybody in.
func TestWaitingMovedFile(t *testing.T) {
	lookOften(t)
	paths := testPaths(t)
	writeFirstConfig(t, paths, oneMistake)
	r := launch(t, paths, Options{})
	r.waitMistakes("networks[0].name: reserved_name")
	moved := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(moved, []byte(`{"operators": ["alice"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	filestest.Share(t, moved)
	if err := os.Rename(moved, paths.Config); err != nil {
		t.Fatal(err)
	}
	r.waitReady()
	filestest.Private(t, paths.Config)
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
}

func keepOpen(t *testing.T, f *os.File) {
	t.Helper()
	var h windows.Handle
	me := windows.CurrentProcess()
	if err := windows.DuplicateHandle(me, windows.Handle(f.Fd()), me, &h, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { windows.CloseHandle(h) })
}

// resultMark is in front of what a failingProgram prints.
const resultMark = "\npolynet-daemon-test "

// failingProgram returns a program that prints result and fails: this test with
// something at the end.
func failingProgram(t *testing.T, result string) string {
	t.Helper()
	program, err := readOwnProgram()
	if err != nil {
		t.Fatal(err)
	}
	return program + resultMark + result
}

func readOwnProgram() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	program, err := os.ReadFile(path)
	return string(program), err
}

func init() {
	if len(os.Args) != 3 || os.Args[1] != "install" {
		return
	}
	program, err := readOwnProgram()
	if err != nil {
		panic(err)
	}
	fmt.Print(program[strings.LastIndex(program, resultMark)+len(resultMark):])
	os.Exit(1)
}
