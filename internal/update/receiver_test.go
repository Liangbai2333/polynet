package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// The version of the daemon in the tests, and that of the programs it gets.
const (
	oldVersion = "v0.1.0"
	newVersion = "v0.2.0"
)

// host is a computer with a daemon that takes updates.
type host struct {
	t     *testing.T
	state string // its state directory
	out   string // where the programs leave traces
	opts  Options

	mu     sync.Mutex
	log    bytes.Buffer
	failed []*Failure // each call of Options.Failed
}

func newHost(t *testing.T) *host {
	h := &host{t: t, state: t.TempDir(), out: t.TempDir()}
	h.opts = Options{
		State: h.state, Version: oldVersion, Key: public(testKey(1)), Installed: true,
		Failed: func(f *Failure) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.failed = append(h.failed, f)
		},
		Logger: slog.New(slog.NewTextHandler(h, nil)),
	}
	return h
}

// Write writes to the log.
func (h *host) Write(b []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.log.Write(b)
}

// start starts a daemon, as its version says.
func (h *host) start(version string) *Receiver {
	h.opts.Version = version
	r := NewReceiver(h.opts)
	h.t.Cleanup(func() {
		select {
		case <-r.stop:
		default:
			h.stop(r)
		}
		// Its installation goes on, and must not write to a folder that is being
		// removed.
		h.proceed()
		h.waitFor("the end of the installation", func() bool {
			running, err := r.installing()
			return !running && err == nil
		})
	})
	return r
}

// stop stops a daemon, which must not take long, whatever it is doing.
func (h *host) stop(r *Receiver) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	r.Close(ctx)
	if ctx.Err() != nil {
		h.t.Error("stopping takes too long")
	}
}

// failures returns what the daemons said about failed installations.
func (h *host) failures() []*Failure {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.failed)
}

func (h *host) proceed() {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.out, "proceed"), nil, 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// signed returns the signature of program, after a change of what it says.
func signed(t *testing.T, program string, change func(*Statement)) []byte {
	t.Helper()
	s := Statement{newVersion, platform, sha256.Sum256([]byte(program))}
	if change != nil {
		change(&s)
	}
	file, err := Sign(testKey(1), s)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// send sends program to r, which takes it.
func (h *host) send(r *Receiver, program string) {
	h.t.Helper()
	if err := r.Receive(signed(h.t, program, nil), strings.NewReader(program)); err != nil {
		h.t.Fatal(err)
	}
}

// waitIdle waits until r is ready for the next program.
func (h *host) waitIdle(r *Receiver) {
	h.t.Helper()
	h.waitFor("the end of the installation", func() bool { return len(r.slot) == 0 })
}

func (h *host) waitFor(what string, done func() bool) {
	h.t.Helper()
	for start := time.Now(); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Since(start) > 10*time.Second {
			h.t.Fatalf("no sign of %s", what)
		}
	}
}

func (h *host) waitStarted() {
	h.t.Helper()
	h.waitFor("the program", func() bool { return h.trace("started") != "none" })
}

// trace returns what the program wrote to a file, or "none".
func (h *host) trace(name string) string {
	data, err := files.ReadFile(filepath.Join(h.out, name))
	if errors.Is(err, os.ErrNotExist) || files.InUse(err) { // Windows is just about to have it there
		return "none"
	}
	if err != nil {
		h.t.Fatal(err)
	}
	return string(data)
}

