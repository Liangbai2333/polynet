package model_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

func home(seconds, received uint64) Traffic {
	return Traffic{Elapsed: time.Duration(seconds) * time.Second, Networks: map[string]NetworkTraffic{"home": {Total: Bytes{Received: received}}}}
}

func TestSpeed(t *testing.T) {
	for _, test := range []struct {
		name string
		add  []Traffic
		want float64
	}{
		{"nothing before", []Traffic{home(10, 1000)}, 0},
		{"the difference", []Traffic{home(10, 1000), home(12, 5000)}, 2000},
		{"after a logout", []Traffic{home(10, 1000), home(11, 0)}, 0},
		// The new daemon has already moved more than the old one had.
		{"across a restart of the daemon", []Traffic{home(10, 1000), home(1, 9000)}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			var m Meter
			for _, traffic := range test.add {
				m = m.Add(traffic)
			}
			if got := m.NetworkSpeed("home"); got != (Speed{Received: test.want}) || m.TotalSpeed() != got {
				t.Errorf("speed %v, total %v, want %v", got, m.TotalSpeed(), test.want)
			}
		})
	}
}

// An EasyTier device has another ID after it restarted, which comes with all
// that the device has moved before.
func TestNewDeviceHasNoSpeed(t *testing.T) {
	traffic := func(seconds int, id string, received uint64) Traffic {
		return Traffic{Elapsed: time.Duration(seconds) * time.Second, Networks: map[string]NetworkTraffic{"lab": {Devices: map[string]Bytes{id: {Received: received}}}}}
	}
	m := Meter{}.Add(traffic(1, "1", 8000)).Add(traffic(2, "2", 9000))
	if m.DeviceSpeed(DeviceKey{"lab", "2"}) != (Speed{}) || m.DeviceSpeed(DeviceKey{"lab", "1"}) != (Speed{}) {
		t.Error("a device has a speed in its first or after its last moment")
	}
	if got := m.Add(traffic(3, "2", 9500)).DeviceSpeed(DeviceKey{"lab", "2"}).Received; got != 500 {
		t.Errorf("speed %v, want 500", got)
	}
}

func TestInUse(t *testing.T) {
	type step struct {
		second, a, b uint64
		want         string
	}
	for name, steps := range map[string][]step{
		// What is there at first may have moved long ago. Who was first stays first.
		"for a while":    {{1, 100, 100, ""}, {2, 100, 200, "b"}, {3, 101, 200, "ba"}, {61, 101, 200, "ba"}, {62, 101, 200, "a"}, {63, 101, 200, ""}, {64, 101, 201, "b"}},
		"the first byte": {{1, 0, 0, ""}, {2, 5, 0, "a"}},
		// The window was closed, or the daemon was started again.
		"after a pause": {{1, 0, 0, ""}, {2, 5, 0, "a"}, {62, 9, 9, ""}, {63, 9, 10, "b"}, {1, 20, 20, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			var m Meter
			for _, s := range steps {
				devices := map[string]Bytes{}
				for id, received := range map[string]uint64{"a": s.a, "b": s.b} {
					if received > 0 {
						devices[id] = Bytes{Received: received}
					}
				}
				m = m.Add(Traffic{Elapsed: time.Duration(s.second) * time.Second, Networks: map[string]NetworkTraffic{"lab": {Devices: devices}}})
				got := ""
				for _, key := range m.InUse {
					got += key.Device
				}
				if got != s.want {
					t.Errorf("second %d: %q in use, want %q", s.second, got, s.want)
				}
			}
		})
	}
}

