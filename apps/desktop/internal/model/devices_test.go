package model_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// names writes a list as "home: nas phone (old-laptop) 10.0.5.20".
func names(groups []DeviceGroup) (all []string) {
	list := func(devices []Device) string {
		var names []string
		for _, d := range devices {
			names = append(names, d.Name)
		}
		return strings.Join(names, " ")
	}
	for _, g := range groups {
		text := g.Network + ": " + list(g.Devices)
		if len(g.Offline) > 0 {
			text += " (" + list(g.Offline) + ")"
		}
		for _, a := range g.Addresses {
			text = strings.TrimSuffix(text, " ") + " " + a.Address
		}
		all = append(all, text)
	}
	return all
}

func TestListDevices(t *testing.T) {
	stopped := fixtures.Corp() // still lists its devices
	stopped.State = Stopped
	empty := Network{Name: "friends", Kind: Tailscale, State: Connected}
	// Devices with a direct path may still work.
	lost := fixtures.ServersLost(fixtures.Home())
	for name, networks := range map[string][]Network{
		"only connected networks with devices": {stopped, empty, fixtures.Home()},
		"a tailnet that lost its servers":      {lost},
	} {
		if got := names(fixtures.Status(networks...).ListDevices()); !slices.Equal(got, []string{"home: mac-mini nas phone (old-laptop)"}) {
			t.Errorf("%s: %q", name, got)
		}
	}
	if lost.Condition() != CannotConnect || !slices.ContainsFunc(lost.Problems, func(p Problem) bool { return p.Code == problem.CannotConnect }) {
		t.Errorf("the tailnet is %v", lost.Condition())
	}
}

