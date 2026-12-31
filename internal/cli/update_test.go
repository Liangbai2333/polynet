package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/liangbai2333/polynet/internal/files/filestest"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
)

// Versions in the order of their age.
const (
	v1 = "v0.0.0-20261201000000-abcdefabcdef"
	v2 = "v0.2.0"
	v3 = "v0.3.0"
)

// updater is the installed service of a fakeHost, which can replace itself.
type updater struct {
	rpc.UnimplementedPolynetServiceHandler
	f   *fakeHost
	srv *http.Server

	mu        sync.Mutex
	status    *pb.Status // what it answers
	statusErr error
	signature []byte // what it has received
	program   []byte
	parts     []int // the size of each part of it

	// received is called with the whole program, and returns the answer. refuse
	// is the answer to the signature, if that is an error. Without both,
	// UpdateDaemon is not implemented.
	received func() error
	refuse   error

	old  bool          // it does not know that there could be an UpdateDaemon
	hang chan struct{} // if set, UpdateDaemon reads nothing until it is closed

	busy sync.WaitGroup // what goes on in the background
}

// newUpdater starts a service of version v1. The command that is run is not
// root, and is version v2.
func newUpdater(t *testing.T) *updater {
	f := newFakeHost(t)
	f.isRoot = func() bool { return false }
	f.state = service.Running
	f.version = v2
	u := &updater{f: f}
	u.become(v1, nil)
	u.start()
	t.Cleanup(func() {
		u.stop() // nobody new comes
		u.busy.Wait()
		u.stop() // if it was started again
	})
	f.sign(filepath.Join(f.root, "polynet"), "polynet.sig")
	return u
}

// sign makes path the program that is run, with a signature file at name in the
// same directory.
func (f *fakeHost) sign(path, name string) {
	f.t.Helper()
	program := make([]byte, 3*ipc.MaxPart+1000)
	rand.NewChaCha8([32]byte{}).Read(program)
	f.write(path, string(program))
	f.write(filepath.Join(filepath.Dir(path), name), "a signature")
	f.program = func() (string, error) { return path, nil }
}

func (u *updater) start() {
	l, err := ipc.Listen(u.f.data.Socket)
	if err != nil {
		u.f.t.Error(err)
		return
	}
	server := connect.NewServer()
	rpc.RegisterPolynetServiceHandler(server, u)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, server)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u.old && r.URL.Path == rpc.PolynetServiceUpdateDaemonProcedure {
			r.URL.Path += "2"
		}
		mux.ServeHTTP(w, r)
	})
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	srv := &http.Server{Handler: handler, Protocols: protocols}
	u.mu.Lock()
	u.srv = srv
	u.mu.Unlock()
	go srv.Serve(l)
}

func (u *updater) stop() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.srv.Close()
}

// later does something after a while, and returns the answer to the program.
func (u *updater) later(after time.Duration, do func()) error {
	u.busy.Go(func() { time.Sleep(after); do() })
	return nil
}

// become makes it a new process of version.
func (u *updater) become(version string, failed *pb.FailedUpdate) {
	u.set(&pb.Status{
		Daemon:   &pb.Daemon{Version: version, StartedAt: timestamppb.Now(), FailedUpdate: failed},
		Networks: []*pb.NetworkStatus{{Name: "home"}},
	})
}

func (u *updater) set(status *pb.Status) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.status = status
}

// failed sets the failure in the status of the same process.
func (u *updater) failed(failed *pb.FailedUpdate) {
	u.mu.Lock()
	status := proto.CloneOf(u.status)
	u.mu.Unlock()
	status.Daemon.FailedUpdate = failed
	u.set(status)
}

// restart goes away, and comes back as version.
func (u *updater) restart(version string, failed *pb.FailedUpdate) {
	u.stop()
	time.Sleep(30 * time.Millisecond)
	u.become(version, failed)
	u.start()
}

func (u *updater) GetStatus(context.Context, *pb.GetStatusRequest) (*pb.GetStatusResponse, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return &pb.GetStatusResponse{Status: u.status}, u.statusErr
}

