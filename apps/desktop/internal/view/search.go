package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// searchField is for finding something in the list below it
// (Components/SearchField.swift). The arrow keys go to move, which selects
// another line of the list, and Enter to submit.
func searchField(prompt func() string, query *ui.Signal[string], move func(step int), submit func()) *ui.TextInputElement {
	field := ui.SearchField(query).Placeholder(prompt).OnTextKey(func(k ui.TextKey) bool {
		if k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyUp:
			move(-1)
		case ui.KeyDown:
			move(1)
		default:
			return false
		}
		return true
	}).OnSubmit(submit)
	field.Label(prompt).Style(body, s.Height(26), s.MinHeight(0), s.PaddingY(3), s.Radius(13), s.Background(windowColor), s.BorderColor(fieldColor))
	return field
}
