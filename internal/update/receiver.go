package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/problem"
)

// MaxProgram is more than any program has, in bytes.
const MaxProgram = 256 << 20

// The folder in the state directory, and the files in it. Network names cannot
// start with ".", so it is never a network's directory. The daemon that begins
// an update and the one that finds out how it ended can be different versions,
// in both directions, so these files have to stay as they are.
const (
	folder = ".update"

	// partFile is the program until all of it is there and checked.
	partFile = "polynet.part"

	// The program that a client sent is programFile, whose name depends on the
	// system. Root runs it, and reads it again to install it. So whatever has this
	// name was signed, at any moment.

	// versionFile has the version of the program and the end of a line. It is
	// there if the installation has begun.
	versionFile = "version"

	// resultFile is the standard output of the installation, which keeps it for
	// itself for as long as it runs (createResult).
	resultFile = "result.json"
)

// Folder returns the folder in the state directory from which a Receiver installs
// the programs that it gets.
func Folder(state string) string { return filepath.Join(state, folder) }

// platform is the only one whose programs run here.
const platform = runtime.GOOS + "/" + runtime.GOARCH

// pollInterval is how often to look whether an installation is over.
const pollInterval = 200 * time.Millisecond

// Options are what a Receiver needs from the daemon.
type Options struct {
	// State is the daemon's state directory. Only root can enter it.
	State string

	// Version is the daemon's own.
	Version string

	// Key is the key whose signatures count. Without one, no program does.
	Key ed25519.PublicKey

	// Installed says whether this daemon is the installed service. An
	// installation could not replace any other.
	Installed bool

	// Failed is called with the last installation that began if it did not
	// work, and with nil when another one begins.
	Failed func(*Failure)

	Logger *slog.Logger
}

// Failure is an installation that did not work.
type Failure struct {
	// Version is the one that should have been installed.
	Version string

	// Result is what 'polynet install --json' printed: a ServiceResult, or
	// nothing if it was interrupted. That was a later version of Polynet than
	// this one.
	Result []byte
}

// Receiver takes later versions of the service from clients and has them
// installed. The clients can be other users than root, and it is only the
// signature that keeps them from having root run a program of their choice.
//
// The installation stops this daemon. So the one that runs after it, this
// version again or the new one, finds out in NewReceiver how it ended.
type Receiver struct {
	opts Options
	dir  string
	max  int64         // MaxProgram, less in tests
	stop chan struct{} // closed by Close

	// slot is full while a program is received or installed. The folder and
	// failed belong to whoever has filled it.
	slot   chan struct{}
	failed *Failure // what the folder says about the last installation
}

// NewReceiver returns a Receiver, after it has looked how the last installation
// ended. If that still runs, it goes on waiting for the end in the background.
func NewReceiver(opts Options) *Receiver {
	r := &Receiver{
		opts: opts, dir: Folder(opts.State), max: MaxProgram,
		stop: make(chan struct{}), slot: make(chan struct{}, 1),
	}
	r.slot <- struct{}{}
	if running, err := r.installing(); running || err != nil {
		go r.wait()
	} else {
		r.settle()
		<-r.slot
	}
	return r
}

// Close refuses further programs and waits until the Receiver is done with the
// folder, but not for an installation, which goes on. The program that is being
// received has to end before: Close does not interrupt reading it. Call it once.
func (r *Receiver) Close(ctx context.Context) {
	close(r.stop)
	select {
	case r.slot <- struct{}{}: // for good
	case <-ctx.Done():
	}
}

// Untrusted returns the error for a program that must not run as root. The
// detail says why.
func Untrusted(detail string) error {
	return problem.New(problem.UpdateUntrusted, map[string]string{problem.ParamDetail: detail})
}

// Receive has program installed as the new version of the service if signature,
// the contents of its signature file, says that it is one. It reads program only
// after it has checked the signature, and returns when the installation has
// begun. An error of program is wrapped in what it returns. Problems:
// other_daemon, service_busy, update_untrusted, update_not_newer.
func (r *Receiver) Receive(signature []byte, program io.Reader) (err error) {
	logged := false
	log := func() {
		if err != nil && !logged {
			r.opts.Logger.Warn("refused an update", "err", err)
			logged = true
		}
	}
	defer log()
	busy := problem.New(problem.ServiceBusy, nil)
	if !r.opts.Installed {
		return problem.New(problem.OtherDaemon, nil)
	}
	if len(r.slot) > 0 {
		return busy
	}
	s, err := Open(r.opts.Key, signature)
	switch {
	case err != nil:
		return Untrusted(err.Error())
	case s.Platform != platform:
		return Untrusted(fmt.Sprintf("the program is for %s, and this computer needs one for %s", s.Platform, platform))
	case !Newer(s.Version, r.opts.Version):
		return problem.New(problem.UpdateNotNewer, map[string]string{problem.ParamVersion: r.opts.Version})
	}
	// Not before, so that nobody can keep others out without a good signature.
	select {
	case r.slot <- struct{}{}:
	default:
		return busy
	}
	began := false
	defer func() {
		if began {
			go r.wait()
			return
		}
		log() // while Close waits, because after that the log is closed
		if err := r.reset(); err != nil {
			r.opts.Logger.Error("cannot clean up after an update", "err", err)
		}
		<-r.slot
	}()

	r.opts.Logger.Info("receiving an update", "version", s.Version)
	if err := r.store(program, s.SHA256); err != nil {
		return err
	}
	if err := r.start(s.Version); err != nil {
		return fmt.Errorf("starting the installation: %w", err)
	}
	began = true
	r.opts.Logger.Info("installing the update", "version", s.Version)
	r.failed = nil
	r.opts.Failed(nil)
	return nil
}