// files returns the names in the folder for updates, nil if there is no folder.
func (h *host) files() []string {
	h.t.Helper()
	entries, err := os.ReadDir(filepath.Join(h.state, folder))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		h.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (h *host) checkFiles(want ...string) {
	h.t.Helper()
	if got := h.files(); !slices.Equal(got, want) {
		h.t.Errorf("files %q, want %q", got, want)
	}
	entries, err := os.ReadDir(h.state)
	if err != nil {
		h.t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != folder {
			h.t.Errorf("there is also %s", e.Name())
		}
	}
}

// checkRefused checks that err has this problem and that nothing was started.
func (h *host) checkRefused(r *Receiver, err error, code problem.Code) {
	h.t.Helper()
	e, ok := errors.AsType[*problem.Error](err)
	if !ok || len(e.Problems) != 1 || e.Problems[0].Code != code {
		h.t.Errorf("error %v, want %s", err, code)
	}
	if h.trace("started") != "none" {
		h.t.Error("the program was started")
	}
	if got := h.files(); slices.Contains(got, programFile) || slices.Contains(got, partFile) || slices.Contains(got, resultFile) {
		h.t.Errorf("there still is %q", got)
	}
	if len(r.slot) > 0 {
		h.t.Error("nobody else can update now")
	}
}

// unread is a program that nobody may read yet.
type unread struct{ t *testing.T }

func (u unread) Read([]byte) (int, error) {
	u.t.Error("the program was read")
	return 0, io.EOF
}

// TestReceiveUnread has programs refused before a byte of them is read.
func TestReceiveUnread(t *testing.T) {
	const untrusted, notNewer = problem.UpdateUntrusted, problem.UpdateNotNewer
	program := newHost(t).program("")
	other, err := Sign(testKey(2), Statement{newVersion, platform, sha256.Sum256([]byte(program))})
	if err != nil {
		t.Fatal(err)
	}
	version := func(v string) []byte { return signed(t, program, func(s *Statement) { s.Version = v }) }
	onPlatform := func(p string) []byte { return signed(t, program, func(s *Statement) { s.Platform = p }) }
	good := version(newVersion)
	otherOS, otherArch := "linux", "amd64"
	if runtime.GOOS == otherOS {
		otherOS = "darwin"
	}
	if runtime.GOARCH == otherArch {
		otherArch = "arm64"
	}
	for _, tt := range []struct {
		name      string
		signature []byte
		change    func(*Options)
		want      problem.Code
		value     string // of its only parameter
	}{
		{"no signature", nil, nil, untrusted, errMalformed.Error()},
		{"no key", good, func(o *Options) { o.Key = nil }, untrusted, ErrUntrusted.Error()},
		{"another key", other, nil, untrusted, ErrUntrusted.Error()},
		{"signed for another version", bytes.Replace(good, []byte(newVersion), []byte("v0.3.0"), 1), nil, untrusted, ErrUntrusted.Error()},
		{"another system", onPlatform(otherOS + "/" + runtime.GOARCH), nil, untrusted,
			"the program is for " + otherOS + "/" + runtime.GOARCH + ", and this computer needs one for " + platform},
		{"another processor", onPlatform(runtime.GOOS + "/" + otherArch), nil, untrusted,
			"the program is for " + runtime.GOOS + "/" + otherArch + ", and this computer needs one for " + platform},
		{"the same version", version(oldVersion), nil, notNewer, oldVersion},
		{"the same but for the build", version(oldVersion + "+more"), nil, notNewer, oldVersion},
		{"an older version", version("v0.0.9"), nil, notNewer, oldVersion},
		{"a daemon without a version", good, func(o *Options) { o.Version = "(devel)" }, notNewer, "(devel)"},
		{"another daemon", good, func(o *Options) { o.Installed = false }, problem.OtherDaemon, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHost(t)
			if tt.change != nil {
				tt.change(&h.opts)
			}
			r := h.start(h.opts.Version)
			err := r.Receive(tt.signature, unread{t})
			h.checkRefused(r, err, tt.want)
			h.checkFiles()
			var values []string
			if e, ok := errors.AsType[*problem.Error](err); ok {
				values = slices.Collect(maps.Values(e.Problems[0].Params))
			}
			if got := strings.Join(values, ", "); got != tt.value {
				t.Errorf("the reason is %q, want %q", got, tt.value)
			}
			if !strings.Contains(h.log.String(), string(tt.want)) {
				t.Errorf("no reason in the log:\n%s", h.log.String())
			}
		})
	}
	// Whether there is a key is the only thing between the first two and this.
	h := newHost(t)
	if err := h.start(oldVersion).Receive(good, strings.NewReader(program)); err != nil {
		t.Error(err)
	}
}

