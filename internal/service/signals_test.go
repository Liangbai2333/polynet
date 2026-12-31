//go:build unix

package service

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
)

// signalsEnv makes TestSignalsHelper do its part: what to do and where.
const signalsEnv = "POLYNET_TEST_SIGNALS"

// TestSignals has a process update or remove the service. As soon as it stops
// the daemon, everything happens to the process that happens if its terminal
// goes away or the user loses patience.
func TestSignals(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for what, left := range map[string]string{"install": listInstalled, "uninstall": listUninstalled} {
		t.Run(what, func(t *testing.T) {
			c := newComputer(t)
			cmd := exec.Command(exe, "-test.run=^TestSignalsHelper$")
			cmd.Env = append(os.Environ(), signalsEnv+"="+what+" "+c.dir)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for lines := bufio.NewScanner(stdout); lines.Scan(); {
				if strings.HasPrefix(lines.Text(), "Stopping the daemon.") {
					break
				}
			}
			stdout.Close()
			if err := cmd.Wait(); err != nil {
				t.Errorf("%v\n%s", err, stderr.String())
			}
			c.checkList(left)
			if v := c.installed(); what == "install" && v != "good-2" {
				t.Errorf("version %q is installed", v)
			}
		})
	}
}

func TestSignalsHelper(t *testing.T) {
	what, dir, ok := strings.Cut(os.Getenv(signalsEnv), " ")
	if !ok {
		t.Skip("run by TestSignals")
	}
	// Like cli.Main.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	synctest.Test(t, func(t *testing.T) {
		c := &computer{t: t, dir: dir, ignored: -1}
		c.mustInstall("good-1")
		m := c.manager()
		m.ignoreSignals = ignoreSignals
		m.Progress = func(line string) { fmt.Println(line) }
		m.launchctl = func(ctx context.Context, args ...string) (int, string, error) {
			if args[0] == "bootout" {
				// Until TestSignals has closed its end, which causes SIGPIPE.
				for {
					if _, err := os.Stdout.WriteString("\n"); err != nil {
						break
					}
				}
				for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM} {
					syscall.Kill(os.Getpid(), sig)
				}
				// Ctrl-C and a terminal that goes away reach launchctl too.
				if err := exec.Command("/bin/sh", "-c", "kill -INT $$ && kill -HUP $$ && kill -TERM $$").Run(); err != nil {
					fmt.Fprintln(os.Stderr, "a child process:", err)
					t.Fail()
				}
			}
			return c.launchctl(ctx, args...)
		}
		var err error
		if what == "install" {
			_, err = m.install(ctx, c.download("good-2"), "good-2")
		} else {
			_, err = m.uninstall(ctx)
		}
		if err != nil {
			// Nobody reads what the test prints.
			fmt.Fprintln(os.Stderr, err)
			t.Fail()
		}
	})
}
