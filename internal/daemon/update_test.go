package daemon

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/service"
	"github.com/liangbai2333/polynet/internal/update"
)

// updateKey is the key for the programs in the tests.
var updateKey = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, ed25519.SeedSize))

// asService has the daemon take updates as if it was the installed service, in
// this version.
func asService(version string) Options {
	return Options{updates: func(o *update.Options) {
		o.Installed, o.Version, o.Key = true, version, updateKey.Public().(ed25519.PublicKey)
	}}
}

// sendUpdate sends program, which says that it is v0.2.0.
func sendUpdate(t *testing.T, r *running, program string, opts ...connecthttp.Option) error {
	t.Helper()
	signature, err := update.Sign(updateKey, update.Statement{
		Version: "v0.2.0", Platform: runtime.GOOS + "/" + runtime.GOARCH, SHA256: sha256.Sum256([]byte(program)),
	})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := ipc.NewClient(r.paths.Socket, opts...).UpdateDaemon(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stream.Send(&pb.UpdateDaemonRequest{Signature: signature})
	for part := range slices.Chunk([]byte(program), 512<<10) {
		if stream.Send(&pb.UpdateDaemonRequest{Program: part}) != nil {
			break // the answer says why
		}
	}
	_, err = stream.CloseAndReceive()
	return err
}

// TestFailedInstallation has the next version fail to install itself. The
// status says so until there is a version that is as late.
func TestFailedInstallation(t *testing.T) {
	// From a version that has more to say than this one can know.
	const result = `{"ok": false, "problems": [
		{"code": "service_busy"},
		{"code": "of_the_future", "params": {"detail": "x"}, "hint": 1}
	], "detail": "It is busy.", "service": "SERVICE_STATE_OF_THE_FUTURE", "version": "v0.1.0", "more": {"a": [1]}}`
	program := failingProgram(t, result+"\n")
	want := &pb.FailedUpdate{Version: "v0.2.0", Detail: "It is busy.", Problems: []*pb.Problem{
		{Code: "service_busy"}, {Code: "of_the_future", Params: map[string]string{"detail": "x"}},
	}}
	paths := testPaths(t)
	folder := filepath.Join(paths.State, ".update")
	r := start(t, paths, asService("v0.1.0"))
	if err := sendUpdate(t, r, program, connecthttp.WithGRPC()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, r.client(), "the failure", func(s *pb.Status) bool { return s.Daemon.FailedUpdate != nil })
	for range 3 {
		// It is there from the first status on, or a client would try again.
		if got := status(t, r.client()).Daemon.FailedUpdate; !proto.Equal(got, want) {
			t.Errorf("failed update %v, want %v", got, want)
		}
		if err := r.stop(); err != nil {
			t.Fatal(err)
		}
		r = start(t, paths, asService("v0.1.0"))
	}
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
	r = start(t, paths, asService("v0.2.0"))
	if got := status(t, r.client()).Daemon.FailedUpdate; got != nil {
		t.Errorf("in the new version, failed update %v", got)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("%s: %v", folder, err)
	}
}

func TestFailedUpdateResult(t *testing.T) {
	if got := failedUpdate(nil); got != nil {
		t.Errorf("without a failure: %v", got)
	}
	for _, result := range []string{"", "{", `{"ok": fal`, "not JSON", `{"detail": "x", "problems": 1}`} {
		got := failedUpdate(&update.Failure{Version: "v0.2.0", Result: []byte(result)})
		if got == nil || got.Version != "v0.2.0" || got.Detail != "" || len(got.Problems) > 0 {
			t.Errorf("%q: %+v, want only the version", result, got)
		}
	}
}

// TestUpdateOtherDaemon checks that a daemon is only replaced if the system runs
// it, which it does not do with this one.
func TestUpdateOtherDaemon(t *testing.T) {
	r := start(t, testPaths(t), Options{updates: func(o *update.Options) {
		if o.Installed || o.Version != Version() || !strings.HasSuffix(o.State, "state") {
			t.Errorf("options %+v", o)
		}
		o.Version, o.Key = "v0.1.0", updateKey.Public().(ed25519.PublicKey)
	}})
	err := sendUpdate(t, r, "#!/bin/sh\n")
	if ps := ipc.Problems(err); len(ps) != 1 || ps[0].Code != "other_daemon" {
		t.Errorf("error %v with problems %v", err, ps)
	}
}

// TestStopWhileReceiving stops the daemon in the middle of a program.
func TestStopWhileReceiving(t *testing.T) {
	paths := testPaths(t)
	r := start(t, paths, asService("v0.1.0"))
	signature, err := update.Sign(updateKey, update.Statement{Version: "v0.2.0", Platform: runtime.GOOS + "/" + runtime.GOARCH})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := r.client().UpdateDaemon(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&pb.UpdateDaemonRequest{Signature: signature, Program: []byte("a part")}); err != nil {
		t.Fatal(err)
	}
	program := filepath.Join(paths.State, ".update", "polynet.part")
	for began := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		if data, _ := os.ReadFile(program); string(data) == "a part" {
			break
		}
		if time.Since(began) > 10*time.Second {
			t.Fatal("nothing was received")
		}
	}
	began := time.Now()
	if err := r.stop(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("stopping took %v", took)
	}
	if _, err := os.Stat(program); !os.IsNotExist(err) {
		t.Errorf("a part of the program is still there: %v", err)
	}
	if log := readLog(t, paths); !strings.Contains(log, "refused an update") {
		t.Errorf("log:\n%s", log)
	}
}

// TestCleanUp checks that a daemon that has run for a while removes what an
// installation left, once, and waits for others that change the service.
func TestCleanUp(t *testing.T) {
	defer func(after time.Duration) { cleanUpAfter = after }(cleanUpAfter)
	cleanUpAfter = 50 * time.Millisecond
	var calls atomic.Int32
	r := start(t, testPaths(t), Options{cleanUp: func() error {
		switch calls.Add(1) {
		case 1:
			return service.ErrBusy
		case 2:
			return errors.New("too many open files")
		}
		return nil
	}})
	for began := time.Now(); calls.Load() < 3; time.Sleep(10 * time.Millisecond) {
		if time.Since(began) > 10*time.Second {
			t.Fatalf("%d calls", calls.Load())
		}
	}
	time.Sleep(4 * cleanUpAfter)
	if n := calls.Load(); n != 3 {
		t.Errorf("%d calls, want 3", n)
	}
	if err := r.stop(); err != nil {
		t.Error(err)
	}
}
