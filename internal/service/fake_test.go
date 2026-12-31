//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A version of the program is a shell script that says its version, with the
// behavior of its daemon in the name:
//
//	good     answers
//	silent   never answers
//	brief    answers for 2 seconds and then no more
//	gone     answers until it is asked for the third time
//	flapping answers for 1 second in 10, as launchd starts it again
//	wrong    answers with another version
//	stuck    answers, and takes 20 seconds to stop
//	stopping answers, and takes 5 seconds to stop
//
// The name is in front of a "-", as in good-1, or behind the "+" of a version
// that can be compared with others, as in v1.0.0+silent.
//
// If the configuration file has a setting that is new in a later one, as setting2
// is in good-2, a version waits until it has not, and says so.
func programText(version string) string {
	return fmt.Sprintf("#!/bin/sh\n[ \"$1\" = version ] && echo \"Client: %s\"\n", version)
}

func behavior(version string) string {
	if _, name, ok := strings.Cut(version, "+"); ok {
		return name
	}
	return strings.Split(version, "-")[0]
}

var (
	versionIn = regexp.MustCompile(`Client: ([^"]*)"`)
	settingIn = regexp.MustCompile(`setting(\d)`)
)

// computer is a fake: directories in a temporary one, and a launchd with at
// most one service.
type computer struct {
	t   *testing.T
	dir string // stands for the root directory

	loaded, disabled bool
	released         time.Time // when launchd forgets the service after bootout
	daemon           *process
	pids             int
	other            string // the version of a daemon that is not the service's

	// steps are the changes to files and the launchctl commands so far.
	steps []string

	// broken says which steps fail, counting from 1.
	broken func(step int) bool

	// started is called with the version of each daemon that starts.
	started func(version string)

	progress  []string
	questions []string // the programs that were asked for their version
	ignored   int      // the number of steps when signals were first ignored, or -1
}

type process struct {
	pid     int
	version string
	started time.Time
	misfit  bool // it does not know a setting
	asked   int
	ends    time.Time // zero until it is told to stop
}

var errBroken = errors.New("broken by the test")

func newComputer(t *testing.T) *computer {
	c := &computer{t: t, dir: t.TempDir(), ignored: -1}
	// TempDir uses the umask.
	if err := os.Chmod(c.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"Library", "Library/LaunchDaemons", "usr", "usr/local"} {
		c.mkdir(dir, 0o755)
	}
	return c
}

func (c *computer) path(name string) string { return filepath.Join(c.dir, name) }

const (
	programDir  = "Library/PrivilegedHelperTools"
	programName = programDir + "/polynet"
	plistDir    = "Library/LaunchDaemons"
	plistName   = plistDir + "/" + label + ".plist"
	linkName    = "usr/local/bin/polynet"

	configDir  = "Library/Application Support"
	configName = configDir + "/config.json"
	copyName   = configDir + "/.config.json.old"
)

func (c *computer) mkdir(name string, mode os.FileMode) {
	c.t.Helper()
	if err := os.Mkdir(c.path(name), 0o755); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Chmod(c.path(name), mode); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) mkdirAll(name string) {
	c.t.Helper()
	if err := os.MkdirAll(c.path(name), 0o755); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) writeFile(name, content string, mode os.FileMode) string {
	c.t.Helper()
	path := c.path(name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		c.t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		c.t.Fatal(err)
	}
	return path
}

// download puts a version where a user would have it.
func (c *computer) download(version string) string {
	c.t.Helper()
	return c.writeFile("polynet-"+version, programText(version), 0o755)
}

func (c *computer) manager() *manager {
	m := &manager{
		Options: Options{
			Answering: c.answering,
			Progress:  func(line string) { c.progress = append(c.progress, line) },
			Config:    c.path(configName),
		},
		uid: os.Getuid(), gid: os.Getgid(), top: c.dir,
		launchctl: c.launchctl,
		daemons:   c.daemons,
		// macOS takes 0.2 seconds to check a new program. TestTry has the
		// real one.
		try:       func(context.Context, string, string) error { return nil },
		versionOf: c.versionOf,
		ignoreSignals: func() {
			if c.ignored < 0 {
				c.ignored = len(c.steps)
			}
		},
		before: c.step,
	}
	m.setPaths(c.path(programName), c.path(plistName), c.path(linkName))
	return m
}

// versionOf reads what the program would say.
func (c *computer) versionOf(_ context.Context, program string) string {
	c.questions = append(c.questions, strings.TrimPrefix(program, c.dir+"/"))
	text, _ := os.ReadFile(program)
	if version := versionIn.FindSubmatch(text); version != nil {
		return string(version[1])
	}
	return ""
}

