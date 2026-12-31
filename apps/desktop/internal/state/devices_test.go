package state_test

import (
	"testing"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/state"
)

func TestNextDevice(t *testing.T) {
	device := func(network, id string) DeviceItem {
		return DeviceItem{Device: model.DeviceKey{Network: network, Device: id}}
	}
	status := fixtures.Status(fixtures.Home(), fixtures.Lab())
	all := ItemsOf(status.ListDevices())
	found := ItemsOf(status.FindDevices(model.NewSearch("10.0.5.20"), fixtures.SharedAddress()))
	for _, test := range []struct {
		name  string
		items []DeviceItem
		from  DeviceItem
		step  int
		want  DeviceItem
	}{
		{"the next one", all, device("home", "nas"), 1, device("home", "phone")},
		{"those that are offline come last", all, device("home", "phone"), 1, device("home", "old-laptop")},
		{"in the next network", all, device("home", "old-laptop"), 1, device("lab", "nas")},
		{"before the first", all, device("home", "mac-mini"), -1, device("home", "mac-mini")},
		{"after the last", all, device("lab", "router"), 1, device("lab", "router")},
		{"one that is gone", all, device("lab", "gone"), 1, device("home", "mac-mini")},
		{"an address", found, AddressItem("home", "10.0.5.20"), 1, AddressItem("lab", "10.0.5.20")},
		{"nothing there", nil, device("lab", "pi"), 1, DeviceItem{}},
	} {
		if got := Next(test.items, test.from, test.step); got != test.want {
			t.Errorf("%s: %+v, want %+v", test.name, got, test.want)
		}
	}
	if got := Selected(all, device("lab", "pi")); got != device("lab", "pi") {
		t.Errorf("selected %+v, not what the user went to", got)
	}
	if got := Selected(all, DeviceItem{}); got != device("home", "mac-mini") {
		t.Errorf("selected %+v, not the best", got)
	}
}
