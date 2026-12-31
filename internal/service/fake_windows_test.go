package service

import (
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/osnet/wintun"
)

// A version of the program is a text that says its version, with the behavior of
// its daemon in the name:
//
//	good     answers
//	silent   never answers
//	brief    answers for 2 seconds and then no more
//	exits    ends as soon as it has started
//	crashing answers for a second and then ends, each time
//	wrong    answers with another version
//	stuck    answers, and does not stop when it is told to
//	stopping answers, and takes 5 seconds to stop
//	slow     takes 16 seconds to start, as when Wintun has to try twice
//
// The name is in front of a "-", as in good-1, or behind the "+" of a version that
// can be compared with others, as in v1.0.0+silent.
//
// If the configuration file has a setting that is new in a later one, as setting2
// is in good-2, a version waits until it has not, and says so.
func programText(version string) string { return "Client: " + version + "\n" }

func behavior(version string) string {
	if _, name, ok := strings.Cut(version, "+"); ok {
		return name
	}
	return strings.Split(version, "-")[0]
}

var (
	versionIn = regexp.MustCompile(`Client: (.*)\n`)
	settingIn = regexp.MustCompile(`setting(\d)`)
)

// computer is a fake: folders in a temporary one, a part of the user's own
// registry, and a Windows with at most one service.
type computer struct {
	t   *testing.T
	dir string // stands for the root of the disk

	service *settings // nil if there is none
	stopped bool      // whether it is marked as stopped
	daemon  *process
	due     time.Time // when Windows starts the service again; zero if it does not
	failed  bool      // the last daemon ended by itself
	fails   int       // how often in a row it did
	held    bool      // a program has the service open, so that it cannot go
	deleted bool      // it is to go as soon as nobody has it open
	pids    int
	other   string // the version of a daemon that is not the service's

	blocked, allowed, inbound bool // the firewall's rules
	dns                       bool // there are DNS settings from a daemon

	path      searchPath
	announced int
	later     []string // what Windows is to delete at the next boot

	// steps are the changes so far.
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
	misfit  bool      // it does not know a setting
	ends    time.Time // zero until it is told to stop
	told    bool
}

var errBroken = errors.New("broken by the test")

const (
	programDir  = `Program Files\Polynet`
	programPath = programDir + `\polynet.exe`
	dllPath     = programDir + `\wintun.dll`

	configDir  = "ProgramData"
	configName = configDir + `\config.json`
	copyName   = configDir + `\.config.json.old`

	otherPath = `C:\Windows;%SystemRoot%\x;"C:\a;b"`
)

func newComputer(t *testing.T) *computer {
	c := &computer{t: t, dir: t.TempDir(), ignored: -1}
	c.mkdir("Program Files")
	name := `Software\polynet-test-` + rand.Text()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, name, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		k.Close()
		if err := registry.DeleteKey(registry.CURRENT_USER, name); err != nil {
			t.Error(err)
		}
	})
	if err := k.SetExpandStringValue(pathValue, otherPath); err != nil {
		t.Fatal(err)
	}
	c.path = searchPath{registry.CURRENT_USER, name, func() { c.announced++ }}
	return c
}

func (c *computer) at(name string) string { return filepath.Join(c.dir, name) }

func (c *computer) mkdir(name string) {
	c.t.Helper()
	if err := os.Mkdir(c.at(name), 0o755); err != nil {
		c.t.Fatal(err)
	}
}

func (c *computer) writeFile(name, content string) string {
	c.t.Helper()
	path := c.at(name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		c.t.Fatal(err)
	}
	return path
}

// download puts a version where a user would have it.
func (c *computer) download(version string) string {
	c.t.Helper()
	return c.writeFile("polynet-"+version, programText(version))
}