// TestReceiveOther sends something else than what was signed. Each time, a good
// program can follow.
func TestReceiveOther(t *testing.T) {
	h := newHost(t)
	program := h.program("")
	broken := errors.New("the client is gone")
	r := h.start(oldVersion)
	r.max = int64(len(program)) + 10
	for _, tt := range []struct {
		name    string
		program io.Reader
		want    string // in the error
	}{
		{"changed", strings.NewReader(strings.Replace(program, "started", "changed", 1)), "not the one that was signed"},
		{"nothing", strings.NewReader(""), "not the one that was signed"},
		{"a byte less", strings.NewReader(program[:len(program)-1]), "not the one that was signed"},
		{"a byte more", strings.NewReader(program + "\n"), "not the one that was signed"},
		{"too large", io.MultiReader(strings.NewReader(program+strings.Repeat("\n", 11)), unread{t}), "too large"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h.t = t
			err := r.Receive(signed(t, program, nil), tt.program)
			h.checkRefused(r, err, problem.UpdateUntrusted)
			h.checkFiles()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want %q", err, tt.want)
			}
		})
	}
	t.Run("broken off", func(t *testing.T) {
		h.t = t
		// Even with all of the program there.
		err := r.Receive(signed(t, program, nil), io.MultiReader(strings.NewReader(program), iotest.ErrReader(broken)))
		if _, ok := errors.AsType[*problem.Error](err); ok || !errors.Is(err, broken) {
			t.Errorf("error %v, want %v", err, broken)
		}
		h.checkFiles()
	})
	if h.trace("started") != "none" || h.trace("changed") != "none" {
		t.Error("a program was started")
	}
	if failed := h.failures(); len(failed) > 0 {
		t.Errorf("the status has changed: %v", failed)
	}
	h.t = t
	h.send(r, program)
	h.waitStarted()
}

// TestReceiveDisk has a disk that does not take the program. That does not make
// it a bad program.
func TestReceiveDisk(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	if err := os.Remove(h.state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(h.state, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	program := h.program("")
	err := r.Receive(signed(t, program, nil), strings.NewReader(program))
	if _, ok := errors.AsType[*problem.Error](err); ok || err == nil {
		t.Errorf("error %v, want one that is no problem", err)
	}
	if len(r.slot) > 0 {
		t.Error("nobody else can update now")
	}
	if err := os.Remove(h.state); err != nil {
		t.Fatal(err)
	}
}

// TestReceiveFolder checks that only this user can enter the folder, whatever
// was there before, and that only a checked program can run.
func TestReceiveFolder(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	elsewhere := t.TempDir()
	if err := os.WriteFile(filepath.Join(elsewhere, programFile), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(h.state, folder, name) }
	if err := os.Remove(h.state); err != nil {
		t.Fatal(err)
	}
	if err := files.PrivateDir(h.state, true); err != nil { // as the daemon does
		t.Fatal(err)
	}
	filestest.Link(t, elsewhere, at(""))
	program := h.program("", untilTold)
	checked := false
	last := readerFunc(func([]byte) (int, error) {
		checked = true
		filestest.Private(t, at(""))
		// The name of the program is only for one that is checked.
		h.checkFiles(partFile)
		if _, err := os.Lstat(at(programFile)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("before the check, there is %s: %v", programFile, err)
		}
		filestest.Private(t, at(partFile))
		return 0, io.EOF
	})
	if err := r.Receive(signed(t, program, nil), io.MultiReader(strings.NewReader(program), last)); err != nil || !checked {
		t.Fatal(err, checked)
	}
	h.checkFiles(programFile, resultFile, versionFile)
	checkRunnable(t, at(programFile))
	if data, err := os.ReadFile(filepath.Join(elsewhere, programFile)); err != nil || string(data) != "keep" {
		t.Errorf("a file somewhere else is %q, %v", data, err)
	}
	h.proceed()
	h.waitIdle(r)
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

// TestReceiveBusy checks that there is one update at a time, from its first
// byte until the installation is over.
func TestReceiveBusy(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	program := h.program("", untilTold)
	busy := func(r *Receiver) {
		t.Helper()
		// The first is for someone who has a good signature.
		for _, signature := range [][]byte{signed(t, program, nil), nil} {
			err := r.Receive(signature, unread{t})
			if e, ok := errors.AsType[*problem.Error](err); !ok || e.Problems[0].Code != problem.ServiceBusy {
				t.Errorf("error %v, want %s", err, problem.ServiceBusy)
			}
		}
	}

	receiving, w := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- r.Receive(signed(t, program, nil), receiving) }()
	io.WriteString(w, program[:10])
	busy(r)
	io.WriteString(w, program[10:])
	w.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	h.waitStarted()
	busy(r)

	// The daemon that comes next has not started this installation.
	h.stop(r)
	began := time.Now()
	r = h.start(oldVersion)
	if took := time.Since(began); took > time.Second {
		t.Errorf("the start took %v", took)
	}
	busy(r)
	if failed := h.failures(); len(failed) != 1 || failed[0] != nil {
		t.Errorf("before the end, failures %v", failed)
	}
	h.proceed()
	h.waitIdle(r)
	h.send(r, program)
}

// TestReceiveResultUnreadable has the daemon fail to open the file that says
// whether the installation runs, as when it has too many files open. That does not
// mean that the installation is over: it may still have to read its program.
func TestReceiveResultUnreadable(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	program := h.program("", untilTold)
	h.send(r, program)
	h.waitStarted()
	result := filepath.Join(h.state, folder, resultFile)
	undo := filestest.Unreadable(t, result)
	unchanged := func(r *Receiver) {
		t.Helper()
		time.Sleep(3 * pollInterval)
		other := h.program("", "# another one")
		err := r.Receive(signed(t, other, nil), strings.NewReader("not "+other))
		if e, ok := errors.AsType[*problem.Error](err); !ok || e.Problems[0].Code != problem.ServiceBusy {
			t.Errorf("error %v, want %s", err, problem.ServiceBusy)
		}
		if data, err := os.ReadFile(filepath.Join(h.state, folder, programFile)); err != nil || string(data) != program {
			t.Errorf("the installation has another program now: %q, %v", data, err)
		}
	}
	unchanged(r)
	h.stop(r)
	r = h.start(oldVersion)
	unchanged(r)

	undo()
	h.proceed()
	h.waitIdle(r)
	h.send(r, program)
}

// TestReceiveInvalidMeanwhile checks that a bad signature keeps nobody out, not
// even while it is checked.
func TestReceiveInvalidMeanwhile(t *testing.T) {
	h := newHost(t)
	h.opts.Logger = slog.New(slog.DiscardHandler)
	r := h.start(oldVersion)
	stop := make(chan struct{})
	var others sync.WaitGroup
	for range 4 {
		others.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					r.Receive([]byte("nothing"), unread{t})
				}
			}
		})
	}
	broken := errors.New("broken")
	for range 50 {
		if err := r.Receive(signed(t, "", nil), iotest.ErrReader(broken)); !errors.Is(err, broken) {
			t.Error(err)
			break
		}
	}
	close(stop)
	others.Wait()
}

