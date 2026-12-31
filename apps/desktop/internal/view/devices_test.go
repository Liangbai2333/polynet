package view

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

func (v *testView) wantItem(t *testing.T, want state.DeviceItem) {
	t.Helper()
	if got := v.Page.Peek(); got != (state.Page{Kind: state.DevicesPage, Item: want}) {
		t.Errorf("page %+v, want the item %+v", got, want)
	}
}

func wantTexts(t *testing.T, tt *ui.Tester, want ...string) {
	t.Helper()
	for _, s := range want {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
}

func hasButton(tt *ui.Tester, name string) bool {
	_, ok := tt.AccessByRole(ui.RoleButton, name)
	return ok
}

func typeInto(t *testing.T, tt *ui.Tester, typed string) {
	t.Helper()
	if err := tt.Focus("Name or address"); err != nil {
		t.Fatalf("%v; there are %q", err, tt.Texts())
	}
	tt.Type(typed)
}

// Every second there is new traffic. With 200 devices only the numbers of those
// in use may change.
func TestTrafficMakesNothingAnew(t *testing.T) {
	v := newView(t, fixtures.Status(fixtures.Large(200), fixtures.Home()))
	v.answers(slices.Repeat([]time.Duration{8 * time.Millisecond}, 60), nil)
	total := model.Bytes{Received: 1000}
	second := func(received uint64) {
		total.Received += received
		m := v.Traffic.Peek()
		at := time.Second
		if m.Latest != nil {
			at += m.Latest.Elapsed
		}
		v.Traffic.Set(m.Add(model.Traffic{Elapsed: at, Networks: map[string]model.NetworkTraffic{"home": {Total: total, Devices: map[string]model.Bytes{"nas": total}}}}))
	}
	v.Traffic.Set(model.Meter{})
	second(0)
	second(28_000)
	tt := v.openDevices(t, state.DeviceItem{})
	wantTexts(t, tt, "In Use", "↓ 28 KB/s", "device-199", "Direct · 8 ms")

	remakes, before := len(tt.Remakes()), tt.Stats()
	for i := range 5 {
		second(uint64(i+30) * 1000)
		tt.Advance(time.Second)
	}
	wantTexts(t, tt, "↓ 34 KB/s")
	for _, r := range tt.Remakes()[remakes:] {
		if r.Remade() {
			t.Errorf("%s made %d nodes anew (%s)", r.At, r.Made, r.Cause)
		}
	}
	after := tt.Stats()
	if made := after.Made - before.Made; made > 0 {
		t.Errorf("%d nodes made", made)
	}
	// The speed, and what the button of the device says.
	if shaped := after.Shaped - before.Shaped; shaped > 10 {
		t.Errorf("%d texts shaped in 5 seconds", shaped)
	}
}

func TestTilesLeadToDevicesAndBack(t *testing.T) {
	v := newView(t, fixtures.Status(fixtures.Large(200)))
	v.answers(nil, nil)
	tt := v.openDevices(t, state.DeviceItem{})
	top, _ := tt.Find("device-001")
	middle := ui.Point{X: 400, Y: 300}
	tt.Scroll(middle, 0, 400)
	tt.Advance(time.Second)
	there, _ := tt.Find("device-036")
	if there.Y == top.Y+400 || there.Y < 0 || there.Y > WindowHeight {
		t.Fatalf("the page did not scroll: %+v", there)
	}
	click(t, tt, "device-036")
	v.wantItem(t, deviceItem("campus", "device-036"))
	wantTexts(t, tt, "device-036.campus", "Tailscale · Linux", "100.64.1.37")

	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	v.wantItem(t, state.DeviceItem{})
	if back, _ := tt.Find("device-036"); back != there {
		t.Errorf("the tile was at %+v and is at %+v now", there, back)
	}
	if d := tt.DisposedMemos(); len(d) > 0 {
		t.Errorf("used after it was gone: %v", d)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("signals written where they are read: %v", w)
	}
}

// The name goes from the tile to the title, and back.
func TestNamesFly(t *testing.T) {
	v := newView(t, fixtures.TroubledDevices())
	v.answers(nil, nil)
	tt := v.openDevices(t, state.DeviceItem{})
	at := func() float32 {
		t.Helper()
		r, ok := tt.Find("router") // the button is called router.lab
		if !ok {
			t.Fatalf("no name in %q", tt.Texts())
		}
		return r.Y
	}
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 30 }
	tile := at()
	if err := tt.Click("router.lab"); err != nil {
		t.Fatal(err)
	}
	if !near(at(), tile) {
		t.Errorf("the title is at %v at once, and the tile was at %v", at(), tile)
	}
	tt.Advance(time.Second)
	title := at()
	if near(title, tile) {
		t.Errorf("the title stays at %v", title)
	}
	tt.Key(0, ui.KeyEscape)
	if !near(at(), title) {
		t.Errorf("the name is at %v at once, and the title was at %v", at(), title)
	}
	tt.Advance(time.Second)
	if !near(at(), tile) {
		t.Errorf("the name is at %v, not in its tile at %v", at(), tile)
	}
}