func (u *updater) UpdateDaemon(ctx context.Context, stream rpc.PolynetServiceUpdateDaemonServerStream) (*pb.UpdateDaemonResponse, error) {
	u.mu.Lock() // like stop, after which the cleanup waits
	u.busy.Add(1)
	u.mu.Unlock()
	defer u.busy.Done()
	if u.hang != nil {
		<-u.hang
	}
	if u.received == nil && u.refuse == nil {
		return u.UnimplementedPolynetServiceHandler.UpdateDaemon(ctx, stream)
	}
	for first := true; ; first = false {
		msg, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		u.mu.Lock()
		if first {
			u.signature = msg.Signature
		} else if msg.Signature != nil {
			u.f.t.Error("a second signature")
		}
		u.program = append(u.program, msg.Program...)
		if len(msg.Program) > 0 {
			u.parts = append(u.parts, len(msg.Program))
		}
		u.mu.Unlock()
		if u.refuse != nil {
			return nil, u.refuse // the client still has a lot to send
		}
	}
	return &pb.UpdateDaemonResponse{}, u.received()
}

// checkReceived checks that the service got what is at path, and how.
func (u *updater) checkReceived() {
	u.f.t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	path, _ := u.f.program()
	want, err := os.ReadFile(path)
	if err != nil {
		u.f.t.Fatal(err)
	}
	if string(u.signature) != "a signature" || !bytes.Equal(u.program, want) {
		u.f.t.Errorf("received signature %q and %d bytes, want %d", u.signature, len(u.program), len(want))
	}
	if !slices.Equal(u.parts, []int{ipc.MaxPart, ipc.MaxPart, ipc.MaxPart, 1000}) {
		u.f.t.Errorf("the parts had %d bytes", u.parts)
	}
}

// checkNothing checks that the service got nothing, and that no command was run
// that needs root.
func (u *updater) checkNothing() {
	u.f.t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.signature != nil || u.program != nil {
		u.f.t.Errorf("received signature %q and %d bytes", u.signature, len(u.program))
	}
	u.f.checkCalls()
}

func withProblem(code connect.Code, p *pb.Problem) error {
	detail, err := connectproto.NewErrorDetail(p)
	if err != nil {
		panic(err)
	}
	return connect.NewError(code, p.Code).WithDetail(detail)
}

const (
	sending   = "Sending version " + v2 + " to the background service, which is version " + v1 + ".\n"
	updating  = "The background service is updating itself. The networks are away for a moment.\n"
	installed = "Polynet " + v2 + " is installed and running. It starts by itself after every boot.\n"
)

// both runs 'install' without --json, and then --json on another computer that
// is the same, and checks that they say the same.
func both(t *testing.T, prepare func(u *updater)) (u *updater, r result, res *pb.ServiceResult) {
	t.Helper()
	other := newUpdater(t)
	prepare(other)
	res = other.f.runJSON("install")
	other.f.checkCalls()
	u = newUpdater(t)
	prepare(u)
	r = u.f.run("install")
	u.f.checkCalls()
	if detail := strings.ReplaceAll(res.Detail, other.f.root, u.f.root); (r.code == 0) != res.Ok || !res.Ok && detail+"\n" != r.stderr {
		t.Errorf("without --json, exit code %d and\n%swith it, ok %t and\n%s", r.code, r.stderr, res.Ok, detail)
	}
	return u, r, res
}

func checkProblems(t *testing.T, got []*pb.Problem, want ...*pb.Problem) {
	t.Helper()
	if !slices.EqualFunc(got, want, func(a, b *pb.Problem) bool { return proto.Equal(a, b) }) {
		t.Errorf("problems %v, want %v", got, want)
	}
}

func TestUpdate(t *testing.T) {
	for _, tt := range []struct {
		name string
		do   func(u *updater) error // what the service does with the program
	}{
		{"answers first", func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v2, nil) })
		}},
		{"is gone before it answers", func(u *updater) error {
			u.restart(v2, nil)
			return nil
		}},
		{"takes a while", func(u *updater) error {
			return u.later(700*time.Millisecond, func() { u.restart(v2, nil) })
		}},
		// Nobody can tell which version that is.
		{"via another version", func(u *updater) error {
			return u.later(20*time.Millisecond, func() {
				u.restart("(devel)", nil)
				time.Sleep(50 * time.Millisecond)
				u.restart(v2, nil)
			})
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, r, res := both(t, func(u *updater) { u.received = func() error { return tt.do(u) } })
			if r != (result{0, sending + updating + installed, ""}) {
				t.Errorf("%+v", r)
			}
			if res.Service != running || res.Version != v2 {
				t.Errorf("%v", res)
			}
			u.checkReceived()
		})
	}
}

