package view

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

func TestCopying(t *testing.T) {
	address := ui.NewSignal("100.64.0.2")
	for name, view := range map[string]func(){
		"row": func() {
			copyRow(copyLine{title: text.DeviceAddress, value: address.Get, copy: text.CopyAddress})
		},
		"button with a title": func() { copyTextButton(address.Get, text.CopyAddress) },
	} {
		t.Run(name, func(t *testing.T) {
			address.Set("100.64.0.2")
			tt := ui.NewTester(view, 400, 100)
			t.Cleanup(tt.Close)
			tt.UseScreenReader()
			address.Set("100.64.0.3")
			click(t, tt, "Copy Address")
			if got := tt.Clipboard(); got != "100.64.0.3" {
				t.Errorf("copied %q", got)
			}
			if got := tt.Announcements(); !slices.Equal(got, []string{"Copied"}) {
				t.Errorf("announced %q", got)
			}
			// The next click starts the moment again.
			click(t, tt, "Copy Address")
			if err := tt.Click("Copy Address"); err != nil {
				t.Fatal(err)
			}
			if tt.Timers() != 1 {
				t.Errorf("%d timers after two clicks", tt.Timers())
			}
			tt.Advance(copyMoment)
			if tt.Timers() != 0 {
				t.Error("it goes on saying that it copied")
			}
		})
	}
}