func TestDevicesThatAreOfflineAreFolded(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := v.openDevices(t, state.DeviceItem{})
	if tt.HasText("old-laptop") {
		t.Error("a device that is offline is among the others")
	}
	click(t, tt, "1 offline")
	wantTexts(t, tt, "old-laptop")
	if a, _ := tt.AccessByRole(ui.RoleButton, "old-laptop"); !strings.Contains(a.Description, "Offline") {
		t.Errorf("it is described as %q", a.Description)
	}
	click(t, tt, "old-laptop")
	wantTexts(t, tt, "Tailscale · Windows · Offline")
	click(t, tt, "Devices")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	wantTexts(t, tt, "old-laptop") // still unfolded
	click(t, tt, "1 offline")
	if tt.HasText("old-laptop") {
		t.Error("it is still there")
	}
}

func TestSearchWithTheKeyboard(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.answers(nil, nil)
	tt := v.openDevices(t, state.DeviceItem{})
	typeInto(t, tt, "NAS")
	tt.Advance(time.Second)
	if tt.HasText("In Use") || hasButton(tt, "mac-mini") || !hasButton(tt, "nas.lab") {
		t.Errorf("found %q", tt.Texts())
	}
	selected := func() (names []string) {
		for _, a := range tt.AccessAll() {
			if a.Selected && a.Role == ui.RoleButton && a.Name != "Devices" {
				names = append(names, a.Name)
			}
		}
		return names
	}
	if got := selected(); !slices.Equal(got, []string{"nas"}) {
		t.Errorf("selected %q, not the best", got)
	}
	tt.Key(0, ui.KeyDown)
	if got := selected(); !slices.Equal(got, []string{"nas.lab"}) {
		t.Errorf("selected %q after the arrow key", got)
	}
	// Typing goes on with the best one.
	tt.Type(".")
	if got := selected(); !slices.Equal(got, []string{"nas"}) {
		t.Errorf("selected %q after typing", got)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	v.wantItem(t, deviceItem("lab", "nas"))

	// The search stays.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	wantTexts(t, tt, "NAS")
	if hasButton(tt, "mac-mini") || !hasButton(tt, "nas.lab") {
		t.Error("the search is forgotten")
	}
}

func TestArrowKeysGoToOtherDevices(t *testing.T) {
	v := newView(t, fixtures.Status(fixtures.Home(), fixtures.Lab()))
	v.answers(nil, nil)
	tt := v.openDevices(t, deviceItem("home", "phone"))
	for _, test := range []struct {
		key  ui.Key
		want state.DeviceItem
	}{
		{ui.KeyDown, deviceItem("home", "old-laptop")},
		{ui.KeyDown, deviceItem("lab", "nas")},
		{ui.KeyUp, deviceItem("home", "old-laptop")},
	} {
		tt.Key(0, test.key)
		tt.Advance(time.Second)
		v.wantItem(t, test.want)
		wantTexts(t, tt, test.want.Device.Device+"."+test.want.Device.Network)
	}
}

// slowly has work wait until the test lets it go on.
func (v *testView) slowly() (waiting *[]func()) {
	waiting = new([]func())
	v.App.Go = func(f func()) { *waiting = append(*waiting, f) }
	return waiting
}

func TestLookingUp(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.answers(nil, nil)
	v.Traffic.Set(model.Meter{}) // or else the latencies of those in use are asked for too
	waiting := v.slowly()
	tt := v.openDevices(t, state.DeviceItem{})
	asked := func(want int) {
		t.Helper()
		if len(*waiting) != want {
			t.Fatalf("asked %d times, want %d", len(*waiting), want)
		}
	}

	typeInto(t, tt, "printer")
	tt.Advance(time.Second)
	asked(0) // that is no address
	wantTexts(t, tt, "No Device Found")
	tt.Key(0, ui.KeyEscape)

	tt.Type("10.0.5.2")
	tt.Advance(lookUpPause / 2)
	asked(0) // perhaps the user goes on typing
	tt.Advance(lookUpPause)
	asked(1)
	tt.Type("0")
	if tt.HasText("No Device Found") {
		t.Error("it says that there is nothing before the daemon has answered")
	}
	tt.Advance(time.Second)
	asked(2)

	// The answers come in another order than the questions.
	d := v.App.Daemon.(*answering)
	d.destinations = fixtures.SharedAddress()
	(*waiting)[1]()
	d.destinations = []model.Destination{}
	(*waiting)[0]()
	tt.Advance(time.Second)
	wantTexts(t, tt, "10.0.5.20", "via nas", "via pi")
	// They are not those to something else.
	tt.Type("1")
	if tt.HasText("via nas") {
		t.Error("it shows where another address leads")
	}
	tt.Key(0, ui.KeyBackspace)
	wantTexts(t, tt, "via nas", "via pi")

	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	v.wantItem(t, state.AddressItem("home", "10.0.5.20"))
	wantTexts(t, tt, "home · Tailscale · through nas.home", "10.0.5.0/24", "lab, through pi.lab", "198.19.63.20")

	// The network goes away, and with it where the address led.
	v.answer(fixtures.Status(fixtures.Lab()))
	tt.Advance(time.Second)
	if !tt.HasText("Name or address") {
		t.Errorf("still on the page of the address: %q", tt.Texts())
	}
}

func TestDaemonCannotLookUp(t *testing.T) {
	home := map[string]string{problem.ParamNetwork: "home"}
	for _, test := range []struct {
		err  *model.DaemonError
		want string
	}{
		{&model.DaemonError{Kind: model.Unreachable}, "Try again in a moment."},
		{&model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: "too_blue"}}}, "Try again in a moment."},
		{&model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.NetworkPaused, Params: home}}}, "home is paused. Turn it on first."},
		{&model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.NetworkNotConnected, Params: home}}}, "home is not connected."},
	} {
		v := newView(t, fixtures.Status())
		tt := v.openDevices(t, state.DeviceItem{})
		v.daemon.Err = test.err
		typeInto(t, tt, "camera.home")
		tt.Advance(time.Second)
		wantTexts(t, tt, "Could Not Look This Up", test.want)
		if v.Failure.Peek() != nil {
			t.Error("a sheet is open for something that nobody asked for")
		}
	}
}

