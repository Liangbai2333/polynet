package view

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// A real daemon answers, and its new status comes a moment later.
func TestSwitchWaitsForTheStatus(t *testing.T) {
	lab := text.NetworkEnabled("lab")
	paused := func(v *testView) bool { n, _ := v.Status().Network("lab"); return n.Paused }

	t.Run("comes", func(t *testing.T) {
		v := newView(t, fixtures.Status())
		tt := openPanel(t, v)
		if err := tt.Click(lab); err != nil {
			t.Fatal(err)
		}
		if paused(v) || tt.Checked(lab) {
			t.Fatalf("before the status: paused %v, switch on %v", paused(v), tt.Checked(lab))
		}
		v.sync(t)
		tt.Frame()
		if tt.Checked(lab) {
			t.Error("the switch is on after the status")
		}
		// The wait of the first time is over, and does not end that of the second.
		tt.Advance(statusPatience / 2)
		if err := tt.Click(lab); err != nil {
			t.Fatal(err)
		}
		tt.Advance(statusPatience * 3 / 4)
		if !tt.Checked(lab) {
			t.Error("the switch went back while the second status was still to come")
		}
	})

	t.Run("never comes", func(t *testing.T) {
		v := newView(t, fixtures.Status())
		tt := openPanel(t, v)
		if err := tt.Click(lab); err != nil {
			t.Fatal(err)
		}
		tt.Advance(statusPatience)
		if !tt.Checked(lab) {
			t.Error("the switch is off, but the daemon says that it runs")
		}
	})

	t.Run("is there before the answer", func(t *testing.T) {
		v := newView(t, fixtures.Status())
		tt := openPanel(t, v)
		var request func()
		v.Go = func(f func()) { request = f }
		if err := tt.Click(lab); err != nil {
			t.Fatal(err)
		}
		v.daemon.Change(func(s *model.Status) { s.Networks[2].Paused = true })
		v.sync(t)
		tt.Frame()
		if tt.Checked(lab) {
			t.Error("the switch is on before the answer")
		}
		request()
		tt.Frame()
		if tt.Checked(lab) {
			t.Error("the switch is on after the answer")
		}
	})
}

func TestSwitchGoesBackAtOnceIfItFails(t *testing.T) {
	lab := text.NetworkEnabled("lab")
	v := newView(t, fixtures.Status())
	tt := openPanel(t, v)
	var request func()
	v.Go = func(f func()) { request = f }
	v.daemon.Err = &model.DaemonError{Kind: model.Unreachable}
	if err := tt.Click(lab); err != nil {
		t.Fatal(err)
	}
	if tt.Checked(lab) {
		t.Fatal("the switch is on while asking")
	}
	request()
	tt.Frame()
	if !tt.Checked(lab) || v.Failure.Peek() == nil {
		t.Errorf("switch on %v, failure %v", tt.Checked(lab), v.Failure.Peek())
	}
}

// Nobody is there any more to show the answer to.
func TestSwitchInAWindowThatCloses(t *testing.T) {
	for _, err := range []error{nil, &model.DaemonError{Kind: model.Unreachable}} {
		v := newView(t, fixtures.Status())
		tt := openPanel(t, v)
		var request func()
		v.Go = func(f func()) { request = f }
		if err := tt.Click(text.NetworkEnabled("lab")); err != nil {
			t.Fatal(err)
		}
		v.daemon.Err = err
		tt.Close()
		request()
		if (v.Failure.Peek() != nil) != (err != nil) {
			t.Errorf("failure %v, want %v", v.Failure.Peek(), err)
		}
		if d := tt.DisposedMemos(); len(d) > 0 {
			t.Errorf("used after it was gone: %v", d)
		}
	}
}

// Who uses the keyboard keeps their place, and cannot ask twice.
func TestSwitchWhileAsking(t *testing.T) {
	lab := text.NetworkEnabled("lab")
	v := newView(t, fixtures.Status())
	tt := openPanel(t, v)
	var requests []func()
	v.Go = func(f func()) { requests = append(requests, f) }
	tt.Focus(lab)
	for range 3 {
		tt.Key(0, ui.KeySpace)
		if tt.Checked(lab) || !tt.Focused(lab) {
			t.Fatalf("switch on %v, focus %v", tt.Checked(lab), tt.Focused(lab))
		}
	}
	if len(requests) != 1 {
		t.Errorf("%d requests", len(requests))
	}
	requests[0]()
	v.sync(t)
	tt.Frame()
	if tt.Key(0, ui.KeySpace); !tt.Checked(lab) || len(requests) != 2 {
		t.Errorf("afterwards: switch on %v, %d requests", tt.Checked(lab), len(requests))
	}
}
