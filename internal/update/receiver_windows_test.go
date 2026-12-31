package update

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// On Windows, a program is this test with a line at the end that says what it
// does, as program.
type script struct {
	Out      string // the directory for traces
	Started  string // the first of them, "started"
	Commands []string
	Result   string
}

const scriptMark = "\npolynet-update-test "

// Commands. All others do nothing.
const (
	untilTold = "wait"
	describe  = "describe"
)

var ownProgram = sync.OnceValue(func() string {
	path, err := os.Executable()
	if err != nil {
		panic(err)
	}
	program, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(program)
})

// program returns a program that prints result, after commands.
func (h *host) program(result string, commands ...string) string {
	line, err := json.Marshal(script{h.out, "started", commands, result})
	if err != nil {
		h.t.Fatal(err)
	}
	return ownProgram() + scriptMark + string(line)
}

// surroundings are what the command describe writes down.
type surroundings struct {
	Args         []string
	Dir, Inherit string
	Input        string
	Console      bool
	PID          int
}

func init() {
	if filepath.Base(os.Args[0]) != programFile {
		return
	}
	program := []byte(ownProgram())
	var s script
	if err := json.Unmarshal(program[bytes.LastIndex(program, []byte(scriptMark))+len(scriptMark):], &s); err != nil {
		panic(err)
	}
	trace := func(name string, content []byte) {
		path := filepath.Join(s.Out, name)
		if err := os.WriteFile(path+".new", content, 0o600); err != nil {
			panic(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			panic(err)
		}
	}
	trace(s.Started, nil)
	for _, command := range s.Commands {
		switch command {
		case untilTold:
			for {
				if _, err := os.Stat(filepath.Join(s.Out, "proceed")); err == nil {
					break
				}
				time.Sleep(20 * time.Millisecond)
			}
		case describe:
			dir, _ := os.Getwd()
			input, _ := io.ReadAll(os.Stdin)
			fmt.Fprintln(os.Stderr, "an error")
			window, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleCP").Call()
			text, _ := json.Marshal(surroundings{os.Args, dir, os.Getenv("POLYNET_TEST_VARIABLE"), string(input), window != 0, os.Getpid()})
			trace("surroundings", text)
		}
	}
	fmt.Print(s.Result)
	os.Exit(0)
}

func checkRunnable(t *testing.T, path string) {
	t.Helper()
	filestest.Private(t, path)
}

// TestInstallation checks how the program is started.
func TestInstallation(t *testing.T) {
	t.Setenv("POLYNET_TEST_VARIABLE", "of the daemon")
	h := newHost(t)
	// The daemon's own input and errors. A test does not have any.
	own, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	own.WriteString("of the daemon")
	own.Seek(0, io.SeekStart)
	defer func(in, out, err *os.File) { os.Stdin, os.Stdout, os.Stderr = in, out, err }(os.Stdin, os.Stdout, os.Stderr)
	os.Stdin, os.Stdout, os.Stderr = own, own, own

	r := h.start(oldVersion)
	h.send(r, h.program(`{"result": 1}`, describe, untilTold))
	h.waitFor("the process", func() bool { return h.trace("surroundings") != "none" })
	var got surroundings
	if err := json.Unmarshal([]byte(h.trace("surroundings")), &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(h.state, folder, programFile), "install", "--json"}; !slices.Equal(got.Args, want) {
		t.Errorf("arguments %q, want %q", got.Args, want)
	}
	// Not in the folder, which has to go in the end.
	if system, err := windows.GetSystemDirectory(); err != nil || !strings.EqualFold(got.Dir, system) {
		t.Errorf("directory %q, want %s, %v", got.Dir, system, err)
	}
	if got.Inherit != "of the daemon" || got.Input != "" || got.Console {
		t.Errorf("%+v; want the environment of the service, no input and no console", got)
	}

	// While it runs, anybody can tell, and nobody else can write to its result.
	result := filepath.Join(h.state, folder, resultFile)
	if running, err := resultInUse(result); !running || err != nil {
		t.Errorf("while it runs: %t, %v", running, err)
	}
	if err := os.WriteFile(result, []byte("forged"), 0o600); err == nil {
		t.Error("somebody else can write its result")
	}
	if _, err := os.ReadFile(result); err != nil {
		t.Errorf("reading the result: %v", err)
	}

	// Even if it is killed, that is over.
	process, err := os.FindProcess(got.PID)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	h.waitIdle(r)
	if text, err := os.ReadFile(own.Name()); err != nil || string(text) != "of the daemon" {
		t.Errorf("the daemon printed %q, %v", text, err)
	}
	h.checkFiles(resultFile, versionFile) // the program is gone, although it has just run
}