// TestNotExecutable has a signed program that this computer cannot run. It is as
// if nobody had sent it.
func TestNotExecutable(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	const program = "\x00 not a program"
	err := r.Receive(signed(t, program, nil), strings.NewReader(program))
	if _, ok := errors.AsType[*problem.Error](err); ok || err == nil {
		t.Errorf("error %v, want one that is no problem", err)
	}
	h.checkFiles()
	if failed := h.failures(); len(failed) > 0 || len(r.slot) > 0 {
		t.Errorf("failures %v, busy %v", failed, len(r.slot) > 0)
	}
}

// TestOutcome checks what the daemon finds out that runs after an installation,
// and what it still knows after two more restarts.
func TestOutcome(t *testing.T) {
	const result = `{"problems": []}`
	for _, tt := range []struct {
		name    string
		version string // of the daemon that runs then
		result  string
		failed  bool
	}{
		{"it worked", newVersion, `{"ok": true}`, false},
		{"a later one is there", "v0.3.0", result, false},
		{"one that cannot be compared is there", "(devel)", result, false},
		{"it went back", oldVersion, result, true},
		{"it was interrupted", oldVersion, "", true},
		{"an older one is there", "v0.0.1", result, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			h := newHost(t)
			r := h.start(oldVersion)
			h.send(r, h.program(tt.result, untilTold))
			h.waitStarted()
			// The installation stops the daemon that began it, and is over a few
			// seconds after the next one has started.
			h.stop(r)
			r = h.start(tt.version)
			h.checkFiles(programFile, resultFile, versionFile)
			h.proceed()
			h.waitIdle(r)
			for restart := range 3 {
				failed := h.failures()
				if !tt.failed {
					h.checkFiles()
					if len(failed) != 1 || failed[0] != nil {
						t.Errorf("after %d restarts, failures %v", restart, failed)
					}
				} else {
					h.checkFiles(resultFile, versionFile)
					if last := failed[len(failed)-1]; len(failed) != restart+2 || last == nil || last.Version != newVersion || string(last.Result) != tt.result {
						t.Errorf("after %d restarts, failures %v", restart, failed)
					}
				}
				h.stop(r)
				r = h.start(tt.version)
			}
		})
	}
}