func TestLatencyIsMeasuredWhileThePageIsOpen(t *testing.T) {
	v := newView(t, fixtures.Status())
	const ms = time.Millisecond
	d := v.answers([]time.Duration{8 * ms, 8 * ms, 0, 12 * ms, 12 * ms, 12 * ms, 12 * ms, 12 * ms}, nil)
	v.Traffic.Set(model.Meter{})
	phone := model.DeviceKey{Network: "home", Device: "phone"}
	tt := v.openDevices(t, state.DeviceItem{Device: phone}) // which takes two seconds
	if d.pings[phone] != 3 {
		t.Errorf("asked %d times in two seconds", d.pings[phone])
	}
	wantTexts(t, tt, "No answer", "–")
	if v.Failure.Peek() != nil {
		t.Error("no answer is a failure")
	}
	tt.Advance(time.Second)
	wantTexts(t, tt, "12", "Latency, last minute")

	before := d.pings[phone]
	click(t, tt, "Devices")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(5 * time.Second)
	if asked := d.pings[phone] - before; asked > 1 {
		t.Errorf("asked %d more times after the page was left", asked)
	}
}

func TestLatencyCannotBeMeasured(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.daemon.Err = &model.DaemonError{Kind: model.Unreachable}
	tt := v.openDevices(t, deviceItem("home", "nas"))
	wantTexts(t, tt, "Cannot measure")
	if v.Failure.Peek() != nil {
		t.Error("a sheet is open for something that nobody asked for")
	}
}

