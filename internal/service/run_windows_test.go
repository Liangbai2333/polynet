package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
)

func TestIsService(t *testing.T) {
	if IsService() {
		t.Error("a test counts as the service")
	}
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		m := c.manager()
		if m.runs(os.Getpid()) {
			t.Error("it runs without a service")
		}
		c.mustInstall("good-1")
		if !m.runs(c.daemon.pid) || m.runs(c.daemon.pid+1) || m.runs(0) {
			t.Errorf("process %d is the service, and no other", c.daemon.pid)
		}
	})
}

// TestRunByHand checks that a daemon outside the service gets the context as it is.
func TestRunByHand(t *testing.T) {
	want := errors.New("its own")
	ctx := context.WithValue(t.Context(), t, 1)
	err := Run(ctx, func(got context.Context, ready func()) error {
		ready()
		if got != ctx {
			t.Error("another context")
		}
		return want
	})
	if err != want {
		t.Errorf("error %v", err)
	}
}

// TestHandler talks to a daemon like Windows does.
func TestHandler(t *testing.T) {
	failure := errors.New("broken")
	for _, tt := range []struct {
		name   string
		daemon func(ctx context.Context, ready func()) error
		stop   svc.Cmd // after 30 seconds, or 0
		marked bool
		failed bool // whether Windows is to start it again
		err    error
		states []svc.State // without repetitions
	}{
		{"stopped", func(ctx context.Context, ready func()) error { ready(); <-ctx.Done(); return nil }, svc.Stop, false, false, nil,
			[]svc.State{svc.StartPending, svc.Running, svc.StopPending}},
		{"shut down", func(ctx context.Context, ready func()) error { ready(); <-ctx.Done(); return nil }, svc.PreShutdown, false, false, nil,
			[]svc.State{svc.StartPending, svc.Running, svc.StopPending}},
		// Otherwise Windows would start a service that was told to stop.
		{"stopping takes too long", func(ctx context.Context, ready func()) error { ready(); <-ctx.Done(); return failure }, svc.Stop, false, false, failure,
			[]svc.State{svc.StartPending, svc.Running, svc.StopPending}},
		{"slow", func(ctx context.Context, ready func()) error {
			time.Sleep(16 * time.Second)
			ready()
			<-ctx.Done()
			time.Sleep(14 * time.Second)
			return nil
		}, svc.Stop, false, false, nil, []svc.State{svc.StartPending, svc.Running, svc.StopPending}},
		{"does not start", func(context.Context, func()) error { return failure }, 0, false, true, failure, []svc.State{svc.StartPending}},
		{"breaks", func(_ context.Context, ready func()) error { ready(); time.Sleep(time.Second); return failure }, 0, false, true, failure,
			[]svc.State{svc.StartPending, svc.Running}},
		{"ends without a reason", func(_ context.Context, ready func()) error { ready(); time.Sleep(time.Second); return nil }, 0, false, true, nil,
			[]svc.State{svc.StartPending, svc.Running}},
		{"was stopped before", func(context.Context, func()) error { t.Error("it starts"); return nil }, 0, true, false, nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := &handler{ctx: t.Context(), daemon: tt.daemon, toStart: func() bool { return !tt.marked }}
				requests, status := make(chan svc.ChangeRequest), make(chan svc.Status)
				done := make(chan string, 1)
				go func() {
					specific, code := h.Execute(nil, requests, status)
					done <- fmt.Sprint(specific, code)
				}()
				var states []svc.State
				var last svc.Status
				heard := time.Now()
				stop := time.After(30 * time.Second)
				ask := time.Tick(7 * time.Second)
				asked := false
				var next svc.ChangeRequest
				var send chan svc.ChangeRequest // nil if there is no next one
				for {
					select {
					case send <- next:
						asked = asked || next.Cmd == svc.Interrogate
						send = nil
						continue
					case s := <-status:
						if s.State != last.State {
							states = append(states, s.State)
						} else if s.State != svc.Running && s.CheckPoint <= last.CheckPoint && !asked {
							t.Errorf("no progress: %+v after %+v", s, last)
						}
						if wait := time.Since(heard); last.State != svc.Running && last.WaitHint > 0 && wait > time.Duration(last.WaitHint)*time.Millisecond {
							t.Errorf("no sign of life for %v", wait)
						}
						if (s.State == svc.Running) != (s.Accepts == svc.AcceptStop|svc.AcceptPreShutdown) {
							t.Errorf("%+v", s)
						}
						if !asked { // an answer to a question is no sign of life
							heard = time.Now()
						}
						last, asked = s, false
						continue
					case <-ask:
						next, send = svc.ChangeRequest{Cmd: svc.Interrogate}, requests
						continue
					case <-stop:
						if tt.stop != 0 {
							next, send = svc.ChangeRequest{Cmd: tt.stop}, requests
						}
						continue
					case got := <-done:
						if want := map[bool]string{true: "true 1", false: "false 0"}[tt.failed]; got != want {
							t.Errorf("exit code %s, want %s", got, want)
						}
					}
					break
				}
				if fmt.Sprint(states) != fmt.Sprint(tt.states) || h.err != tt.err {
					t.Errorf("states %v, error %v; want %v, %v", states, h.err, tt.states, tt.err)
				}
			})
		})
	}
}

