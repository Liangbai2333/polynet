package model_test

import (
	"slices"
	"testing"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

func TestFindInAll(t *testing.T) {
	home, corp, lab := fixtures.Home(), fixtures.Corp(), fixtures.Lab()
	device := func(name, address string, online bool) Device {
		return Device{ID: name, Name: name, Addresses: []string{address}, Online: online}
	}
	pis := Network{Name: "net", State: Connected, Devices: []Device{
		device("old-pi", "10.200.0.1", true), device("pi", "10.200.0.5", false), device("pi-off", "10.200.0.2", false),
		device("pi-one", "10.200.0.4", true), device("pi-two", "10.200.0.3", true),
	}}
	// Its own address is another network's too.
	mapped := Network{Name: "workshop", State: Connected, Devices: []Device{
		{ID: "nas", Name: "nas", Addresses: []string{"10.200.0.2"}, LocalAddresses: []string{"198.19.63.2"}, Online: true},
	}}
	away := home
	away.State = Connecting
	for _, test := range []struct {
		typed    string
		networks []Network
		want     []string
	}{
		{"", []Network{home}, nil}, {"  ", []Network{home}, nil}, {"missing", []Network{home, corp, lab}, nil},
		{"nas", []Network{home, corp, lab}, []string{"nas.home 100.64.0.2", "nas.lab 10.144.144.2"}},
		{" NAS ", []Network{lab, home}, []string{"nas.lab 10.144.144.2", "nas.home 100.64.0.2"}},
		{".lab", []Network{home, lab}, []string{"nas.lab 10.144.144.2", "pi.lab 10.144.144.3", "router.lab 10.144.144.1"}},
		{"pi", []Network{pis}, []string{"pi.net 10.200.0.5", "pi-one.net 10.200.0.4", "pi-two.net 10.200.0.3", "pi-off.net 10.200.0.2", "old-pi.net 10.200.0.1"}},
		{"nas", []Network{away, lab}, []string{"nas.lab 10.144.144.2"}},
		// The others only start like it.
		{"100.64.0.2", []Network{corp, home}, []string{"nas.home 100.64.0.2", "build.corp 100.64.0.21", "ci.corp 100.64.0.22",
			"db.corp 100.64.0.23", "gitlab.corp 100.64.0.24", "wiki.corp 100.64.0.25"}},
		{"nas", []Network{mapped}, []string{"nas.workshop 198.19.63.2"}},
		{"10.200.0.2", []Network{mapped}, []string{"nas.workshop 10.200.0.2"}},
		{"198.19.63", []Network{mapped}, []string{"nas.workshop 198.19.63.2"}},
	} {
		var got []string
		for _, m := range FindInAll(test.networks, NewSearch(test.typed)) {
			got = append(got, m.Device.Name+"."+m.Network+" "+m.Address)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%q finds %q, want %q", test.typed, got, test.want)
		}
	}
}
