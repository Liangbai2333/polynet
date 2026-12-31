package view

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// A page that says something while nothing is found.
func TestKeysOfASearch(t *testing.T) {
	query, open := ui.NewSignal(""), ui.NewSignal(false)
	var did []string
	tt := ui.NewTester(func() {
		backButton(text.SidebarDevices, func() { did = append(did, "back") })
		searchField(text.DeviceSearchPrompt, query, func(step int) {
			did = append(did, map[int]string{-1: "up", 1: "down"}[step])
		}, func() { did = append(did, "submit") })
		emptyState(text.SearchNothingTitle, text.SearchNothingMessage, func() { disclosure(open.Get) })
	}, 400, 300)
	t.Cleanup(tt.Close)
	if err := tt.Focus("Name or address"); err != nil {
		t.Fatalf("%v; there are %q", err, tt.Texts())
	}
	tt.Type("nas")
	for _, key := range []ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyUp, ui.KeyEnter} {
		tt.Key(0, key)
	}
	if query.Peek() != "nas" || !slices.Equal(did, []string{"down", "down", "up", "submit"}) {
		t.Errorf("typed %q, did %q", query.Peek(), did)
	}
	// Esc clears the field first, and then leaves the page.
	did = nil
	tt.Key(0, ui.KeyEscape)
	if query.Peek() != "" || len(did) > 0 {
		t.Errorf("after the first Esc: %q, did %q", query.Peek(), did)
	}
	tt.Key(0, ui.KeyEscape)
	if !slices.Equal(did, []string{"back"}) {
		t.Errorf("after the second Esc: did %q", did)
	}
}