func TestDeviceStaysWhileItIsAway(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.answers(nil, nil)
	tt := v.openDevices(t, deviceItem("lab", "pi"))
	wantTexts(t, tt, "pi.lab", "10.144.144.3")
	change := func(f func(n *model.Network)) {
		lab := fixtures.Lab()
		f(&lab)
		v.answer(fixtures.Status(fixtures.Home(), lab))
		tt.Advance(time.Second)
	}

	change(func(n *model.Network) { *n = fixtures.Connecting(*n) })
	wantTexts(t, tt, "pi.lab", "lab is not connected.")
	change(func(n *model.Network) { n.Devices = n.Devices[:1] })
	wantTexts(t, tt, "pi.lab", "or it was removed from lab.")
	v.wantItem(t, deviceItem("lab", "pi"))
	// It has another ID after it restarted.
	change(func(n *model.Network) { n.Devices[1].ID = "7" })
	wantTexts(t, tt, "pi.lab", "10.144.144.3")
	v.wantItem(t, deviceItem("lab", "7"))

	v.answer(fixtures.Status(fixtures.Home()))
	tt.Advance(time.Second)
	v.wantItem(t, state.DeviceItem{})
	wantTexts(t, tt, "mac-mini")
}

func TestUnknownDevice(t *testing.T) {
	v := newView(t, fixtures.Status())
	tt := v.openDevices(t, deviceItem("home", "unknown"))
	v.wantItem(t, state.DeviceItem{})
	// Also from the page with all devices.
	v.Page.Set(state.Page{Kind: state.DevicesPage, Item: deviceItem("home", "gone")})
	tt.Advance(time.Second)
	v.wantItem(t, state.DeviceItem{})
}

func TestConnectionDetails(t *testing.T) {
	v := newView(t, fixtures.TroubledDevices())
	v.answers(nil, nil)
	tt := v.openDevices(t, deviceItem("lab", "nas"))
	if tt.HasText("node.example.com:11010") {
		t.Error("the details are open")
	}
	click(t, tt, "Connection Details")
	wantTexts(t, tt, "node.example.com:11010", "10.144.144.2", "Does not lead to this device from this PC",
		"10.0.5.0/24", "198.19.63.0/24 on this PC", "172.16.0.0/16", "Cannot be reached from this PC")
	if a, ok := tt.AccessByRole(ui.RoleButton, "Connection Details"); !ok || !a.Expanded {
		t.Errorf("the button says %+v", a)
	}
}

// MARK: Texts

func TestRelays(t *testing.T) {
	tt := ui.NewTester(func() {}, 100, 100)
	t.Cleanup(func() { tt.SetLocale("en"); tt.Close() })
	server := func(code, name string) model.Relay {
		return model.Relay{Kind: model.RelayServer, Code: code, Name: name}
	}
	device := func(name string) model.Relay { return model.Relay{Kind: model.RelayDevice, Name: name} }
	const encrypted = "内容全程加密，"
	for _, test := range []struct {
		relay         model.Relay
		name          string
		tailnet, easy string // how the data goes
	}{
		{server("tok", "Tokyo"), "东京", "经中转服务器", "经中转"},
		{server("home", "My Relay"), "My Relay", "经中转服务器", "经中转"},
		{server("900", ""), "900", "经中转服务器", "经中转"},
		{device("pi"), "pi", "由网络内的 pi ", "由网络内的 pi "},
		{device(""), "", "由网络内的其他设备", "由网络内的其他设备"},
		{model.Relay{}, "", "经中转", "经中转"},
	} {
		tt.SetLocale("zh-Hans")
		d := model.Device{Name: "nas", Path: model.Relayed, Relay: test.relay}
		want := "中转"
		if test.name != "" {
			want += "：" + test.name
		}
		if got := pathText(d); got != want {
			t.Errorf("%+v is %q, want %q", test.relay, got, want)
		}
		// Nothing is said about encryption in an EasyTier network.
		if got, want := relayNote(d, model.Tailscale), "无法直连，数据"+test.tailnet+"转发，延迟可能较高。"+encrypted+"可直连时将自动切换。"; got != want {
			t.Errorf("%+v in a tailnet: %q, want %q", test.relay, got, want)
		}
		if got, want := relayNote(d, model.EasyTier), "无法直连，数据"+test.easy+"转发，延迟可能较高。可直连时将自动切换。"; got != want {
			t.Errorf("%+v in an EasyTier network: %q, want %q", test.relay, got, want)
		}
	}
	for name, region := range regions {
		tt.SetLocale("en")
		if got := region(); got != name {
			t.Errorf("%s is called %q", name, got)
		}
		tt.SetLocale("zh-Hans")
		if region() == name {
			t.Errorf("%s is not translated", name)
		}
	}
}

