package view

import (
	"context"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// answering is a daemon whose devices have these latencies one after the other,
// zero for no answer. After the last one it hangs.
type answering struct {
	*fixtures.Daemon
	latencies    []time.Duration
	destinations []model.Destination
	pings        map[model.DeviceKey]int
}

type hanging struct{}

func (d *answering) Ping(_ context.Context, key model.DeviceKey) (time.Duration, bool, error) {
	i := d.pings[key]
	d.pings[key]++
	if i >= len(d.latencies) {
		panic(hanging{})
	}
	return d.latencies[i], d.latencies[i] > 0, nil
}

func (d *answering) Resolve(ctx context.Context, query string) ([]model.Destination, error) {
	if d.destinations == nil {
		return d.Daemon.Resolve(ctx, query)
	}
	return d.destinations, nil
}

// answers gives the view such a daemon. Work that hangs never gets done, but the
// test goes on.
func (v *testView) answers(latencies []time.Duration, destinations []model.Destination) *answering {
	d := &answering{v.daemon, latencies, destinations, map[model.DeviceKey]int{}}
	v.App.Daemon = d
	v.App.Go = func(f func()) {
		defer func() {
			if r := recover(); r != nil && r != (hanging{}) {
				panic(r)
			}
		}()
		f()
	}
	return d
}

// devicesScreen is the devices page after some time with a device, or with a
// search.
type devicesScreen struct {
	item         state.DeviceItem
	latencies    []time.Duration
	destinations []model.Destination
	typed        string
	err          *model.DaemonError // of every request
	quiet        bool               // no device is in use
	click        func() string
}

func (o devicesScreen) window(name string, status model.Status) screen {
	return o.changing(name, status, nil)
}

// changing is the same after the daemon has said something else.
func (o devicesScreen) changing(name string, status model.Status, then *model.Status) screen {
	var v *testView
	sc := window(name, status, func(view *testView) {
		v = view
		v.answers(o.latencies, o.destinations)
		v.daemon.Err = o.err
		if o.quiet {
			v.Traffic.Set(model.Meter{})
		}
		page := state.Page{Kind: state.DevicesPage}
		if o.typed == "" {
			page.Item = o.item
		}
		v.Page.Set(page)
	})
	sc.after = func(tt *ui.Tester) {
		if o.typed != "" {
			tt.Focus(text.DeviceSearchPrompt())
			tt.Type(o.typed)
			tt.Advance(time.Second)
			// An address can only be shown after it was searched for.
			if o.item != (state.DeviceItem{}) {
				v.Page.Set(state.Page{Kind: state.DevicesPage, Item: o.item})
			}
		}
		if len(o.latencies) > 2 {
			tt.SetReduceMotion(true) // or else it draws the line all the time
			tt.Advance(time.Duration(len(o.latencies)) * time.Second)
			tt.SetReduceMotion(false)
		}
		if then != nil {
			v.answer(*then)
		}
		if o.click != nil {
			tt.Click(o.click())
		}
	}
	return sc
}

func deviceItem(network, id string) state.DeviceItem {
	return state.DeviceItem{Device: model.DeviceKey{Network: network, Device: id}}
}

func init() {
	const ms = time.Millisecond
	all, troubled, minute := fixtures.Status(), fixtures.TroubledDevices(), fixtures.Latencies
	shared := fixtures.SharedAddress()
	gaps := minute(23 * ms)
	clear(gaps[40:47])
	// A device that is away, and one that is offline with a LAN behind it.
	away, unreachable := fixtures.Lab(), fixtures.Home()
	away.Devices = away.Devices[:1]
	unreachable.Devices[1].Online = false
	stopped := append(minute(23 * ms)[:58], 0)
	screens = append(screens,
		// The Mac app has no pictures of these.
		devicesScreen{quiet: true, click: func() string { return text.DevicesOffline(1) }}.window("3.1-all-unfolded", all),
		devicesScreen{}.window("3.1-offline", fixtures.Offline()).moving(),
		devicesScreen{item: deviceItem("lab", "nas"), latencies: []time.Duration{ms}, click: text.DeviceDetails}.window("3.3-mapped-unfolded", troubled),
		devicesScreen{item: deviceItem("lab", "pi")}.changing("3.3-away", all, new(fixtures.Status(away))),
		devicesScreen{item: state.AddressItem("home", "10.0.5.20"), typed: "10.0.5.20", destinations: shared}.window("3.4-address-offline", fixtures.Status(unreachable)),

		devicesScreen{latencies: []time.Duration{8 * ms}}.window("3.1-all", all),
		devicesScreen{quiet: true}.window("3.1-all-quiet", all),
		devicesScreen{}.window("3.1-servers", fixtures.Status(fixtures.Servers())),
		devicesScreen{}.window("3.1-large", fixtures.Status(fixtures.Large(200))),
		devicesScreen{quiet: true}.window("3.1-long-names", troubled),
		devicesScreen{}.window("3.1-paused", fixtures.Status(fixtures.Paused(fixtures.Home()), fixtures.Paused(fixtures.Lab()))),
		devicesScreen{typed: "NA"}.window("3.2-search", all),
		devicesScreen{typed: "us"}.window("3.2-search-servers", fixtures.Status(fixtures.Servers())),
		devicesScreen{typed: "10.0.5.20", destinations: shared}.window("3.2-search-address", all),
		devicesScreen{typed: "printer"}.window("3.2-search-nothing", all),
		devicesScreen{typed: "camera.lab", err: &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.NetworkPaused, Params: map[string]string{problem.ParamNetwork: "lab"}}}}}.window("3.2-search-paused", all),
		devicesScreen{item: deviceItem("home", "nas"), latencies: minute(8 * ms)}.window("3.3-direct", all),
		devicesScreen{item: deviceItem("home", "phone"), latencies: minute(86 * ms)}.window("3.3-relayed", all),
		devicesScreen{item: deviceItem("home", "old-laptop")}.window("3.3-offline", all),
		devicesScreen{item: deviceItem("corp", "wiki")}.window("3.3-connecting", all),
		devicesScreen{item: deviceItem("home", "macbook-pro-studio"), latencies: []time.Duration{ms * 7 / 10, ms * 8 / 10}}.
			window("3.3-first-second", fixtures.Status(fixtures.Servers())),
		devicesScreen{item: deviceItem("lab", "nas"), latencies: minute(ms * 4 / 10)}.window("3.3-mapped", troubled),
		devicesScreen{item: deviceItem("lab", "pi"), latencies: gaps}.window("3.3-relayed-by-device", troubled),
		devicesScreen{item: deviceItem("lab", "router"), latencies: stopped}.window("3.3-relayed-by-unknown", troubled),
		devicesScreen{item: deviceItem(fixtures.LongName, "long")}.window("3.3-long-names", troubled),
		devicesScreen{item: state.AddressItem("home", "10.0.5.20"), typed: "10.0.5.20", destinations: shared}.window("3.4-address", all),
		devicesScreen{item: state.AddressItem("lab", "10.0.5.20"), typed: "camera.lab.example.com", destinations: shared[1:]}.window("3.4-domain", all),
		devicesScreen{item: state.AddressItem("corp", "203.0.113.80"), typed: "www.example.com", destinations: []model.Destination{
			{Network: "corp", Address: "203.0.113.80", LocalAddress: "203.0.113.80"},
		}}.window("3.4-domain-outside", all),
	)
}

func (v *testView) openDevices(t *testing.T, item state.DeviceItem) *ui.Tester {
	v.Page.Set(state.Page{Kind: state.DevicesPage, Item: item})
	return open(t, v)
}