// slowly makes the program that is run one that takes its time to be read: it
// ends when feed does, which writes it.
func (f *fakeHost) slowly(feed func(program io.Writer)) {
	f.t.Helper()
	path := filepath.Join(f.root, "slow")
	f.write(path, "")
	f.write(path+".sig", "a signature")
	f.program = func() (string, error) { return path, nil }
	f.open = func(string) (io.ReadCloser, error) {
		r, w := io.Pipe()
		go func() {
			defer w.Close()
			feed(w)
		}()
		return r, nil
	}
}

// TestUpdateServer sends a program to the real server of the API, with a backend
// that takes it or does not.
func TestUpdateServer(t *testing.T) {
	u := newUpdater(t)
	u.stop()
	f := u.f
	path, _ := f.program()
	program := strings.Repeat("0123456789abcdef", 1<<20) // more than any other request can have
	f.write(path, program)
	var got, signature string
	var mu sync.Mutex
	status := ipc.Status{Version: v1}
	refusal := problem.New(problem.UpdateUntrusted, map[string]string{problem.ParamDetail: "the signature is not valid"})
	refuse := true
	f.serve(&ipctest.Backend{
		StatusFunc: func() ipc.Status { mu.Lock(); defer mu.Unlock(); return status },
		InstallFunc: func(s []byte, r io.Reader) error {
			if refuse {
				return refusal // without reading anything
			}
			data, err := io.ReadAll(r)
			mu.Lock()
			defer mu.Unlock()
			got, signature, status.Version = string(data), string(s), v2
			return err
		},
	}, true)
	want := "The background service does not know the signature of this program: the signature is not valid. " + withSudo + "\n"
	for range 5 {
		if r := f.run("install"); r != (result{1, sending, want}) {
			t.Errorf("refused: %+v", r)
		}
	}
	refuse = false
	next := "Next, add a network: see 'polynet net add --help'.\n"
	if r := f.run("install"); r != (result{0, sending + updating + installed + next, ""}) {
		t.Errorf("%+v", r)
	}
	if got != program || signature != "a signature" {
		t.Errorf("received %d bytes with signature %q", len(got), signature)
	}
}

// TestUpdateHalfWay has somebody else replace the service with the same version
// while this program is being sent.
func TestUpdateHalfWay(t *testing.T) {
	u := newUpdater(t)
	u.received = func() error { t.Error("received everything"); return nil }
	u.f.slowly(func(program io.Writer) {
		program.Write(make([]byte, ipc.MaxPart+1))
		u.restart(v2, nil)
		program.Write(make([]byte, ipc.MaxPart))
	})
	if r := u.f.run("install"); r != (result{0, sending + updating + installed, ""}) {
		t.Errorf("%+v", r)
	}
}

func TestUpdateWithoutNetworks(t *testing.T) {
	u := newUpdater(t)
	next := "Next, add a network: see 'polynet net add --help'.\n"
	u.received = func() error {
		u.set(&pb.Status{Daemon: &pb.Daemon{Version: v2}})
		return nil
	}
	if r := u.f.run("install"); r != (result{0, sending + updating + installed + next, ""}) {
		t.Errorf("%+v", r)
	}
	if r := u.f.run("install"); r != (result{0, "Polynet " + v2 + " is installed and running already.\n" + next, ""}) {
		t.Errorf("again: %+v", r)
	}
}

// TestUpdateNothingToDo has the service be this version, or a later one. Nobody
// is asked for a signature then.
func TestUpdateNothingToDo(t *testing.T) {
	t.Run("same", func(t *testing.T) {
		u, r, res := both(t, func(u *updater) { u.become(v2, nil); u.f.program = nil })
		if r != (result{0, "Polynet " + v2 + " is installed and running already.\n", ""}) || res.Service != running || res.Version != v2 {
			t.Errorf("%+v, %v", r, res)
		}
		u.checkNothing()
	})
	t.Run("later", func(t *testing.T) {
		u, r, res := both(t, func(u *updater) { u.become(v3, nil); u.f.program = nil })
		if r != (result{1, "", older(v3, v2) + "\n"}) {
			t.Errorf("%+v", r)
		}
		checkProblems(t, res.Problems, newProblem(problem.OlderVersion, map[string]string{"version": v3}))
		u.checkNothing()
	})
}