func TestFindDevices(t *testing.T) {
	nas2 := Network{Name: "home", Kind: Tailscale, State: Connected, Devices: []Device{{ID: "1", Name: "nas-2"}}}
	stopped := fixtures.Home()
	stopped.State = Connecting
	// The daemon finds the address of a device too, which is there already.
	nas := []Destination{{Network: "home", Device: "nas", Address: "100.64.0.2", LocalAddress: "100.64.0.2"}}
	all := fixtures.Status()
	for _, test := range []struct {
		name         string
		status       Status
		typed        string
		destinations []Destination
		want         []string
	}{
		// They are not apart, so that nobody has to look for them.
		{"those that are offline", all, "old", nil, []string{"home: old-laptop"}},
		{"the best network first", fixtures.Status(nas2, fixtures.Lab()), "nas", nil, []string{"lab: nas", "home: nas-2"}},
		{"addresses behind devices", all, "10.0.5.20", fixtures.SharedAddress(), []string{"home: 10.0.5.20", "lab: 10.0.5.20"}},
		{"a device once", fixtures.Status(fixtures.Home()), "100.64.0.2", nas, []string{"home: nas"}},
		{"a name that only the daemon knows", all, "nas.tail1234.ts.net", nas, []string{"home: nas"}},
		{"the network is not connected", fixtures.Status(stopped), "nas", nil, nil},
		{"nothing", all, "printer", nil, nil},
	} {
		if got := names(test.status.FindDevices(NewSearch(test.typed), test.destinations)); !slices.Equal(got, test.want) {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
}

func TestChosen(t *testing.T) {
	status := func(state NetworkState, devices ...Device) Status {
		return fixtures.Status(Network{Name: "lab", Kind: EasyTier, State: state, Devices: devices}, fixtures.Home())
	}
	nas := Device{ID: "1", Name: "nas", Online: true}
	pi := ChosenDevice{DeviceKey{"lab", "2"}, "pi"}
	for _, test := range []struct {
		name         string
		status       Status
		chosen, want ChosenDevice // none if it is not ok
	}{
		{"offline", status(Connected, nas, Device{ID: "2", Name: "pi"}), pi, pi},
		{"the first time", status(Connected, nas, Device{ID: "2", Name: "pi"}), ChosenDevice{Key: pi.Key}, pi},
		{"renamed", status(Connected, nas, Device{ID: "2", Name: "raspberry"}), pi, ChosenDevice{pi.Key, "raspberry"}},
		{"gone", status(Connected, nas), pi, pi},
		{"the network reconnects", status(Connecting), pi, pi},
		{"what was listed before", status(Connecting, Device{ID: "3", Name: "pi"}), pi, pi},
		{"restarted with another ID", status(Connected, nas, Device{ID: "3", Name: "pi"}), pi, ChosenDevice{DeviceKey{"lab", "3"}, "pi"}},
		{"without the network", fixtures.Status(fixtures.Home()), pi, ChosenDevice{}},
		// Nothing could be said about it.
		{"never there", fixtures.Status(fixtures.Home()), ChosenDevice{Key: DeviceKey{"home", "unknown"}}, ChosenDevice{}},
	} {
		got, ok := test.status.Chosen(test.chosen)
		if ok != (test.want != ChosenDevice{}) || ok && got != test.want {
			t.Errorf("%s: %+v %v, want %+v", test.name, got, ok, test.want)
		}
	}
	if _, _, ok := status(Connecting, Device{ID: "2", Name: "pi"}).Device(pi.Key); ok {
		t.Error("a device is there although its network is not connected")
	}
}

func TestShortNameOwner(t *testing.T) {
	if got := fixtures.Status().ShortNameOwner("nas"); got != "nas.home" {
		t.Errorf("nas leads to %q", got)
	}
	// The network that has the name is not connected.
	home := fixtures.Home()
	home.State = Connecting
	if got := fixtures.Status(home, fixtures.Lab()).ShortNameOwner("nas"); got != "" {
		t.Errorf("nas leads to %q", got)
	}
}

func TestDevicesInUse(t *testing.T) {
	status := fixtures.Status()
	for _, test := range []struct{ name, used, want string }{
		{"in the order in which that began", "nas.lab nas.home", "nas.lab nas.home"},
		// There is room for four, and those that are gone or offline are not shown.
		{"many", "gone.home old-laptop.home nas.home ci.corp db.corp pi.lab nas.lab", "nas.home ci.corp db.corp pi.lab"},
		{"the network is gone", "nas.friends", ""},
	} {
		m := Meter{}.Add(Traffic{Elapsed: time.Second})
		used := map[string]NetworkTraffic{}
		for i, name := range strings.Fields(test.used) {
			device, network, _ := strings.Cut(name, ".")
			// A copy, because the meter still has the one before.
			next := map[string]NetworkTraffic{}
			for name, n := range used {
				next[name] = n
			}
			devices := map[string]Bytes{device: {Sent: 1}}
			for id, b := range used[network].Devices {
				devices[id] = b
			}
			next[network] = NetworkTraffic{Devices: devices}
			used = next
			m = m.Add(Traffic{Elapsed: time.Duration(i+2) * time.Second, Networks: used})
		}
		var got []string
		for _, key := range status.InUse(m) {
			got = append(got, key.Device+"."+key.Network)
		}
		if !slices.Equal(got, strings.Fields(test.want)) {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
}

func TestTheNarrowestRouteCounts(t *testing.T) {
	d := Device{Routes: []string{"10.0.0.0/16", "10.0.5.0/24", "10.0.0.0/8", "fd00::/64", "10.0.5.20/33"}}
	for address, want := range map[string]string{
		"10.0.5.20": "10.0.5.0/24", "10.0.6.1": "10.0.0.0/16", "10.9.9.9": "10.0.0.0/8", "192.168.1.1": "", "nas.home": "",
	} {
		if got := d.Route(address); got != want {
			t.Errorf("%s is in %q, want %q", address, got, want)
		}
	}
}

func TestAddressesThatLeadElsewhere(t *testing.T) {
	d := Device{Addresses: []string{"10.144.144.2", "10.144.144.3", "2001:db8::1"}, LocalAddresses: []string{"198.19.1.2", "10.144.144.3"}}
	if got := d.UnusableAddresses(); !slices.Equal(got, []string{"10.144.144.2"}) {
		t.Errorf("%q", got)
	}
}