func (r *Receiver) path(name string) string { return filepath.Join(r.dir, name) }

// reset removes everything from the folder, except what it says about the last
// installation if that did not work. That one stays the last until another one
// begins.
func (r *Receiver) reset() error {
	if err := files.RemoveAll(r.dir); err != nil || r.failed == nil {
		return err
	}
	if err := os.Mkdir(r.dir, 0o700); err != nil {
		return err
	}
	return errors.Join(write(r.path(resultFile), r.failed.Result), r.writeVersion(r.failed.Version))
}

func (r *Receiver) writeVersion(version string) error {
	return write(r.path(versionFile), []byte(version+"\n"))
}

// write creates the file at path, or replaces its contents, and has it on the
// disk when it returns.
func write(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Sync(), f.Close())
}

// store puts the program into a new folder. It can be run only once it is
// certain that it is the one with this sum.
func (r *Receiver) store(program io.Reader, sum [sha256.Size]byte) error {
	if err := r.reset(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(r.path(partFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(program, r.max+1))
	switch {
	case err != nil:
		return fmt.Errorf("receiving the program: %w", err)
	case n > r.max:
		return Untrusted("the program is too large")
	case !bytes.Equal(hash.Sum(nil), sum[:]):
		return Untrusted("the program is not the one that was signed")
	}
	if err := errors.Join(f.Chmod(0o700), f.Close()); err != nil {
		return err
	}
	return files.Rename(r.path(partFile), r.path(programFile))
}

// start starts the installation, which is the same as in a terminal, and does
// not wait for it.
func (r *Receiver) start(version string) error {
	// The result of the installation before must not be taken for that of this
	// one.
	if err := os.Remove(r.path(resultFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := r.writeVersion(version); err != nil {
		return err
	}
	result, err := createResult(r.path(resultFile))
	if err != nil {
		return err
	}
	// The installation has it too, and keeps it.
	defer result.Close()
	select {
	case <-r.stop:
		return errors.New("the daemon is stopping")
	default:
	}

	cmd := exec.Command(r.path(programFile), "install", "--json")
	cmd.Stdout = result
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait() // or it would stay as a zombie
	return nil
}

// installing reports whether an installation runs, whichever daemon began it.
// Unlike a process ID, its hold on the result is right after a restart too: the
// system ends it when the process is gone, however it ended.
//
// After an error, it is not known. Clients can bring that about, for example by
// opening so many connections that the daemon cannot open a file. So take it for
// an installation that runs: that one may still have to read its program, which
// the next one would replace.
func (r *Receiver) installing() (bool, error) {
	return resultInUse(r.path(resultFile))
}

// wait waits until the installation is over. The daemon that began it gets that
// far only if it failed before it stopped the daemon.
func (r *Receiver) wait() {
	defer func() { <-r.slot }()
	ticks := time.NewTicker(pollInterval)
	defer ticks.Stop()
	logged := false
	for {
		running, err := r.installing()
		if err != nil && !logged {
			r.opts.Logger.Error("cannot tell whether an installation runs", "err", err)
			logged = true
		}
		if !running && err == nil {
			break
		}
		select {
		case <-r.stop:
			return
		case <-ticks.C:
		}
	}
	r.settle()
}

// settle finds out how the last installation ended, if there was one: if it had
// worked, this would be its version, or a later one.
func (r *Receiver) settle() {
	log := r.opts.Logger
	data, err := os.ReadFile(r.path(versionFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// Leave everything for the next daemon.
		log.Error("cannot read which version was installed", "err", err)
		return
	}
	version := strings.TrimSpace(string(data))
	if !Newer(version, r.opts.Version) {
		if semver.IsValid(version) {
			log.Info("the update is installed", "version", version)
		}
		if err := r.reset(); err != nil {
			log.Error("cannot clean up after an update", "err", err)
		}
		return
	}
	result, err := os.ReadFile(r.path(resultFile))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Error("cannot read the result of the installation", "err", err)
	}
	log.Error("the update could not be installed", "version", version, "result", string(result))
	// The rest stays, for this daemon to know it after a restart too.
	for _, name := range []string{programFile, partFile} {
		if err := os.Remove(r.path(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Error("cannot clean up after an update", "err", err)
		}
	}
	r.failed = &Failure{Version: version, Result: result}
	r.opts.Failed(r.failed)
}