// TestUpdateNotReached has the reasons why the service cannot be asked.
func TestUpdateNotReached(t *testing.T) {
	root := newProblem(problem.NeedsRoot, nil)
	denied := newProblem(problem.PermissionDenied, map[string]string{"user": "alice"})
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	down := func(state service.State) func(u *updater) {
		return func(u *updater) { u.stop(); u.f.state = state }
	}
	for _, tt := range []struct {
		name    string
		prepare func(u *updater)
		want    string
		problem *pb.Problem
	}{
		{"not installed", down(service.NotInstalled), notInstalledHint, root},
		{"stopped", down(service.Stopped), stoppedHint + withSudo + "\n", root},
		{"exits", down(service.Failing), exitsHint + withSudo + "\n", root},
		{"silent", down(service.Running), runningHint + withSudo + "\n", root},
		{"unknown", down(service.Unknown), unknownHint + withSudo + "\n", root},
		{"invalid configuration", func(u *updater) {
			u.stop()
			ipctest.ServeWaiting(u.f.t, u.f.data.Socket, problem.Problem{Code: problem.InvalidConfig, Params: map[string]string{"field": "colour", "reason": "unknown_field"}})
		}, "Polynet cannot start, because its configuration file ROOT/Support/Polynet/config.json has errors:\n" +
			"Invalid configuration at colour: unknown field\n" +
			"Once the file is fixed, Polynet starts by itself within a few seconds.\n" + withSudo + "\n",
			newProblem(problem.InvalidConfig, map[string]string{"field": "colour", "reason": "unknown_field"})},
		{"no permission", func(u *updater) { u.statusErr = withProblem(connect.CodePermissionDenied, denied) },
			"User \"alice\" does not have permission to use Polynet. " + withSudo + "\n", denied},
		{"another error", func(u *updater) { u.statusErr = connect.NewError(connect.CodeInternal, "It is\x1b broken.") },
			`internal: It is\x1b broken. ` + withSudo + "\n",
			newProblem(problem.ServiceFailed, map[string]string{"detail": `internal: It is\x1b broken. ` + withSudo})},
		{"another daemon", func(u *updater) { u.f.state = service.Stopped }, service.ErrOtherDaemon.Error() + "\n", newProblem(problem.OtherDaemon, nil)},
		{"another daemon, not installed", func(u *updater) { u.f.state = service.NotInstalled }, service.ErrOtherDaemon.Error() + "\n", newProblem(problem.OtherDaemon, nil)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, r, res := both(t, tt.prepare)
			if want := strings.ReplaceAll(tt.want, "ROOT/Support/Polynet/config.json", u.f.data.Config); r != (result{1, "", want}) {
				t.Errorf("got  %+v\nwant %s", r, want)
			}
			checkProblems(t, res.Problems, tt.problem)
			u.checkNothing()
		})
	}
	t.Run("another system", func(t *testing.T) {
		u, r, _ := both(t, func(u *updater) { u.f.supported = false })
		if want := "installing Polynet as a service works only on macOS and Windows so far; run " + sudo("polynet daemon") + " instead\n"; r != (result{1, "", want}) {
			t.Errorf("%+v", r)
		}
		u.checkNothing()
	})
}

var errOld = errors.New("of a service that has never heard of UpdateDaemon")