// The name of a device is what matters, however long that of its network is.
func TestRoomForNames(t *testing.T) {
	short, long := "nas", strings.Repeat("long-", 20)
	for _, test := range []struct {
		name, network string
		share         float32
		all, some     string // which part has all its room, and which only what is left
	}{
		{short, long, .4, short, "." + long},
		{long, short, .4, "." + short, long},
		{short, short, .4, short, ""},
		{long, long, 0, "", ""},
	} {
		tt := ui.NewTester(func() {
			ui.Row().Children(func() {
				deviceName(func() string { return test.name }, func() string { return test.network }, test.share, body, muted, shared{})
			})
		}, 200, 40)
		tt.Frame()
		name, _ := tt.Find(test.name)
		network, _ := tt.Find("." + test.network)
		if name.X != 0 || network.X != name.W || name.W+network.W > 200 {
			t.Errorf("%.10s.%.10s: the name at %+v, the network at %+v", test.name, test.network, name, network)
		}
		needs := ui.ShapeText(test.all, body, 0).Width
		if got, _ := tt.Find(test.all); test.all != "" && math.Abs(float64(got.W-needs)) > 1 {
			t.Errorf("%.10s.%.10s: %q is %v wide, and needs %v", test.name, test.network, test.all, got.W, needs)
		}
		if got, _ := tt.Find(test.some); test.some != "" && got.W < 200-needs-1 {
			t.Errorf("%.10s.%.10s: %.10q is only %v wide", test.name, test.network, test.some, got.W)
		}
		tt.Close()
	}
}

func TestShortNames(t *testing.T) {
	status := fixtures.Status()
	nas := fixtures.Lab().Devices[0]
	for _, test := range []struct {
		device model.Device
		owner  string
		want   string
	}{
		{fixtures.Home().Devices[1], "", text.DeviceShortNameHere("nas")},
		{nas, status.ShortNameOwner("nas"), text.DeviceShortNameElsewhere{Name: "nas", Device: "nas.home"}.String()},
		{nas, "", text.DeviceShortNameNowhere("nas")},
	} {
		if got := shortNameText(test.device, test.owner); got != test.want || !strings.Contains(got, "nas") {
			t.Errorf("%q, want %q", got, test.want)
		}
	}
}

// The line of the latencies must not show any that nobody measured.
func TestTheLineStaysBetweenThePoints(t *testing.T) {
	points := []ui.Point{{X: 0, Y: 30}, {X: 10, Y: 30}, {X: 20, Y: 2}, {X: 30, Y: 28}, {X: 40, Y: 29}, {X: 50, Y: 0}}
	curves := smooth(points)
	if len(curves) != len(points)-1 {
		t.Fatalf("%d curves", len(curves))
	}
	for i, c := range curves {
		if c.y(0) != points[i].Y || math.Abs(float64(c.y(1)-points[i+1].Y)) > 1e-4 {
			t.Errorf("curve %d goes from %v to %v", i, c.y(0), c.y(1))
		}
		low, high := min(c.from.Y, c.to.Y), max(c.from.Y, c.to.Y)
		for part := range 101 {
			if y := c.y(float32(part) / 100); y < low-1e-4 || y > high+1e-4 {
				t.Errorf("curve %d is at %v, not between %v and %v", i, y, low, high)
			}
		}
	}
}
