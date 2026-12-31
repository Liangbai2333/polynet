package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/problem"
)

// devHome points the dev paths at a private directory short enough for a
// socket path, and returns them.
func devHome(t *testing.T) config.Paths {
	t.Helper()
	home := ipctest.ShortDir(t)
	t.Setenv("HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	paths, err := config.DefaultPaths(true)
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func TestDaemonCommand(t *testing.T) {
	paths := devHome(t)

	// The daemon runs with the global --dev and its own --debug until its
	// context ends, and answers client commands meanwhile.
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	o := &options{}
	root := o.root()
	root.SetArgs([]string{"--dev", "daemon", "--debug"})
	var stderr bytes.Buffer
	root.SetErr(&stderr)
	done := make(chan int, 1)
	go func() { done <- o.execute(ctx, root) }()
	deadline := time.Now().Add(30 * time.Second)
	for {
		r := run(t, "", "", "--dev", "version")
		// The client and the daemon report the same version.
		if strings.Contains(r.out, "Client: "+daemon.Version()+"\n") && strings.Contains(r.out, "Daemon: "+daemon.Version()+"\n") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the daemon did not answer: %+v", r)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit code %d, stderr:\n%s", code, stderr.String())
	}
	log, err := os.ReadFile(paths.Log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "level=DEBUG") || !strings.Contains(stderr.String(), "polynet daemon ready") {
		t.Errorf("--debug or --dev had no effect; log:\n%s\nstderr:\n%s", log, stderr.String())
	}
}

func TestDaemonCommandErrors(t *testing.T) {
	devHome(t)
	r := run(t, "", "", "--dev", "--socket", "/tmp/x", "daemon")
	if r.code == 0 || !strings.Contains(r.stderr, "--socket is only for client commands") {
		t.Errorf("--socket: %+v", r)
	}
	if !privilege.Full() {
		r = run(t, "", "", "daemon")
		if r.code == 0 || !strings.Contains(r.stderr, "add --dev") {
			t.Errorf("without --dev: %+v", r)
		}
	}
}

// TestDaemonProblem checks that a problem that keeps the daemon from starting
// is explained like one from the API, without its code or parameters.
func TestDaemonProblem(t *testing.T) {
	inUse := problem.New(problem.FakeipRangeInUse, map[string]string{problem.ParamRange: "198.19.0.0/18", problem.ParamInterface: "utun9"})
	for _, tt := range []struct {
		json bool
		want string
	}{
		{false, "The daemon did not start because the address range 198.19.0.0/18 is already in use on utun9; stop what uses it, or set another fakeipRange in the configuration file.\n"},
		{true, `"code":"fakeip_range_in_use"`},
	} {
		var stderr bytes.Buffer
		cmd := &cobra.Command{SilenceUsage: true, SilenceErrors: true, RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("checking fakeipRange: %w", inUse)
		}}
		cmd.SetArgs(nil)
		cmd.SetErr(&stderr)
		o := &options{json: tt.json}
		code := o.execute(t.Context(), cmd)
		// protojson puts a space after some colons at random.
		got := stderr.String()
		if tt.json {
			got = strings.ReplaceAll(got, " ", "")
		}
		if code != 1 || (tt.json && !strings.Contains(got, tt.want)) || (!tt.json && got != tt.want) {
			t.Errorf("json %v: exit code %d, stderr %q, want %q", tt.json, code, got, tt.want)
		}
	}
}