// step records a change, or refuses it.
func (c *computer) step(change string) error {
	c.checkSecret()
	c.steps = append(c.steps, strings.ReplaceAll(change, c.dir+"/", ""))
	if c.broken != nil && c.broken(len(c.steps)) {
		return errBroken
	}
	return nil
}

func (c *computer) alive() bool {
	if c.daemon != nil && !c.daemon.ends.IsZero() && !time.Now().Before(c.daemon.ends) {
		c.daemon = nil
	}
	return c.daemon != nil
}

// stopping reports whether launchd has been told to stop the service, and
// still knows it.
func (c *computer) stopping() bool {
	return !c.loaded && (c.alive() || time.Now().Before(c.released))
}

func (c *computer) daemons() ([]int, error) {
	if c.alive() {
		return []int{c.daemon.pid}, nil
	}
	return nil, nil
}

func (c *computer) answering(ctx context.Context) (string, error) {
	if c.other != "" {
		return c.other, nil
	}
	silent := errors.New("nobody answers")
	if c.alive() && c.daemon.misfit { // also while it stops, which is worse than real ones are
		return "", errUnknownSetting
	}
	if !c.alive() || !c.daemon.ends.IsZero() {
		return "", silent
	}
	d := c.daemon
	d.asked++
	switch behavior := behavior(d.version); {
	case behavior == "silent",
		behavior == "brief" && time.Since(d.started) > 2*time.Second,
		behavior == "gone" && d.asked > 2,
		behavior == "flapping" && time.Since(d.started)%(10*time.Second) > time.Second:
		return "", silent
	case behavior == "wrong":
		return "another", nil
	}
	return d.version, nil
}

func (c *computer) launchctl(_ context.Context, args ...string) (int, string, error) {
	if args[0] == "print" { // changes nothing
		switch {
		case c.loaded:
			return 0, "service = {\n\tstate = running\n}\n", nil
		case c.stopping():
			return 0, "service = {\n\tstate = SIGTERMed\n}\n", nil
		}
		return exitNotFound, "Could not find service", nil
	}
	if err := c.step("launchctl " + strings.Join(args, " ")); err != nil {
		return 0, "", err
	}
	service := "system/" + label
	switch strings.Join(args, " ") {
	case "enable " + service:
		c.disabled = false
	case "bootout " + service:
		switch {
		case c.stopping():
			return 0, "", nil
		case !c.loaded:
			return exitNoProcess, "Boot-out failed: 3: No such process", nil
		}
		c.loaded = false
		c.released = time.Now()
		if c.alive() {
			takes := 300 * time.Millisecond
			switch behavior(c.daemon.version) {
			case "stuck":
				takes = 20 * time.Second
			case "stopping":
				takes = 5 * time.Second
			}
			c.daemon.ends = time.Now().Add(takes)
			c.released = c.daemon.ends.Add(500 * time.Millisecond)
		}
	case "bootstrap system " + c.path(plistName):
		if c.stopping() {
			c.steps[len(c.steps)-1] += " (too early)"
			return 0, "", nil // but it is forgotten
		}
		if c.disabled || c.loaded || !c.startDaemon() {
			return exitIO, "Bootstrap failed: 5: Input/output error", nil
		}
	default:
		c.t.Errorf("unexpected launchctl %q", args)
	}
	return 0, "", nil
}

// startDaemon is launchd starting what the files say.
func (c *computer) startDaemon() bool {
	plist, err := os.ReadFile(c.path(plistName))
	if err != nil {
		return false
	}
	c.loaded = true
	if !strings.Contains(string(plist), "<string>"+c.path(programName)+"</string>") {
		return true
	}
	if program, err := os.ReadFile(c.path(programName)); err == nil {
		c.pids++
		c.daemon = &process{pid: c.pids, version: versionIn.FindStringSubmatch(string(program))[1], started: time.Now()}
		for _, setting := range settingIn.FindAllStringSubmatch(c.config(), -1) {
			_, number, _ := strings.Cut(c.daemon.version, "-")
			c.daemon.misfit = c.daemon.misfit || number < setting[1]
		}
		if c.started != nil {
			c.started(c.daemon.version)
		}
	}
	return true
}

// config returns what is in the configuration file, "" if there is none.
func (c *computer) config() string {
	content, _ := os.ReadFile(c.path(configName))
	return string(content)
}

