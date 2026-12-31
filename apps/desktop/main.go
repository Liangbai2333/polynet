// Polynet is the app for Windows. It shows what the background service does and
// asks it for changes; without the app the networks go on.
//
// It is built with `mise run app` in this directory. With -sample it has a
// made-up service and also runs on a Mac, which is the quickest way to try a
// change: go run . -sample
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/daemon"
	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/apps/desktop/internal/view"
	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/service"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "polynet:", err)
		os.Exit(1)
	}
}

func run() error {
	sample := flag.Bool("sample", false, "show made-up networks")
	socket := flag.String("socket", "", "the local API of a daemon that runs with --dev")
	flag.Parse()

	mygo.App.SetLanguages(text.Languages...)
	if !mygo.App.RequestSingleInstanceLock() {
		return nil // the app that runs already shows its window
	}

	var d model.Daemon
	configFile := ""
	switch {
	case *sample:
		d = fixtures.NewDaemon(fixtures.Status())
	case *socket != "":
		d = daemon.New(*socket)
	case runtime.GOOS != "windows":
		// Or else it would use the daemon that is installed on this Mac.
		return fmt.Errorf("on this system it needs -sample or -socket")
	default:
		paths, err := config.DefaultPaths(false)
		if err != nil {
			return err
		}
		d, configFile = daemon.New(paths.Socket), paths.Config
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := newApp(ctx, d, installed)
	a.view.ConfigFile = configFile
	a.view.Version = version()
	// Only a release has a version like 0.2.0. That of mygo.json, 0.0.0, is none.
	updates := a.state.Updates
	updates.Current, _ = release.Parse(a.view.Version)
	if *sample {
		a.state.OpenPage = func(string) error { return nil } // nobody can log in there
		a.state.OpenLicenses = func() error { return nil }
		updates.Latest = func(_ context.Context, this release.Version) (release.Version, error) {
			this[0]++
			return this, nil
		}
	} else {
		a.state.OpenPage = mygo.Shell.OpenExternal
		if exe, err := os.Executable(); err == nil {
			a.state.OpenLicenses = openLicenses(exe, mygo.Shell.OpenPath)
		}
		if dir, err := os.UserConfigDir(); err == nil {
			updates.File = filepath.Join(dir, "Polynet", "preferences.json") // installer/polynet.nsi deletes it
		}
	}
	mygo.App.OnSecondInstance(func([]string, string) { a.open() })
	mygo.App.OnWindowAllClosed(func() {}) // the tray icon stays
	mygo.App.WhenReady(a.start)
	return mygo.App.Run()
}

// openLicenses opens the file that installer/polynet.nsi puts beside the app, and
// no other. Nil if the app has none, as go build makes it.
func openLicenses(exe string, open func(path string) error) func() error {
	path := filepath.Join(filepath.Dir(exe), "Licenses.txt")
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return func() error { return open(path) }
}

type app struct {
	state  *state.App
	view   *view.View
	window *mygo.Window // nil while it is closed
	panel  *mygo.Window
	tray   *mygo.Tray
}

func newApp(ctx context.Context, d model.Daemon, installed func() bool) *app {
	a := &app{state: state.New(ctx, d, installed, mygo.RunOnMain)}
	a.view = &view.View{App: a.state, OpenWindow: a.open}
	return a
}

func (a *app) start() {
	a.state.Follow()
	a.state.Updates.Follow()
	if err := a.addTray(); err != nil {
		fmt.Fprintln(os.Stderr, "polynet: no tray icon:", err)
	}
	a.open()
	// The main window says why something did not work, also if it was asked for in
	// the panel.
	ui.Watch(a.state.Failure.Get, func(err, _ *model.DaemonError) {
		if err != nil && (a.panel != nil || a.window == nil) {
			a.open()
		}
	})
}

// open shows the main window.
func (a *app) open() {
	if a.panel != nil {
		a.panel.Close()
	}
	if a.window == nil {
		// A large scale on a small screen leaves less room than it wants. Without its
		// upper edge nobody could move or close it.
		area := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
		width, height := min(view.WindowWidth, area.Width), min(view.WindowHeight, area.Height)
		a.window = mygo.NewWindow(mygo.WindowOptions{
			Title: text.AppName(), Width: width, Height: height, UseContentSize: true, MinWidth: width, MinHeight: height,
			TitleBarStyle: mygo.TitleBarHidden, Content: ui.View(a.view.Window),
		})
		a.window.OnClosed(a.closed)
	}
	a.window.Show()
	a.window.Focus()
}

func (a *app) closed() {
	a.window = nil
	// They have been read.
	a.state.Failure.Set(nil)
	a.state.Updates.Answer.Set(state.NoAnswer)
	a.state.About.Set(false)
	// What was only filled in goes with the window. A network that is being joined
	// goes on without it, and its form is still there for who comes back.
	if a.state.Joining.Peek() == nil {
		a.state.Sheet.Set(state.Sheet{})
	}
}

// version is that of the installer, which installer/build.sh passes to the app. The
// app alone, as go build makes it, has the one that Go gives it.
func version() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return ""
}

// installed says whether the background service is on this computer. Only the one
// for Windows is asked: on another system the daemon was started by hand.
func installed() bool {
	return runtime.GOOS != "windows" || service.Status(context.Background()) != service.NotInstalled
}
