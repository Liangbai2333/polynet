package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files"
)

func init() { actors = append(actors, waitingActor, versionActor) }

// waitingActor is a program that runs until its standard input ends.
func waitingActor() {
	if len(os.Args) == 2 && os.Args[1] == "wait" {
		fmt.Println("waiting")
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
}

// startProgram runs a copy of this test at path, until end is called.
func startProgram(t *testing.T, path string) (end func()) {
	t.Helper()
	cmd := exec.Command(path, "wait")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatalf("%q, %v", line, err)
	}
	ended := false
	end = func() {
		if !ended {
			ended = true
			in.Close()
			cmd.Wait()
		}
	}
	t.Cleanup(end)
	return end
}

// TestProgramRuns replaces and removes a program that somebody runs, like `polynet
// logs --follow`.
func TestProgramRuns(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	c := newComputer(t)
	m := c.manager()
	if err := files.MkdirShared(m.folder(), true); err != nil {
		t.Fatal(err)
	}
	check := func(what string, err error, content string, unused int) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
		if got, err := os.ReadFile(m.program.path); string(got[:min(len(got), 10)]) != content[:min(len(content), 10)] || len(got) != len(content) && content != "" {
			t.Errorf("%s: the program has %d bytes, %v; want %d", what, len(got), err, len(content))
		}
		if left := m.sweep(); len(left) != unused {
			t.Errorf("%s: %q are left, want %d", what, left, unused)
		}
	}
	write := func(path, content string) {
		t.Helper()
		if err := m.write(path, strings.NewReader(content), 0); err != nil {
			t.Fatal(err)
		}
	}

	write(m.program.path, string(program))
	endOld := startProgram(t, m.program.path)
	write(m.program.next, string(program)+"2")
	if err := os.Remove(m.program.path); err == nil {
		t.Fatal("Windows lets a program go that runs, so this test is no test")
	}
	replaced, err := m.place(m.program)
	if !replaced || !exists(m.program.previous) || exists(m.program.next) {
		t.Errorf("replaced %t, files %q", replaced, c.list())
	}
	check("replacing it", err, string(program)+"2", 0)

	// The new one runs too, and goes back.
	endNew := startProgram(t, m.program.path)
	check("going back", m.rename(m.program.previous, m.program.path), string(program), 1)
	if exists(m.program.previous) {
		t.Error("both names are there")
	}
	endNew()
	check("going back, when the new one has ended", nil, string(program), 0)

	// An installation that ends with success.
	write(m.program.next, string(program)+"3")
	_, err = m.place(m.program)
	check("replacing it again", err, string(program)+"3", 0)
	m.clean()
	if exists(m.program.previous) {
		t.Error("the version before is still there")
	}
	check("cleaning up", nil, string(program)+"3", 1)

	// And one that uninstalls. The library can be in use too.
	endThird := startProgram(t, m.program.path)
	check("removing it", m.remove(m.program.path), "", 2)
	m.removeFolder()
	if len(c.later) != 3 || c.later[2] != programDir || m.emptied || len(c.progress) != 1 {
		t.Errorf("Windows is to delete %q; said %q", c.later, c.progress)
	}
	endOld()
	endThird()
	m.removeFolder()
	if !m.emptied || len(c.progress) != 1 {
		t.Errorf("emptied %t, said %q", m.emptied, c.progress)
	}
	if entries, err := os.ReadDir(m.folder()); err != nil || len(entries) > 0 {
		t.Errorf("there is %v, %v", entries, err)
	}
}

// TestProgramOpen has another program read the installed one, and let nobody rename
// or delete it. Everybody can do that. The installation fails, and leaves the old
// version as it is.
func TestProgramOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		f, err := os.Open(c.at(programPath))
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.install("good-2")
		if err == nil || !strings.Contains(err.Error(), "(another program may have the file open). The version before, good-1, is running again") {
			t.Errorf("error %v", err)
		}
		c.checkRuns("good-1")
		f.Close()
		c.mustInstall("good-2")
	})
}

// TestReplaceSame renames a name of a file to another name of the same file, as
// going back does after an interruption.
func TestReplaceSame(t *testing.T) {
	c := newComputer(t)
	m := c.manager()
	c.mkdir(programDir)
	c.writeFile(programPath, "1")
	if err := os.Link(m.program.path, m.program.previous); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(m.rename(m.program.previous, m.program.path), m.remove(m.program.previous)); err != nil {
		t.Error(err)
	}
	if got, err := os.ReadFile(m.program.path); string(got) != "1" || err != nil || exists(m.program.previous) {
		t.Errorf("%q, %v; other name %t", got, err, exists(m.program.previous))
	}
}

