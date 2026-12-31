package view

import (
	"flag"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

func TestMain(m *testing.M) {
	mygo.App.SetLanguages(text.Languages...) // as main does
	os.Exit(m.Run())
}

// testView is a View whose daemon is made up. What it does happens at once, on
// the goroutine of the test.
type testView struct {
	*View
	daemon *fixtures.Daemon
	// installed says whether the background service is on this computer.
	installed bool
	opened    int // how often the main window was asked for
	closed    int // and the panel to go away
}

func newView(t *testing.T, s model.Status) *testView {
	v := &testView{daemon: fixtures.NewDaemon(s), installed: true}
	app := state.New(t.Context(), v.daemon, func() bool { return v.installed }, func(f func()) { f() })
	app.Go = func(f func()) { f() }
	app.UsesTraffic = false // which nothing would end
	v.View = &View{App: app, OpenWindow: func() { v.opened++ }, ConfigFile: `C:\ProgramData\Polynet\config.json`}
	v.answer(s)
	return v
}

// answer is what the daemon says now.
func (v *testView) answer(s model.Status) {
	v.Connection.Set(model.Connection{Kind: model.Answering, Status: s})
	v.Traffic.Set(fixtures.Meter(s))
}

// lose has the daemon not answer any more, because of this.
func (v *testView) lose(k model.ErrorKind) {
	c := v.Connection.Peek()
	c.Kind, c.Err = model.Lost, &model.DaemonError{Kind: k, Text: "rpc error: something that nobody expects"}
	v.Connection.Set(c)
}

// sync tells the view what the made-up daemon has changed.
func (v *testView) sync(t *testing.T) {
	for s := range v.daemon.WatchStatus(t.Context()) {
		v.answer(s)
		return
	}
}

// screen is a picture to draw. Each area of the app lists its own in a file
// screens_<area>_test.go; the names begin with the number that the same picture
// of the Mac app has (apps/macos, mise run snapshots).
type screen struct {
	name          string
	width, height float32
	// show prepares the view, and returns what to draw. After, if it is there, is
	// done once that is on the screen.
	show  func(t *testing.T) func()
	after func(tt *ui.Tester)
	// moves says that something goes on moving, such as the dot of a network that
	// is connecting.
	moves bool
}

func (s screen) moving() screen {
	s.moves = true
	return s
}

// window is the main window with this daemon. Change may be nil.
func window(name string, s model.Status, change func(v *testView)) screen {
	return screen{name: name, width: WindowWidth, height: WindowHeight, show: func(t *testing.T) func() {
		v := newView(t, s)
		if change != nil {
			change(v)
		}
		return v.Window
	}}
}

// panel is the panel over the tray icon.
func panel(name string, s model.Status, change func(v *testView)) screen {
	var content ui.Element
	sc := screen{name: name, width: PanelWidth, height: 520}
	sc.show = func(t *testing.T) func() {
		v := newView(t, s)
		if change != nil {
			change(v)
		}
		return func() { ui.Column().Ref(&content).Style(style.NoShrink(true)).Children(v.Panel(func() {})) }
	}
	// Windows makes the panel as high as its contents.
	sc.after = func(tt *ui.Tester) { tt.Resize(PanelWidth, content.Bounds().H) }
	return sc
}

var screens []screen

// show draws a view as Windows would: with the buttons of the window at the top
// right.
func show(t *testing.T, sc screen, language string, dark bool) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(sc.show(t), sc.width, sc.height)
	tt.SetLocale(language)
	tt.SetDark(dark)
	tt.SetScale(2)
	if sc.width == WindowWidth {
		tt.SetTitleBar(ui.TitleBar{Height: 32, Right: 138, Bottom: 32})
	}
	tt.Advance(2 * time.Second)
	if sc.after != nil {
		sc.after(tt)
		tt.Advance(2 * time.Second)
	}
	return tt
}

var snapshots = flag.String("snapshots", "", "draw every screen into this folder")

// TestScreens draws every screen in both languages, light and dark. With -short,
// as with the race detector, which is slow, once each and in turns.
func TestScreens(t *testing.T) {
	seen := map[string]bool{}
	turn := 0
	for i, sc := range screens {
		if seen[sc.name] {
			t.Errorf("%s is there twice", sc.name)
		}
		seen[sc.name] = true
		for _, language := range text.Languages {
			for _, dark := range []bool{false, true} {
				if turn++; testing.Short() && turn%4 != i%4 {
					continue
				}
				name := sc.name + map[bool]string{false: "-light", true: "-dark"}[dark]
				t.Run(language+"/"+name, func(t *testing.T) {
					tt := show(t, sc, language, dark)
					if u := tt.Untracked(); len(u) > 0 {
						t.Errorf("read once, so it never changes: %v", u)
					}
					if d := tt.DisposedMemos(); len(d) > 0 {
						t.Errorf("used after it was gone: %v", d)
					}
					if tt.Animating() && !sc.moves {
						t.Error("something never stops moving")
					}
					if *snapshots != "" {
						save(t, tt, filepath.Join(*snapshots, language, name+".png"))
					}
				})
			}
		}
	}
}

func save(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
