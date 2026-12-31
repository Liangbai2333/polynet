package osnet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// scutilTimeout bounds each use of scutil: configd may be stuck.
const scutilTimeout = 2 * time.Second

// scutilPath is a variable for the tests.
var scutilPath = "/usr/sbin/scutil"

func scutilCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, scutilPath, args...)
	cmd.Env = []string{}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// scutilShow returns what scutil prints for these commands.
func scutilShow(ctx context.Context, commands string) (string, error) {
	cmd := scutilCommand(ctx)
	cmd.Stdin = strings.NewReader(commands)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("scutil: %w", err)
	}
	return string(out), nil
}

// scutilSession is a scutil that keeps running. Its only stdin writer is in
// this daemon, so even SIGKILL leads to EOF, and scutil exits.
type scutilSession struct {
	process *os.Process
	input   *os.File
	done    chan struct{}
}

// startScutil starts a session that prints to stdout, nil for nowhere.
func startScutil(stdout *os.File) (*scutilSession, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	cmd := scutilCommand(context.Background())
	cmd.Stdin = r
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if err := cmd.Start(); err != nil {
		w.Close()
		return nil, fmt.Errorf("start scutil: %w", err)
	}
	s := &scutilSession{process: cmd.Process, input: w, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(s.done)
	}()
	return s, nil
}

// Keep each write within Darwin's PIPE_BUF. A daemon crash must never
// leave scutil with an "add" line missing its "temporary" suffix.
func (s *scutilSession) write(commands string, deadline time.Time) error {
	if err := s.input.SetWriteDeadline(deadline); err != nil {
		return err
	}
	for line := range strings.Lines(commands) {
		if len(line) > 512 {
			return errors.New("scutil command exceeds atomic write size")
		}
		if _, err := s.input.WriteString(line); err != nil {
			return err
		}
	}
	return nil
}

func (s *scutilSession) exited() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
	}
}

func (s *scutilSession) stop(ctx context.Context) error {
	s.input.Close()
	select {
	case <-s.done:
		return nil
	case <-time.After(300 * time.Millisecond):
	case <-ctx.Done():
	}
	if err := s.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("kill scutil: %w", err)
	}
	select {
	case <-s.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for scutil exit: %w", ctx.Err())
	}
}