// TestUpdateRefused has the answers of a service that does not take the
// program. They come before it has read all of it.
func TestUpdateRefused(t *testing.T) {
	untrusted := newProblem(problem.UpdateUntrusted, map[string]string{"detail": "the signature is\x1b not valid"})
	notNewer := newProblem(problem.UpdateNotNewer, map[string]string{"version": v1})
	busy := newProblem(problem.ServiceBusy, nil)
	other := newProblem(problem.OtherDaemon, nil)
	denied := newProblem(problem.PermissionDenied, map[string]string{"user": "alice"})
	root := newProblem(problem.NeedsRoot, nil)
	broken := "The background service did not take the program: internal: The daemon could not complete the request. " + withSudo
	for _, tt := range []struct {
		name    string
		err     error // nil if it is not implemented
		want    string
		problem *pb.Problem
	}{
		{"untrusted", withProblem(connect.CodeInvalidArgument, untrusted),
			`The background service does not know the signature of this program: the signature is\x1b not valid. ` + withSudo, untrusted},
		{"not newer", withProblem(connect.CodeFailedPrecondition, notNewer),
			"The background service is version " + v1 + ", and takes only a later one. " + withSudo, notNewer},
		{"busy", withProblem(connect.CodeUnavailable, busy), service.ErrBusy.Error(), busy},
		{"another daemon", withProblem(connect.CodeFailedPrecondition, other), service.ErrOtherDaemon.Error(), other},
		{"no permission any more", withProblem(connect.CodePermissionDenied, denied),
			`User "alice" does not have permission to use Polynet. ` + withSudo, denied},
		{"too old", nil, "The background service is too old to update itself. Run " + sudo("polynet install") + " this time.", root},
		{"older", errOld, "The background service is too old to update itself. Run " + sudo("polynet install") + " this time.", root},
		{"broken", connect.NewError(connect.CodeInternal, "The daemon could not complete the request."), broken,
			newProblem(problem.ServiceFailed, map[string]string{"detail": broken})},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			_, r, res := both(t, func(u *updater) { u.refuse, u.old = tt.err, tt.err == errOld })
			if r != (result{1, sending, tt.want + "\n"}) {
				t.Errorf("got  %+v\nwant %s", r, tt.want)
			}
			checkProblems(t, res.Problems, tt.problem)
			if res.Service != running || res.Version != v1 {
				t.Errorf("%v", res)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

func TestUpdateFails(t *testing.T) {
	const detail = "version " + v2 + " did not start: it did not answer within 30s ('sudo polynet logs' may show why). The version before, " + v1 + ", is running again"
	started := newProblem(problem.ServiceStartFailed, map[string]string{"version": v2, "detail": "it did not answer within 30s"})
	failure := &pb.FailedUpdate{Version: v2, Problems: []*pb.Problem{started}, Detail: detail}
	const interrupted = "The update to version " + v2 + " was interrupted. Run this command again to try once more."
	silent := "Version " + v2 + " does not run after 1s. Run 'polynet version' to see which version does. " + withSudo
	service := func(detail string) *pb.Problem {
		return newProblem(problem.ServiceFailed, map[string]string{"detail": detail})
	}

	for _, tt := range []struct {
		name    string
		before  *pb.FailedUpdate // from an earlier update
		do      func(u *updater) error
		want    string
		problem *pb.Problem
		timeout bool // whether it takes until then to know
	}{
		{"went back", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v1, failure) })
		}, detail, started, false},
		{"went back, known later", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() {
				u.restart(v1, nil)
				time.Sleep(100 * time.Millisecond)
				u.failed(failure)
			})
		}, detail, started, false},
		{"ran for a moment", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() {
				u.restart(v2, nil)
				time.Sleep(40 * time.Millisecond)
				u.restart(v1, failure)
			})
		}, detail, started, false},
		{"before the service stopped", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.failed(failure) })
		}, detail, started, false},
		{"interrupted", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v1, &pb.FailedUpdate{Version: v2}) })
		}, interrupted, service(interrupted), false},
		{"only problems", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v1, &pb.FailedUpdate{Version: v2, Problems: []*pb.Problem{started}}) })
		}, "service_start_failed detail=it did not answer within 30s version=" + v2, started, false},
		{"only detail, on two lines", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v1, &pb.FailedUpdate{Version: v2, Detail: "one\x1b\ntwo"}) })
		}, `one\x1b` + "\ntwo", service(`one\x1b` + "\ntwo"), false},

		// The same has happened before.
		{"again", failure, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v1, failure) })
		}, detail, started, false},
		{"again, before the service stopped", failure, func(u *updater) error {
			u.failed(nil) // as it says for UpdateDaemon in the .proto file
			return u.later(100*time.Millisecond, func() { u.failed(failure) })
		}, detail, started, false},
		{"another reason than before", &pb.FailedUpdate{Version: v2, Detail: "another"}, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.failed(failure) })
		}, detail, started, false},
		{"nothing happens after a failure", failure, func(u *updater) error { return nil }, detail, started, true},

		{"nothing happens", nil, func(u *updater) error { return nil }, silent, service(silent), true},
		{"nothing happens after another failure", &pb.FailedUpdate{Version: v3, Detail: "another"},
			func(u *updater) error { return nil }, silent, service(silent), true},
		{"another version fails", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v1, &pb.FailedUpdate{Version: v3, Detail: "another"}) })
		}, silent, service(silent), true},
		{"ran for a moment, then the old version", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() {
				u.become(v2, nil)
				time.Sleep(40 * time.Millisecond)
				u.become(v1, nil)
			})
		}, silent, service(silent), true},
		{"ran for a moment, then gone", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() {
				u.become(v2, nil)
				time.Sleep(40 * time.Millisecond)
				u.stop()
			})
		}, silent, service(silent), true},
		{"gone", nil, func(u *updater) error { return u.later(20*time.Millisecond, u.stop) }, silent, service(silent), true},
		{"a later version", nil, func(u *updater) error {
			return u.later(20*time.Millisecond, func() { u.restart(v3, nil) })
		}, older(v3, v2),
			newProblem(problem.OlderVersion, map[string]string{"version": v3}), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			u, r, res := both(t, func(u *updater) {
				if tt.timeout {
					u.f.updateTimeout = time.Second
				}
				// Much longer than any version here runs for a moment, also on a
				// busy computer.
				u.f.steadyTime = 500 * time.Millisecond
				u.failed(tt.before)
				u.received = func() error { return tt.do(u) }
			})
			if took := time.Since(start); !tt.timeout && took > u.f.updateTimeout {
				t.Errorf("took %v", took)
			}
			if r != (result{1, sending + updating, tt.want + "\n"}) {
				t.Errorf("got  %+v\nwant %s", r, tt.want)
			}
			checkProblems(t, res.Problems, tt.problem)
			u.checkReceived()
		})
	}
}

