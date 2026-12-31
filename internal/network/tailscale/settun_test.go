package tailscale

import (
	"net"
	"reflect"
	"slices"
	"testing"

	"tailscale.com/net/netmon"
)

type fakeSystemTUN struct {
	name     string
	physical int
	waits    int
}

func (f *fakeSystemTUN) Interface() string      { return f.name }
func (f *fakeSystemTUN) WaitRoutes()            { f.waits++ }
func (f *fakeSystemTUN) PhysicalInterface() int { return f.physical }

func TestSetTUN(t *testing.T) {
	t.Cleanup(func() { netmon.RegisterInterfaceGetter(nil) }) // it is process-wide

	// addrs returns every interface tsnet sees, with its addresses.
	addrs := func() (netmon.InterfaceList, map[string][]net.Addr) {
		t.Helper()
		list, err := netmon.GetInterfaceList()
		if err != nil {
			t.Fatal(err)
		}
		m := make(map[string][]net.Addr)
		for _, i := range list {
			if m[i.Name], err = i.Addrs(); err != nil {
				t.Fatal(err)
			}
		}
		return list, m
	}
	all, allAddrs := addrs()
	if len(all) == 0 {
		t.Fatal("this machine has no interfaces")
	}

	loopback := all[slices.IndexFunc(all, netmon.Interface.IsLoopback)] // every machine has it
	nowhere := netmon.Interface{Interface: &net.Interface{Index: loopback.Index}, AltAddrs: []net.Addr{}}

	for i, hidden := range all {
		SetTUN(&fakeSystemTUN{name: hidden.Name})
		got, gotAddrs := addrs()
		want := append(slices.Delete(slices.Clone(all), i, i+1), nowhere)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("with %s hidden, tsnet sees %v, want %v", hidden.Name, got, want)
		}
		wantAddrs := map[string][]net.Addr{"": {}}
		for _, w := range want[:len(want)-1] {
			wantAddrs[w.Name] = allAddrs[w.Name]
		}
		if !reflect.DeepEqual(gotAddrs, wantAddrs) {
			t.Errorf("with %s hidden, tsnet sees addresses %v, want %v", hidden.Name, gotAddrs, wantAddrs)
		}
	}

	// LocalAddresses is what tsnet reports to the control server and peers.
	netmon.RegisterInterfaceGetter(nil) // the loop left one hidden
	regular, local, err := netmon.LocalAddresses()
	if err != nil {
		t.Fatal(err)
	}
	if len(local) == 0 {
		t.Fatal("this machine has no loopback address")
	}
	SetTUN(&fakeSystemTUN{name: loopback.Name})
	gotRegular, gotLoopback, err := netmon.LocalAddresses()
	if err != nil {
		t.Fatal(err)
	}
	if len(gotLoopback) != 0 || !reflect.DeepEqual(gotRegular, regular) {
		t.Errorf("with %s hidden, LocalAddresses = %v, %v; want %v and no loopback", loopback.Name, gotRegular, gotLoopback, regular)
	}

	tun := &fakeSystemTUN{name: "polynet-none0", physical: 7}
	SetTUN(tun)
	physical := netmon.Interface{Interface: &net.Interface{Index: 7, Flags: net.FlagUp}, AltAddrs: []net.Addr{}}
	if got, _ := addrs(); !reflect.DeepEqual(got, append(slices.Clone(all), physical)) {
		t.Errorf("with no such interface to hide, tsnet sees %v, want %v and %v", got, all, physical)
	}
	if tun.waits != 1 {
		t.Errorf("waited for the routes %d times for one list, want once", tun.waits)
	}
	if gotRegular, _, err := netmon.LocalAddresses(); err != nil || !reflect.DeepEqual(gotRegular, regular) {
		t.Errorf("with a physical interface, LocalAddresses = %v, %v; want %v", gotRegular, err, regular)
	}
}