// setConfig replaces the configuration file, as a daemon does. It does not wait
// for the disk, which takes most of the time in these tests.
func (c *computer) setConfig(content string) {
	c.t.Helper()
	if !exists(c.path(configDir)) {
		c.mkdir(configDir, 0o700)
	}
	if err := os.Rename(c.writeFile(configName+".new", content, 0o600), c.path(configName)); err != nil {
		c.t.Fatal(err)
	}
}

// checkSecret checks that nobody else can read the copy of the configuration
// file.
func (c *computer) checkSecret() {
	c.t.Helper()
	if info, err := os.Lstat(c.path(copyName)); err == nil && info.Mode() != 0o600 {
		c.t.Errorf("the copy of the configuration file has mode %v", info.Mode())
	}
}

// reboot is what a power cut and a boot do.
func (c *computer) reboot() {
	c.loaded, c.daemon, c.released = false, nil, time.Time{}
	if !c.disabled {
		c.startDaemon()
	}
}

// installed returns the version of the program that is installed, "" if none
// is.
func (c *computer) installed() string {
	program, err := os.ReadFile(c.path(programName))
	if err != nil {
		return ""
	}
	return versionIn.FindStringSubmatch(string(program))[1]
}

// runs returns the version that answers, "" if none does.
func (c *computer) runs() string {
	v, _ := c.answering(context.Background())
	return v
}

// list returns every file, directory and link below the root directory, except
// for downloads, with its mode, and the target of a link.
func (c *computer) list() string {
	c.t.Helper()
	var out strings.Builder
	err := filepath.Walk(c.dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path, c.dir+"/")
		if path == c.dir || strings.HasPrefix(name, "polynet-") {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, _ := os.Readlink(path)
			fmt.Fprintf(&out, "link %s -> %s\n", name, strings.TrimPrefix(target, c.dir+"/"))
		} else {
			fmt.Fprintf(&out, "%v %s\n", info.Mode(), name)
		}
		return nil
	})
	if err != nil {
		c.t.Fatal(err)
	}
	return out.String()
}

const (
	listEmpty = `drwxr-xr-x Library
drwxr-xr-x Library/LaunchDaemons
drwxr-xr-x usr
drwxr-xr-x usr/local
`
	listInstalled = `drwxr-xr-x Library
drwxr-xr-x Library/LaunchDaemons
-rw-r--r-- Library/LaunchDaemons/io.github.liangbai2333.polynet.plist
drwxr-xr-x Library/PrivilegedHelperTools
-rwxr-xr-x Library/PrivilegedHelperTools/polynet
drwxr-xr-x usr
drwxr-xr-x usr/local
drwxr-xr-x usr/local/bin
link usr/local/bin/polynet -> Library/PrivilegedHelperTools/polynet
`
	listUninstalled = `drwxr-xr-x Library
drwxr-xr-x Library/LaunchDaemons
drwxr-xr-x Library/PrivilegedHelperTools
drwxr-xr-x usr
drwxr-xr-x usr/local
drwxr-xr-x usr/local/bin
`
)

func (c *computer) checkList(want string) {
	c.t.Helper()
	if got := c.list(); got != want {
		c.t.Errorf("files:\n%s\nwant:\n%s", got, want)
	}
}

// checkRuns checks that version is completely installed, and answers.
func (c *computer) checkRuns(version string) {
	c.t.Helper()
	if got := c.runs(); got != version || !c.loaded || c.disabled {
		c.t.Errorf("version %q answers, want %q; loaded %t, disabled %t", got, version, c.loaded, c.disabled)
	}
	program, _ := os.ReadFile(c.path(programName))
	if string(program) != programText(version) {
		c.t.Errorf("the installed program is\n%s\nwant version %s", program, version)
	}
	plist, _ := os.ReadFile(c.path(plistName))
	if string(plist) != string(plistContent(c.path(programName))) {
		c.t.Errorf("the plist is\n%s", plist)
	}
}

// install installs a version, and forgets the steps before that.
func (c *computer) install(version string) (Installed, error) {
	c.t.Helper()
	return c.installFrom(c.download(version), version)
}

func (c *computer) installFrom(path, version string) (Installed, error) {
	c.t.Helper()
	c.steps, c.progress, c.ignored = nil, nil, -1
	return c.manager().install(c.t.Context(), path, version)
}

func (c *computer) mustInstall(version string) {
	c.t.Helper()
	if res, err := c.install(version); err != nil || res.Unchanged || res.NoCommand != nil {
		c.t.Fatalf("installing %s: %+v, %v", version, res, err)
	}
	c.checkRuns(version)
	c.checkList(listInstalled)
}