// TestUpdateAfterFailure: what is known about an earlier update to the same
// version does not end the wait for this one.
func TestUpdateAfterFailure(t *testing.T) {
	u := newUpdater(t)
	u.failed(&pb.FailedUpdate{Version: v2, Detail: "the last time"})
	u.received = func() error {
		return u.later(200*time.Millisecond, func() { u.restart(v2, nil) })
	}
	if r := u.f.run("install"); r != (result{0, sending + updating + installed, ""}) {
		t.Errorf("%+v", r)
	}
}

// TestUpdateAtTheDeadline: the new version runs, but not for long yet.
func TestUpdateAtTheDeadline(t *testing.T) {
	u := newUpdater(t)
	u.f.updateTimeout, u.f.steadyTime = time.Second, time.Minute
	u.received = func() error { u.become(v2, nil); return nil }
	if r := u.f.run("install"); r != (result{0, sending + updating + installed, ""}) {
		t.Errorf("%+v", r)
	}
}

// TestUpdateCancelled has the user press Ctrl-C.
func TestUpdateCancelled(t *testing.T) {
	const goesOn = "Not waiting any longer. The update to version " + v2 + " goes on; run 'polynet version' to see when it is done."
	run := func(u *updater, ctx context.Context, args ...string) result {
		var out, stderr bytes.Buffer
		o := &options{}
		root := u.f.commands(o)
		root.SetArgs(append([]string{"install"}, args...))
		root.SetOut(&out)
		root.SetErr(&stderr)
		return result{o.execute(ctx, root), out.String(), stderr.String()}
	}
	t.Run("while waiting", func(t *testing.T) {
		u := newUpdater(t)
		ctx, cancel := context.WithCancel(t.Context())
		u.received = func() error { return u.later(50*time.Millisecond, cancel) }
		if r := run(u, ctx); r != (result{1, sending + updating, goesOn + "\n"}) {
			t.Errorf("%+v", r)
		}
	})
	t.Run("before the answer", func(t *testing.T) {
		u := newUpdater(t)
		ctx, cancel := context.WithCancel(t.Context())
		u.received = func() error { cancel(); time.Sleep(50 * time.Millisecond); return nil }
		r := run(u, ctx, "--json")
		res := new(pb.ServiceResult)
		if err := protojson.Unmarshal([]byte(r.out), res); err != nil || r.code != 1 || r.stderr != "" || res.Ok || res.Detail != goesOn || res.Version != v1 {
			t.Errorf("%+v, %v", r, err)
		}
		u.checkReceived()
	})
	t.Run("while sending", func(t *testing.T) {
		u := newUpdater(t)
		ctx, cancel := context.WithCancel(t.Context())
		// The service can take that for the end, but then its sum is wrong.
		u.received = func() error {
			if len(u.program) > 2*ipc.MaxPart {
				t.Error("received everything")
			}
			return nil
		}
		u.f.slowly(func(program io.Writer) {
			program.Write(make([]byte, ipc.MaxPart))
			cancel()
			program.Write(make([]byte, ipc.MaxPart+1))
		})
		if r := run(u, ctx); r != (result{1, sending, "Nothing was changed, because the program was not sent to the end.\n"}) {
			t.Errorf("%+v", r)
		}
	})
	t.Run("while asking", func(t *testing.T) {
		u := newUpdater(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if r := run(u, ctx); r != (result{1, "", "context canceled\n"}) {
			t.Errorf("%+v", r)
		}
		u.checkNothing()
	})
}

// TestUpdateTakesTooLong has a service that does not read.
func TestUpdateTakesTooLong(t *testing.T) {
	u := newUpdater(t)
	path, _ := u.f.program()
	u.f.write(path, strings.Repeat("x", 16<<20)) // more than fits in between
	u.f.sendTimeout = 300 * time.Millisecond
	u.hang = make(chan struct{})
	defer close(u.hang)
	want := "The background service did not take the program in time, so nothing was changed. " + withSudo + "\n"
	if r := u.f.run("install"); r != (result{1, sending, want}) {
		t.Errorf("%+v", r)
	}
}

// TestSignatureFile has the places where the program can be, and links to it.
func TestSignatureFile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for program, want := range map[string]string{
		"dist/polynet":                              "dist/polynet.sig",
		"dist/polynet-new":                          "dist/polynet-new.sig",
		"Polynet.app/Contents/Helpers/polynet":      "Polynet.app/Contents/Resources/polynet.sig",
		"Renamed.app/contents/helpers/polynet":      "Renamed.app/contents/Resources/polynet.sig",
		"Helpers/polynet":                           "Helpers/polynet.sig",
		"Polynet.app/Contents/Helpers/more/polynet": "Polynet.app/Contents/Helpers/more/polynet.sig",
		"Polynet.app/Contents/MacOS/polynet":        "Polynet.app/Contents/MacOS/polynet.sig",
	} {
		path := filepath.Join(root, program)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(root, "link")
		again := filepath.Join(root, "again")
		os.Remove(link)
		os.Remove(again)
		names := []string{path, link, again}
		if err := errors.Join(os.Symlink(program, link), os.Symlink("link", again)); err != nil {
			if runtime.GOOS != "windows" { // which does not let everybody
				t.Fatal(err)
			}
			names = names[:1]
		}
		for _, name := range names {
			got, signature, err := signatureFile(name)
			if err != nil || got != path || signature != filepath.Join(root, want) {
				t.Errorf("%s: %s, %s, %v; want %s", name, got, signature, err, want)
			}
		}
	}
	if _, _, err := signatureFile(filepath.Join(root, "nothing")); err == nil {
		t.Error("no error without a program")
	}
}