func (c *computer) manager() *manager {
	m := &manager{
		Options: Options{
			Answering: c.answering,
			Progress:  func(line string) { c.progress = append(c.progress, line) },
			Config:    c.at(configName),
		},
		own: true, top: c.dir,
		services: c, path: c.path, firewall: (*fakeFirewall)(c),
		cleanDNS: func() error { c.dns = false; return nil },
		console:  &console{},
		deleteAtBoot: func(path string) {
			c.later = append(c.later, strings.TrimPrefix(path, c.dir+`\`))
		},
		try:       func(context.Context, string, string) error { return nil },
		versionOf: c.versionOf,
		ignoreSignals: func() {
			if c.ignored < 0 {
				c.ignored = len(c.steps)
			}
		},
		before: c.step,
	}
	m.setPaths(c.at(programDir), wintun.FileName)
	m.settings = ownSettings(m.program.path)
	return m
}

// versionOf reads what the program would say.
func (c *computer) versionOf(_ context.Context, program string) string {
	c.questions = append(c.questions, strings.TrimPrefix(program, c.dir+`\`))
	text, _ := os.ReadFile(program)
	if version := versionIn.FindSubmatch(text); version != nil {
		return string(version[1])
	}
	return ""
}

// step records a change, or refuses it.
func (c *computer) step(change string) error {
	c.checkSecret()
	c.steps = append(c.steps, strings.ReplaceAll(change, c.dir+`\`, ""))
	if c.broken != nil && c.broken(len(c.steps)) {
		return errBroken
	}
	return nil
}

type fakeFirewall computer

func (f *fakeFirewall) allow(program string) error {
	if program != (*computer)(f).at(programPath) {
		f.t.Errorf("a rule for %s", program)
	}
	f.blocked, f.allowed = false, true
	return nil
}

func (f *fakeFirewall) remove(string) error { f.blocked, f.allowed = false, false; return nil }

func (f *fakeFirewall) closeInbound() error { f.inbound = false; return nil }

// alive has Windows do what was due by now, and reports whether there is a daemon.
func (c *computer) alive() bool {
	for now := time.Now(); ; {
		if d := c.daemon; d != nil {
			end := d.end()
			if end.IsZero() || now.Before(end) {
				return true
			}
			c.gone(!d.told, end)
		}
		if c.due.IsZero() || now.Before(c.due) {
			return false
		}
		due := c.due
		c.due = time.Time{}
		if c.stopped || c.service == nil || c.deleted || c.startDaemon(due) != nil {
			c.failed = false // it started, saw that, and ended
		}
	}
}

// end returns when the daemon ends, or zero.
func (d *process) end() time.Time {
	switch behavior := behavior(d.version); {
	case !d.ends.IsZero():
		return d.ends
	case behavior == "exits":
		return d.started
	case behavior == "crashing":
		return d.started.Add(time.Second)
	}
	return time.Time{}
}

// gone is Windows finding out at a moment that the daemon has ended.
func (c *computer) gone(failed bool, at time.Time) {
	c.daemon, c.failed = nil, failed
	if failed {
		c.dns, c.inbound = true, true
		c.due = at.Add(c.service.restarts[min(c.fails, len(c.service.restarts)-1)].Delay)
		c.fails++
	}
}

func (c *computer) report() (report, error) {
	c.alive()
	r := report{there: c.service != nil && !c.deleted, state: svc.Stopped, failed: c.failed && !c.stopped}
	if d := c.daemon; d != nil {
		r.pid, r.state = d.pid, svc.Running
		switch {
		case d.told:
			r.state = svc.StopPending
		case !d.ready():
			r.state = svc.StartPending
		}
	}
	return r, nil
}

func (d *process) ready() bool {
	return behavior(d.version) != "slow" || time.Since(d.started) >= 16*time.Second
}

func (c *computer) settings() (settings, bool, error) {
	if c.service == nil {
		return settings{}, false, nil
	}
	return *c.service, true, nil
}

func (c *computer) configure(s settings) error {
	if c.deleted {
		return windows.ERROR_SERVICE_MARKED_FOR_DELETE
	}
	c.service = &s
	return nil
}

func (c *computer) markStopped(stopped bool) error {
	if c.service == nil {
		return registry.ErrNotExist
	}
	c.stopped = stopped
	return nil
}

func (c *computer) start() error {
	switch {
	case c.service == nil:
		return windows.ERROR_SERVICE_DOES_NOT_EXIST
	case c.deleted, c.service.start != windows.SERVICE_AUTO_START:
		return windows.ERROR_SERVICE_DISABLED
	case c.alive():
		return windows.ERROR_SERVICE_ALREADY_RUNNING
	}
	c.stopped, c.fails = false, 0
	return c.startDaemon(time.Now())
}

func (c *computer) stop() error {
	if c.alive() && !c.daemon.told && c.daemon.ready() {
		c.daemon.told = true
		takes := 300 * time.Millisecond
		switch behavior(c.daemon.version) {
		case "stuck":
			takes = 1000 * time.Hour
		case "stopping":
			takes = 5 * time.Second
		}
		c.daemon.ends = time.Now().Add(takes)
	}
	return nil
}

func (c *computer) end(pid int) error {
	if !c.alive() || c.daemon.pid != pid {
		return errors.New("no such process")
	}
	c.gone(true, time.Now())
	return nil
}

func (c *computer) remove() error {
	if c.deleted = c.held; !c.held {
		c.service, c.stopped, c.failed, c.due = nil, false, false, time.Time{}
	}
	return nil
}

func (c *computer) close() {}

// startDaemon is Windows starting what the service says.
func (c *computer) startDaemon(at time.Time) error {
	if c.service.command != `"`+c.at(programPath)+`" daemon` {
		return windows.ERROR_FILE_NOT_FOUND
	}
	program, err := os.ReadFile(c.at(programPath))
	if err != nil {
		return windows.ERROR_FILE_NOT_FOUND
	}
	if dll, err := os.ReadFile(c.at(dllPath)); err != nil || string(dll) != string(wintun.DLL) && string(dll) != "old" {
		c.t.Errorf("a daemon starts with a library of %d bytes, %v", len(dll), err)
	}
	c.pids++
	c.failed, c.dns, c.inbound = false, false, false
	c.daemon = &process{pid: c.pids, version: versionIn.FindStringSubmatch(string(program))[1], started: at}
	for _, setting := range settingIn.FindAllStringSubmatch(c.config(), -1) {
		_, number, _ := strings.Cut(c.daemon.version, "-")
		c.daemon.misfit = c.daemon.misfit || number < setting[1]
	}
	if c.started != nil {
		c.started(c.daemon.version)
	}
	return nil
}

func (c *computer) answering(context.Context) (string, error) {
	if c.other != "" {
		return c.other, nil
	}
	silent := errors.New("nobody answers")
	if c.alive() && c.daemon.misfit { // also while it stops, which is worse than real ones are
		return "", errUnknownSetting
	}
	if !c.alive() || c.daemon.told || !c.daemon.ready() {
		return "", silent
	}
	d := c.daemon
	switch behavior := behavior(d.version); {
	case behavior == "silent", behavior == "brief" && time.Since(d.started) > 2*time.Second:
		return "", silent
	case behavior == "wrong":
		return "another", nil
	}
	return d.version, nil
}

// config returns what is in the configuration file, "" if there is none.
func (c *computer) config() string {
	content, _ := os.ReadFile(c.at(configName))
	return string(content)
}

// setConfig replaces the configuration file, as a daemon does.
func (c *computer) setConfig(content string) {
	c.t.Helper()
	if !exists(c.at(configDir)) {
		c.mkdir(configDir)
	}
	if err := os.Rename(c.writeFile(configName+".new", content), c.at(configName)); err != nil {
		c.t.Fatal(err)
	}
}

// checkSecret checks that nobody else can read the copy of the configuration
// file.
func (c *computer) checkSecret() {
	c.t.Helper()
	if exists(c.at(copyName)) {
		filestest.Private(c.t, c.at(copyName))
	}
}

// reboot is what a power cut and a boot do.
func (c *computer) reboot() {
	c.daemon, c.due, c.stopped, c.failed, c.fails = nil, time.Time{}, false, false, 0
	if c.deleted {
		c.service, c.deleted, c.held = nil, false, false
	}
	if c.service != nil && c.service.start == windows.SERVICE_AUTO_START {
		c.startDaemon(time.Now())
	}
}

// installed returns the version of the program that is installed, "" if none is.
func (c *computer) installed() string {
	program, err := os.ReadFile(c.at(programPath))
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

// list returns every file and folder in Program Files, whether others can change
// it, and what is in PATH, the firewall and the DNS settings.
func (c *computer) list() []string {
	c.t.Helper()
	var out []string
	root := c.at("Program Files")
	err := filepath.WalkDir(root, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		name := strings.TrimPrefix(path, root+`\`)
		if err := files.CheckShared(path, true); err != nil {
			name += ": " + err.Error()
		}
		out = append(out, name)
		return nil
	})
	if err != nil {
		c.t.Fatal(err)
	}
	if list := c.pathList(); list != otherPath {
		out = append(out, "PATH "+strings.Replace(strings.Replace(list, otherPath, "", 1), c.dir+`\`, "", 1))
	}
	for what, is := range map[string]bool{"service": c.service != nil, "allowed": c.allowed, "blocked": c.blocked} {
		if is {
			out = append(out, what)
		}
	}
	slices.Sort(out)
	return out
}

func (c *computer) pathList() string {
	k, err := registry.OpenKey(c.path.root, c.path.key, registry.QUERY_VALUE)
	if err != nil {
		c.t.Fatal(err)
	}
	defer k.Close()
	list, kind, err := k.GetStringValue(pathValue)
	if err != nil || kind != registry.EXPAND_SZ {
		c.t.Errorf("PATH is %q, of type %d, %v", list, kind, err)
	}
	return list
}

var listInstalled = []string{`PATH ;Program Files\Polynet`, "Polynet", `Polynet\polynet.exe`, `Polynet\wintun.dll`, "allowed", "service"}

func (c *computer) checkList(want ...string) {
	c.t.Helper()
	if got := c.list(); !slices.Equal(got, want) {
		c.t.Errorf("there is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// checkNothing checks that nothing is left of Polynet.
func (c *computer) checkNothing() {
	c.t.Helper()
	c.checkList()
	if c.alive() || c.dns || c.inbound {
		c.t.Errorf("running %t, DNS settings %t, firewall open %t", c.alive(), c.dns, c.inbound)
	}
}

// checkRuns checks that version is completely installed, and answers.
func (c *computer) checkRuns(version string) {
	c.t.Helper()
	if got := c.runs(); got != version {
		c.t.Errorf("version %q answers, want %q", got, version)
	}
	if got := c.installed(); got != version {
		c.t.Errorf("version %q is installed, want %q", got, version)
	}
	if c.service == nil || c.stopped || !c.service.equal(ownSettings(c.at(programPath))) {
		c.t.Errorf("the service is marked as stopped: %t, set up like %+v", c.stopped, c.service)
	}
	if dll, err := os.ReadFile(c.at(dllPath)); string(dll) != string(wintun.DLL) {
		c.t.Errorf("the library has %d bytes, %v", len(dll), err)
	}
}

// install installs a version, and forgets the steps before that.
func (c *computer) install(version string) (Installed, error) {
	c.t.Helper()
	c.steps, c.progress, c.ignored = nil, nil, -1
	return c.manager().install(c.t.Context(), c.download(version), version)
}

func (c *computer) mustInstall(version string) {
	c.t.Helper()
	if res, err := c.install(version); err != nil || res != (Installed{}) {
		c.t.Fatalf("installing %s: %+v, %v", version, res, err)
	}
	c.checkRuns(version)
	c.checkList(listInstalled...)
}
