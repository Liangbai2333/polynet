package model_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

func TestContent(t *testing.T) {
	home, corp, lab, friends, workshop := fixtures.Home(), fixtures.Corp(), fixtures.Lab(), fixtures.Friends(), fixtures.Workshop()
	// The second attempt after the login expired: the refusal says more.
	again := fixtures.LoginFailed(corp)
	again.Problems = append([]Problem{{Code: problem.LoginExpired}}, again.Problems...)
	refused := Content{Kind: ContentLoginFailed, Detail: "register request: http 401: invalid key: unable to validate API key"}
	offline := Content{Kind: ContentOffline}
	for _, test := range []struct {
		name          string
		network       Network
		want, offline Content // while this computer is offline
	}{
		{"connected", home, Content{Kind: ContentDetails}, offline},
		{"paused", fixtures.Paused(lab), Content{Kind: ContentPaused}, Content{Kind: ContentPaused}},
		{"connecting", fixtures.Connecting(workshop), Content{Kind: ContentConnecting}, offline},
		{"logged out", fixtures.NeedsLogin(corp), Content{Kind: ContentNeedsLogin}, Content{Kind: ContentNeedsLogin}},
		{"login expired", fixtures.LoginExpired(corp), Content{Kind: ContentLoginExpired}, Content{Kind: ContentLoginExpired}},
		{"login refused", fixtures.LoginFailed(corp), refused, refused},
		{"login expired and refused", again, refused, refused},
		{"needs approval", fixtures.NeedsApproval(friends), Content{Kind: ContentNeedsApproval}, Content{Kind: ContentNeedsApproval}},
		{"cannot connect", fixtures.CannotConnect(workshop), Content{Kind: ContentCannotConnect}, offline},
		{"fake IP", fixtures.FakeIP(workshop), Content{Kind: ContentCannotConnect, FakeIP: FakeIP{"node.example.com", "198.18.0.5"}}, offline},
		// The devices stay.
		{"servers lost", fixtures.ServersLost(corp), Content{Kind: ContentDetails, ServersLost: true}, offline},
		{"servers lost because of a fake IP", fixtures.ServersFakeIP(corp),
			Content{Kind: ContentDetails, ServersLost: true, FakeIP: FakeIP{"controlplane.example.com", "198.18.0.7"}}, offline},
		{"failed", fixtures.Failed(workshop),
			Content{Kind: ContentStartFailed, Detail: "easytier: starting the instance: listen tcp 0.0.0.0:11010: bind: address already in use"},
			Content{Kind: ContentStartFailed, Detail: "easytier: starting the instance: listen tcp 0.0.0.0:11010: bind: address already in use"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.network.Content(false); got != test.want {
				t.Errorf("content %+v, want %+v", got, test.want)
			}
			if got := test.network.Reconnecting(true).Content(true); got != test.offline {
				t.Errorf("content while offline %+v, want %+v", got, test.offline)
			}
		})
	}
}

func TestSharedLANs(t *testing.T) {
	device := func(name string, online bool, routes ...string) Device {
		return Device{ID: name, Name: name, Online: online, Routes: routes}
	}
	for _, test := range []struct {
		name    string
		network Network
		want    []SharedLAN
	}{
		{"overlaps in every way", fixtures.Overlaps(), []SharedLAN{
			{Range: "10.0.5.0/24", Devices: []string{"gate-a", "gate-b"}, Online: true, Overlaps: []Overlap{{Network: "home", Local: "198.19.64.0/24"}}},
			{Range: "172.16.8.0/24", Devices: []string{"gate-b"}, Online: true, Overlaps: []Overlap{{Network: "lab"}}},
			{Range: "172.20.0.0/16", Devices: []string{"old-gate"}},
			{Range: "192.168.0.0/16", Devices: []string{"gate-a"}, Online: true, Overlaps: []Overlap{{Part: "192.168.1.0/24", Local: "198.19.65.0/24"}}},
		}},
		{"offline devices do not count if others are online",
			Network{Devices: []Device{device("a", false, "10.0.5.0/24"), device("b", true, "10.0.5.0/24")}},
			[]SharedLAN{{Range: "10.0.5.0/24", Devices: []string{"b"}, Online: true}}},
		// Another device shares a larger range, and the mapping is for all of it.
		{"part of a larger range that is mapped", Network{
			Devices:  []Device{device("a", true, "10.0.0.0/16"), device("b", true, "10.0.5.0/24")},
			Mappings: []Mapping{{Remote: "10.0.0.0/16", Local: "198.19.0.0/16", TakenBy: []string{"home"}}},
		}, []SharedLAN{
			{Range: "10.0.0.0/16", Devices: []string{"a"}, Online: true, Overlaps: []Overlap{{Network: "home", Local: "198.19.0.0/16"}}},
			{Range: "10.0.5.0/24", Devices: []string{"b"}, Online: true, Overlaps: []Overlap{{Network: "home", Local: "198.19.5.0/24"}}},
		}},
		{"mappings that do not matter", Network{
			Devices: []Device{device("a", true, "10.0.5.0/24")},
			Mappings: []Mapping{
				{Remote: "10.0.6.0/24", Local: "198.19.63.0/24", TakenBy: []string{"home"}},
				{Remote: "10.0.5.0/24", Local: "10.0.5.0/24"}, // nothing else has it
			},
		}, []SharedLAN{{Range: "10.0.5.0/24", Devices: []string{"a"}, Online: true}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.network.SharedLANs(); !reflect.DeepEqual(got, test.want) {
				t.Errorf("LANs\n%+v, want\n%+v", got, test.want)
			}
		})
	}
}

// As numbers and not as text, each once, and without what is not an IPv4 range:
// Polynet leads to no others.
func TestSharedLANsAreSortedByAddress(t *testing.T) {
	n := Network{Devices: []Device{{Name: "a", Online: true, Routes: []string{
		"192.168.7.0/24", "10.0.5.0/24", "fd00:1::/64", "9.0.0.0/8", "10.0.5.9/24", "10.0.5.0/16",
		"", "10.0.5.0", "10.0.5/24", "10.0.5.0/33", "10.0.5.256/24", "10.0.5.0/", "a.b.c.d/8",
	}}}}
	var ranges []string
	for _, lan := range n.SharedLANs() {
		ranges = append(ranges, lan.Range)
		if !slices.Equal(lan.Devices, []string{"a"}) {
			t.Errorf("devices of %s: %q", lan.Range, lan.Devices)
		}
	}
	if want := []string{"9.0.0.0/8", "10.0.0.0/16", "10.0.5.0/24", "192.168.7.0/24"}; !slices.Equal(ranges, want) {
		t.Errorf("ranges %q, want %q", ranges, want)
	}
}