// TestUpdatePlaces updates from the app, by a link, and without a signature.
func TestUpdatePlaces(t *testing.T) {
	t.Run("a link", func(t *testing.T) {
		u := newUpdater(t)
		u.received = func() error { u.become(v2, nil); return nil }
		path := filepath.Join(u.f.root, "Polynet.app/Contents/Helpers/polynet")
		u.f.sign(path, "../Resources/polynet.sig")
		link := filepath.Join(u.f.root, "command")
		filestest.Link(t, path, link)
		u.f.program = func() (string, error) { return link, nil }
		if r := u.f.run("install"); r.code != 0 {
			t.Errorf("%+v", r)
		}
		u.checkReceived()
	})

	u, r, res := both(t, func(u *updater) {
		path, _ := u.f.program()
		if err := os.Remove(path + ".sig"); err != nil {
			t.Fatal(err)
		}
	})
	real, err := filepath.EvalSymlinks(u.f.root)
	if err != nil {
		t.Fatal(err)
	}
	want := "The background service cannot tell whether to trust this program, because it has no signature: open " + filepath.Join(real, "polynet.sig") + ": " + strings.TrimSuffix(missing, ".") + ". " + withSudo + "\n"
	if r != (result{1, "", want}) {
		t.Errorf("%+v", r)
	}
	if len(res.Problems) != 1 || res.Problems[0].Code != string(problem.UpdateUntrusted) || !strings.HasSuffix(res.Problems[0].Params["detail"], "polynet.sig: "+missing) {
		t.Errorf("problems %v", res.Problems)
	}
	u.checkNothing()
}