// TestMarkStopped uses the real registry, but a key of the user's.
func TestMarkStopped(t *testing.T) {
	c := newComputer(t)
	path := c.path.key
	there := func() bool {
		k, err := registry.OpenKey(registry.CURRENT_USER, path+`\`+stoppedKey, registry.QUERY_VALUE)
		if err == nil {
			k.Close()
		}
		return err == nil
	}
	for _, stopped := range []bool{false, true, true, false} {
		if err := markStopped(registry.CURRENT_USER, path, stopped); err != nil {
			t.Error(err)
		}
		if there() != stopped {
			t.Errorf("the key is there: %t, want %t", there(), stopped)
		}
	}
	if err := markStopped(registry.CURRENT_USER, path, true); err != nil {
		t.Fatal(err)
	}
	// Windows only refuses keys that are to last if the one above does not.
	if _, _, err := registry.CreateKey(registry.CURRENT_USER, path+`\`+stoppedKey+`\x`, registry.QUERY_VALUE); err != windows.ERROR_CHILD_MUST_BE_VOLATILE {
		t.Errorf("the key would still be there after a boot: %v", err)
	}
	if err := markStopped(registry.CURRENT_USER, path, false); err != nil {
		t.Error(err)
	}
	if err := markStopped(registry.CURRENT_USER, path+`\none`, true); err == nil {
		t.Error("marked a service that is not there")
	}
}

// TestSettings checks what ADR-042 says about the service.
func TestSettings(t *testing.T) {
	s := ownSettings(`C:\Program Files\x\polynet.exe`)
	if want := `"C:\Program Files\x\polynet.exe" daemon`; s.command != want {
		t.Errorf("command %s, want %s", s.command, want)
	}
	if s.account != "LocalSystem" || s.start != windows.SERVICE_AUTO_START || s.delayed || !s.exitCodes {
		t.Errorf("%+v", s)
	}
	if !slices.Equal(s.needs, []string{"BFE"}) {
		t.Errorf("it needs %q", s.needs)
	}
	if s.restarts[0].Delay != 0 {
		t.Errorf("without a daemon for %v", s.restarts[0].Delay)
	}
	for i, r := range s.restarts {
		if r.Type != windows.SC_ACTION_RESTART || i > 0 && r.Delay <= s.restarts[i-1].Delay || r.Delay > 10*time.Second {
			t.Errorf("after failure %d: %+v", i+1, r)
		}
	}
	for entry := range strings.SplitSeq(strings.TrimPrefix(s.access, "D:"), ")") {
		rights, who, _ := strings.Cut(strings.TrimPrefix(entry, "(A;;"), ";;;")
		const forOthers = "0x2008d" // SERVICE_QUERY_CONFIG, QUERY_STATUS, ENUMERATE_DEPENDENTS, INTERROGATE, READ_CONTROL
		if entry != "" && who != "SY" && who != "BA" && rights != forOthers {
			t.Errorf("%s may do %s", who, rights)
		}
	}
	same := s
	same.access = "D:(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWLORC;;;AU)" // as Windows says it
	if !s.equal(same) || !same.equal(s) {
		t.Error("the same access list in other words is another one")
	}
	same.access += "(A;;RP;;;AU)"
	if s.equal(same) {
		t.Error("everybody may start it, and that makes no difference")
	}
}
