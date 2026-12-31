// Package menubar has the icons for the menu bar and the taskbar: "3.svg" with a
// dot for each of three connected networks, "3-error.svg" if another one needs the
// user. They are black, and 0 is mostly transparent. ../generate.py draws them.
package menubar

import "embed"

//go:embed *.svg
var Files embed.FS
