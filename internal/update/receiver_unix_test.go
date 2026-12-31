//go:build unix

package update

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// program returns a program that prints result, after commands.
func (h *host) program(result string, commands ...string) string {
	return fmt.Sprintf("#!/bin/sh\nout='%s'\n: >\"$out/started\"\n%s\nprintf '%%s' '%s'\n", h.out, strings.Join(commands, "\n"), result)
}

// untilTold is a command that waits for proceed.
const untilTold = `while [ ! -e "$out/proceed" ]; do sleep 0.05; done`

func checkRunnable(t *testing.T, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || info.Mode() != 0o700 {
		t.Errorf("the program is %v, %v", info, err)
	}
}

// TestInstallation checks how the program is started.
func TestInstallation(t *testing.T) {
	t.Setenv("POLYNET_TEST_VARIABLE", "of the daemon")
	h := newHost(t)
	// The daemon's own input and errors. A test does not have any.
	standard := func(name, content string) (*os.File, func() string) {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f, func() string {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			return string(data)
		}
	}
	defer func(in, out, err *os.File) { os.Stdin, os.Stdout, os.Stderr = in, out, err }(os.Stdin, os.Stdout, os.Stderr)
	os.Stdin, _ = standard("stdin", "input of the daemon")
	stdout, stdoutText := standard("stdout", "")
	stderr, stderrText := standard("stderr", "")
	os.Stdout, os.Stderr = stdout, stderr

	r := h.start(oldVersion)
	h.send(r, h.program(`{"result": 1}`,
		`printf '%s\n' "$0" "$@" >"$out/args"`,
		`/usr/bin/env >"$out/env"`,
		`pwd >"$out/dir"`,
		`cat >"$out/stdin"`,
		`echo "an error" >&2`,
		`echo $$ >"$out/pid.new"; mv "$out/pid.new" "$out/pid"`,
		untilTold))
	h.waitFor("the process", func() bool { return h.trace("pid") != "none" })

	if got, want := h.trace("args"), filepath.Join(h.state, folder, programFile)+"\ninstall\n--json\n"; got != want {
		t.Errorf("arguments %q, want %q", got, want)
	}
	var env []string
	for line := range strings.Lines(h.trace("env")) {
		// The shell adds these itself.
		if name, _, _ := strings.Cut(line, "="); name != "PWD" && name != "SHLVL" && name != "_" && name != "OLDPWD" {
			env = append(env, strings.TrimSpace(line))
		}
	}
	if want := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}; !slices.Equal(env, want) {
		t.Errorf("environment %q, want %q", env, want)
	}
	if got := h.trace("dir"); got != "/\n" {
		t.Errorf("directory %q", got)
	}
	if got := h.trace("stdin"); got != "" {
		t.Errorf("standard input %q", got)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(h.trace("pid")))
	if err != nil {
		t.Fatal(err)
	}
	if sid, err := unix.Getsid(pid); err != nil || sid != pid {
		t.Errorf("process %d is in session %d, %v; it needs its own", pid, sid, err)
	}
	h.proceed()
	h.waitIdle(r)
	if got := stdoutText() + stderrText(); got != "" {
		t.Errorf("the daemon printed %q", got)
	}
	if got, err := os.ReadFile(filepath.Join(h.state, folder, resultFile)); err != nil || string(got) != `{"result": 1}` {
		t.Errorf("result %q, %v", got, err)
	}
	// It must not stay as a zombie either.
	h.waitFor("the end of the process", func() bool { return unix.Kill(pid, 0) == unix.ESRCH })
}