// TestFailedBeforeStopping has an installation fail before it stops the daemon,
// which then finds out itself.
func TestFailedBeforeStopping(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	h.send(r, h.program("first", "exit_code=1"))
	h.waitIdle(r)
	failed := h.failures()
	if len(failed) != 2 || failed[0] != nil || failed[1] == nil || failed[1].Version != newVersion || string(failed[1].Result) != "first" {
		t.Fatalf("failures %v", failed)
	}
	h.checkFiles(resultFile, versionFile)
	for _, want := range []string{"receiving an update", "installing the update", "could not be installed"} {
		if !strings.Contains(h.log.String(), want) {
			t.Errorf("no %q in the log:\n%s", want, h.log.String())
		}
	}

	// Programs that are refused do not make it forget that, also not on the disk.
	program := h.program("second", untilTold)
	if err := r.Receive(signed(t, program, nil), strings.NewReader("another one")); err == nil {
		t.Error("the wrong program was taken")
	}
	const noProgram = "\x00"
	if err := r.Receive(signed(t, noProgram, nil), strings.NewReader(noProgram)); err == nil {
		t.Error("a file that is no program was started")
	}
	if got := h.failures(); len(got) != 2 {
		t.Errorf("failures %v", got)
	}
	h.checkFiles(resultFile, versionFile)
	h.stop(r)
	r = h.start(oldVersion)
	if got := h.failures(); len(got) != 3 || got[2].Version != newVersion || string(got[2].Result) != "first" {
		t.Errorf("after a restart, failures %v", got)
	}

	// The next one that begins does, whatever comes of it.
	h.send(r, program)
	if got := h.failures(); len(got) != 4 || got[3] != nil {
		t.Errorf("failures %v", got)
	}
	h.proceed()
	h.waitIdle(r)
	if got := h.failures(); len(got) != 5 || string(got[4].Result) != "second" {
		t.Errorf("failures %v", got)
	}

	// This version, or a later one, gets there in another way.
	h.stop(r)
	h.start(newVersion)
	h.checkFiles()
	if got := h.failures(); len(got) != 5 {
		t.Errorf("failures %v", got)
	}
}

// TestLeftovers checks what a daemon does with a program that the one before was
// still receiving when it crashed.
func TestLeftovers(t *testing.T) {
	leave := func(h *host, files map[string]string) {
		if err := os.MkdirAll(filepath.Join(h.state, folder), 0o700); err != nil {
			t.Fatal(err)
		}
		for name, content := range files {
			if err := os.WriteFile(filepath.Join(h.state, folder, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, version := range map[string]string{"none": "", "cut off": "v0.", "empty": "\n"} {
		h := newHost(t)
		files := map[string]string{partFile: "half of a program"}
		if name != "none" {
			files[versionFile] = version
		}
		leave(h, files)
		h.start(oldVersion)
		h.checkFiles()
		if got := h.failures(); len(got) > 0 {
			t.Errorf("version %s: failures %v", name, got)
		}
	}

	h := newHost(t)
	leave(h, map[string]string{partFile: "half of a program", versionFile: newVersion + "\n", resultFile: "result"})
	h.start(oldVersion)
	h.checkFiles(resultFile, versionFile)
	if got := h.failures(); len(got) != 1 || got[0].Version != newVersion || string(got[0].Result) != "result" {
		t.Errorf("failures %v", got)
	}
}

// TestClose stops the daemon while an installation runs, and when a program has
// just arrived.
func TestClose(t *testing.T) {
	h := newHost(t)
	r := h.start(oldVersion)
	h.send(r, h.program("done", untilTold))
	h.waitStarted()
	h.stop(r)
	h.proceed()
	h.waitFor("the result", func() bool {
		data, _ := os.ReadFile(filepath.Join(h.state, folder, resultFile))
		return string(data) == "done"
	})

	h = newHost(t)
	r = h.start(oldVersion)
	program := h.program("")
	stopped := make(chan struct{})
	last := readerFunc(func([]byte) (int, error) {
		go func() {
			defer close(stopped)
			h.stop(r)
		}()
		<-r.stop
		return 0, io.EOF
	})
	if err := r.Receive(signed(t, program, nil), io.MultiReader(strings.NewReader(program), last)); err == nil {
		t.Error("a daemon that stops has begun an installation")
	}
	<-stopped
	h.checkFiles()
	if err := r.Receive(signed(t, program, nil), unread{t}); err == nil {
		t.Error("a stopped daemon takes programs")
	}
	if h.trace("started") != "none" {
		t.Error("the program was started")
	}
}