func TestHour(t *testing.T) {
	if _, ok := (Meter{}).Hour(nil); ok {
		t.Error("an hour before anything is known")
	}
	m := Meter{}.Add(Traffic{Networks: map[string]NetworkTraffic{
		"a": {Minutes: []Bytes{{Received: 1}, {Received: 2000, Sent: 1000}}}, "b": {Minutes: make([]Bytes, 70)}, "c": {Minutes: []Bytes{{Received: 1 << 40}}},
	}})
	h, ok := m.Hour([]string{"a", "b"})
	if !ok || h.Minutes[59] != (Bytes{Sent: 1000, Received: 2000}) || h.Minutes[58] != (Bytes{Received: 1}) || h.Total() != (Bytes{Sent: 1000, Received: 2001}) {
		t.Errorf("hour %v, %v", h, ok)
	}
	if h.Highest() != 3000 || h.Top() != 3000 {
		t.Errorf("highest %v, top %v", h.Highest(), h.Top())
	}
	for highest, top := range map[uint64]float64{0: 1000, 1001: 2000, 6500: 8000, 9000: 10000, 10000: 10000, 10001: 20000} {
		if got := (Hour{Minutes: [60]Bytes{{Received: highest}}}).Top(); got != top {
			t.Errorf("top of %d is %v, want %v", highest, got, top)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	for bytes, want := range map[float64]string{
		0: "0 KB", 12: "1 KB", 48_000: "48 KB", 999_400: "999 KB", 999_600: "1 MB", 300_000: "300 KB",
		1_250_000: "1.2 MB", 9_960_000: "10 MB", 378_400_000: "378 MB", 1_500_000_000: "1.5 GB",
	} {
		if got := FormatBytes(bytes); got != want {
			t.Errorf("%v is %q, want %q", bytes, got, want)
		}
	}
}

func TestCondition(t *testing.T) {
	for _, test := range []struct {
		state NetworkState
		code  problem.Code
		want  Condition
	}{
		{Connected, "", IsConnected}, {Connected, problem.CannotConnect, CannotConnect}, {Connecting, "", IsConnecting},
		{Connecting, problem.CannotConnect, CannotConnect}, {Connecting, problem.FakeIP, CannotConnect},
		{Connecting, problem.NeedsApproval, NeedsApproval}, {NeedsLogin, "", NeedsUserLogin}, {Failed, "", HasFailed},
	} {
		n := Network{State: test.state}
		if test.code != "" {
			n.Problems = []Problem{{Code: test.code}}
		}
		if got := n.Condition(); got != test.want {
			t.Errorf("%v with %q is %v, want %v", test.state, test.code, got, test.want)
		}
		n.Paused = true
		if n.Condition() != IsPaused {
			t.Errorf("%v is not paused", test.state)
		}
	}
}

func TestOrderedDevices(t *testing.T) {
	var got []string
	for _, d := range fixtures.Home().OrderedDevices() {
		got = append(got, d.Name)
	}
	if want := []string{"mac-mini", "nas", "phone", "old-laptop"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestAttention(t *testing.T) {
	want := []Attention{
		{Kind: RelayedDevice, Network: "home", Name: "phone.home"},
		{Kind: SameName, Network: "lab", First: "home", Name: "nas"},
		{Kind: SameRange, Network: "lab", First: "home", Range: "10.0.5.0/24", Local: "198.19.63.0/24"},
	}
	if got := fixtures.Status().Attention(); !reflect.DeepEqual(got, want) {
		t.Errorf("the design:\n%+v, want\n%+v", got, want)
	}
	lan := Network{Name: "b", State: Connected, Devices: []Device{{Addresses: []string{"10.0.0.1"}}, {Addresses: []string{"10.0.0.2"}}, {Addresses: []string{"10.0.0.3"}}}, Mappings: []Mapping{
		{Remote: "10.0.0.1/32", TakenByLAN: true}, {Remote: "10.0.0.2/32", Local: "198.18.0.1/32", TakenBy: []string{"a"}, TakenByLAN: true},
		{Remote: "10.0.0.3/32", TakenBy: []string{"a"}}, {Remote: "10.1.0.0/16", TakenByLAN: true},
	}}
	want = []Attention{
		{Kind: SameAddresses, Network: "b", First: "a", Count: 2, Unreachable: 1}, {Kind: SameAddresses, Network: "b", Count: 1, Unreachable: 1},
		{Kind: SameRange, Network: "b", Range: "10.1.0.0/16"},
	}
	if got := (Status{Networks: []Network{lan}}).Attention(); !reflect.DeepEqual(got, want) {
		t.Errorf("addresses:\n%+v, want\n%+v", got, want)
	}
}

func TestHeadline(t *testing.T) {
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	for name, test := range map[string]struct {
		status Status
		want   Headline
	}{
		"connected": {fixtures.Status(), Headline{Connected: 3, Online: 11, OfflineDevices: 1, Dots: []bool{true, true, true}}},
		"offline":   {fixtures.Offline(), Headline{Title: TitleOffline, Detail: DetailOfTitle, Dots: []bool{false, false}}},
		"one paused": {fixtures.Status(home, fixtures.Paused(corp)),
			Headline{Connected: 1, Detail: DetailPaused, Network: "corp", Online: 3, OfflineDevices: 1, Dots: []bool{true, false}}},
		"all paused": {fixtures.Status(fixtures.Paused(home)), Headline{Title: TitleAllPaused, Detail: DetailOfTitle, Dots: []bool{false}}},
		"trouble": {fixtures.Status(lab, fixtures.LoginExpired(home), fixtures.Paused(corp)),
			Headline{Connected: 1, Detail: DetailTrouble, Network: "home", Trouble: NeedsUserLogin, LoginExpired: true, Online: 3, Troubles: 1, Dots: []bool{true, false, false}}},
		"none": {fixtures.Status(fixtures.CannotConnect(home), fixtures.Failed(lab)),
			Headline{Title: TitleNoneConnected, Detail: DetailSeveralTroubles, Count: 2, Troubles: 2, Dots: []bool{false, false}}},
	} {
		if got := test.status.Headline(); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s:\n%+v, want\n%+v", name, got, test.want)
		}
	}
}

func TestShow(t *testing.T) {
	status := fixtures.Status()
	lost := func(k ErrorKind) Connection {
		return Connection{Kind: Lost, Status: status, Err: &DaemonError{Kind: k}}
	}
	service := func(p ServicePage) Shown { return Shown{Kind: ShowService, Service: p} }
	for name, test := range map[string]struct {
		c         Connection
		installed bool
		want      Shown
	}{
		"at first":      {want: Shown{}},
		"networks":      {Connection{Kind: Answering, Status: status}, false, Shown{Kind: ShowNetworks, Status: status}},
		"none":          {Connection{Kind: Answering}, true, Shown{Kind: ShowWelcome}},
		"not installed": {lost(Unreachable), false, service(PageNotInstalled)},
		"stopped":       {lost(Unreachable), true, service(PageStopped)},
		"not allowed":   {lost(NotAllowed), true, Shown{Kind: ShowService, Service: PageNotAllowed, Err: &DaemonError{Kind: NotAllowed}}},
		"misconfigured": {lost(Misconfigured), true, Shown{Kind: ShowService, Service: PageMisconfigured, Err: &DaemonError{Kind: Misconfigured}}},
		"outdated":      {lost(Outdated), true, service(PageOutdated)},
		"anything else": {lost(OtherError), true, Shown{Kind: ShowService, Service: PageError, Err: &DaemonError{}}},
	} {
		if got := Show(test.c, func() bool { return test.installed }); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s: %+v, want %+v", name, got, test.want)
		}
	}
}