// versionActor is a program that is asked for its version, and behaves as its name
// says.
func versionActor() {
	name, ok := strings.CutPrefix(filepath.Base(os.Args[0]), "polynet-try-")
	if !ok {
		return
	}
	dir, _ := os.Getwd()
	system, _ := windows.GetSystemDirectory()
	switch strings.TrimSuffix(name, ".exe") {
	case "good":
		fmt.Print("Client: v2\nDaemon: v1\n")
	case "denied": // it could not talk to the daemon, but it runs
		fmt.Print("Client: v2\n")
		fmt.Fprintln(os.Stderr, "denied")
		os.Exit(1)
	case "other":
		fmt.Print("Client: v3\n")
	case "broken":
		fmt.Fprintln(os.Stderr, "broken")
		os.Exit(3)
	case "surroundings":
		_, known := os.LookupEnv("POLYNET_TEST_VARIABLE")
		data, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
		if known || !strings.EqualFold(dir, system) || !strings.EqualFold(os.Getenv("PATH"), system) || len(os.Args) != 2 || os.Args[1] != "version" || err != nil || !filepath.IsAbs(data) {
			fmt.Fprintf(os.Stderr, "%q in %s with %q; %s, %v", os.Args, dir, os.Environ(), data, err)
			os.Exit(1)
		}
		fmt.Print("Client: v2\n")
	}
	os.Exit(0)
}

func TestTry(t *testing.T) {
	c := newComputer(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("POLYNET_TEST_VARIABLE", "of the user")
	for _, tt := range []struct{ name, want, version string }{
		{"good", "", "v2"},
		{"denied", "", "v2"},
		{"other", `it is not version v2, but says "Client: v3"; if it was just updated, try again`, "v3"},
		{"broken", "it does not run: exit status 3: broken", ""},
		{"surroundings", "", "v2"},
	} {
		path := c.at("polynet-try-" + tt.name + ".exe")
		if err := os.Link(exe, path); err != nil {
			t.Fatal(err)
		}
		err := try(t.Context(), path, "v2")
		if (tt.want == "") != (err == nil) || err != nil && err.Error() != tt.want {
			t.Errorf("%s: error %v, want %q", tt.name, err, tt.want)
		}
		if got := versionOf(t.Context(), path); got != tt.version {
			t.Errorf("%s: version %q, want %q", tt.name, got, tt.version)
		}
	}
	path := c.writeFile("polynet-x.exe", "\x00\x01 not a program")
	if err := try(t.Context(), path, "v2"); err == nil || !strings.HasPrefix(err.Error(), "it does not run: ") {
		t.Errorf("no program: %v", err)
	}
	if got := versionOf(t.Context(), path); got != "" {
		t.Errorf("no program: version %q", got)
	}
}

// terminalEnv makes TestTerminalHelper do its part: what to do and where.
const terminalEnv = "POLYNET_TEST_TERMINAL"

// TestTerminal has a process in a terminal update or remove the service. As soon as
// it stops the daemon, the user presses Ctrl+C and closes the terminal.
func TestTerminal(t *testing.T) {
	for _, what := range []string{"install", "uninstall", "install and wait", "install without a shell"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			at := func(name string) string { return filepath.Join(dir, name) }
			// Without a shell, the window closes when the process leaves it, so it
			// stays.
			closes, shell := what == "install" || what == "uninstall", what != "install without a shell"
			term := newTerminal(t, terminalEnv+"="+what+";"+dir, "-test.run=^TestTerminalHelper$", shell)
			waitForFile(t, at("stopping"))
			term.write(t, "\x03")
			if closes {
				term.close()
			}
			if err := os.WriteFile(at("go on"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if t.Failed() {
					t.Logf("the screen: %q", term.screen())
				}
			})
			waitForFile(t, at("done"))
			result, err := files.ReadFile(at("done"))
			for files.InUse(err) { // it has just got its name
				time.Sleep(10 * time.Millisecond)
				result, err = files.ReadFile(at("done"))
			}
			if string(result) != "ok" || err != nil {
				t.Errorf("%s, %v", result, err)
			}
			if closes {
				return
			}
			// In a terminal that is still there, everything is printed in the end.
			term.wait(t)
			screen := term.screen()
			for _, want := range []string{"Checking version good-2.", "Stopping the daemon. This can take 20 seconds.", "Starting version good-2.", "And the rest."} {
				if !strings.Contains(screen, want) {
					t.Errorf("no %q on the screen:\n%q", want, screen)
				}
			}
		})
	}
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for start := time.Now(); !exists(path); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatalf("no %s", filepath.Base(path))
		}
	}
}

