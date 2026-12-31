// Package view draws the app. What it looks like is the same as on the Mac
// (PolynetUI): each file here says which one it follows.
//
// A View has a method for each part of a page. It runs once and binds what
// changes to the state; see docs/ui/views.md of MyGo.
package view

import (
	"reflect"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
)

// View draws one App. Its windows share it.
type View struct {
	*state.App
	// Version is that of the app, as the user reads it.
	Version string
	// OpenWindow shows the main window, which also closes the panel.
	OpenWindow func()
	// ConfigFile is the path of the daemon's configuration file, "" if it is not
	// known.
	ConfigFile string
}

// deepMemo is a memo of what cannot be compared with ==.
func deepMemo[T any](f func() T) *ui.Memo[T] {
	return ui.NewMemoFunc(f, func(a, b T) bool { return reflect.DeepEqual(a, b) })
}

// networks are the networks as lists show them.
func (v *View) networks() []model.Network { return v.Listed().Networks }

func networkName(n model.Network) string { return n.Name }