func TestTerminalHelper(t *testing.T) {
	what, dir, ok := strings.Cut(os.Getenv(terminalEnv), ";")
	if !ok {
		t.Skip("run by TestTerminal")
	}
	at := func(name string) string { return filepath.Join(dir, name) }
	// Like cli.Main.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	result := "ok"
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		m := c.manager()
		m.console = &console{progress: func(line string) { fmt.Println(line) }}
		m.Progress = m.console.say
		m.ignoreSignals = m.console.leave
		m.before = func(change string) error {
			if change == "stop the service" {
				os.WriteFile(at("stopping"), nil, 0o600)
				for !exists(at("go on")) {
					windows.SleepEx(10, false) // time.Sleep would be over at once
				}
				windows.SleepEx(6000, false) // Windows gives others in the terminal 5 seconds
			}
			return nil
		}
		var err error
		want := "good-2"
		if what == "uninstall" {
			want = ""
			_, err = m.uninstall(ctx)
		} else {
			_, err = m.install(ctx, c.download("good-2"), "good-2")
		}
		if err != nil || c.installed() != want || ctx.Err() != nil {
			result = fmt.Sprintf("%s: version %q is installed, %v, %v", what, c.installed(), err, ctx.Err())
		}
		m.console.back()
		fmt.Println("And the rest.")
	})
	os.WriteFile(at("done.new"), []byte(result), 0o600)
	os.Rename(at("done.new"), at("done"))
}

// environment is locked while this process has an environment for another one.
var environment sync.Mutex

// terminal is a terminal that nobody sees.
type terminal struct {
	console     windows.Handle
	process     windows.Handle
	in          *os.File
	out         chan string
	outputSoFar string
}

// newTerminal starts this test again in a terminal, from a shell or without one,
// with an environment variable and an argument.
func newTerminal(t *testing.T, variable, arg string, shell bool) *terminal {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	inOurs, in, err := os.Pipe()
	check(err)
	out, outOurs, err := os.Pipe()
	check(err)
	term := &terminal{in: in, out: make(chan string, 1)}
	check(windows.CreatePseudoConsole(windows.Coord{X: 120, Y: 30}, windows.Handle(inOurs.Fd()), windows.Handle(outOurs.Fd()), 0, &term.console))
	inOurs.Close()
	outOurs.Close()
	go func() {
		text, _ := io.ReadAll(out)
		term.out <- string(text)
	}()
	attributes, err := windows.NewProcThreadAttributeList(1)
	check(err)
	defer attributes.Delete()
	check(attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&term.console)), unsafe.Sizeof(term.console)))
	si := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES // none, so that it gets those of the terminal
	exe, err := os.Executable()
	check(err)
	name, value, _ := strings.Cut(variable, "=")
	environment.Lock()
	defer environment.Unlock()
	check(os.Setenv(name, value))
	defer os.Unsetenv(name)
	command := fmt.Sprintf(`"%s" %s`, exe, arg)
	if shell {
		command = fmt.Sprintf(`cmd /c "%s & rem"`, strings.ReplaceAll(command, "^", "^^"))
	}
	line, err := windows.UTF16PtrFromString(command)
	check(err)
	var pi windows.ProcessInformation
	check(windows.CreateProcess(nil, line, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT, nil, nil, &si.StartupInfo, &pi))
	windows.CloseHandle(pi.Thread)
	term.process = pi.Process
	t.Cleanup(func() {
		term.close()
		windows.CloseHandle(term.process)
	})
	return term
}

func (term *terminal) write(t *testing.T, text string) {
	t.Helper()
	if _, err := term.in.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// close closes the terminal, like its window does.
func (term *terminal) close() {
	if term.console != 0 {
		console := term.console
		term.console = 0
		go windows.ClosePseudoConsole(console) // waits for the processes in it
	}
}

// wait waits for the shell.
func (term *terminal) wait(t *testing.T) {
	t.Helper()
	if e, err := windows.WaitForSingleObject(term.process, 30000); e != windows.WAIT_OBJECT_0 {
		t.Fatalf("the shell does not end: %d, %v", e, err)
	}
}

// screen closes the terminal and returns everything that was printed.
func (term *terminal) screen() string {
	term.close()
	if term.outputSoFar == "" {
		term.outputSoFar = <-term.out
	}
	return term.outputSoFar
}
