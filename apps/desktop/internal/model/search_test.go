package model_test

import (
	"slices"
	"testing"

	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

func TestSearchMatches(t *testing.T) {
	nas := Device{ID: "nas", Name: "nas", Addresses: []string{"10.144.144.2"}, LocalAddresses: []string{"198.19.1.2"}}
	for typed, want := range map[string]Match{
		"nas": ExactMatch, "NAS": ExactMatch, " nas ": ExactMatch, "nas.lab": ExactMatch, "Nas.Lab.": ExactMatch,
		"10.144.144.2": ExactMatch, "198.19.1.2": ExactMatch, "n": StartOfName, "nas.l": StartOfName,
		"as": PartOfName, "lab": PartOfName, "10.144": StartOfAddress, "198.19.1": StartOfAddress,
		"": NoMatch, " ": NoMatch, "nas.home": NoMatch, "nasty": NoMatch, "144.2": NoMatch,
	} {
		if got := NewSearch(typed).Match(nas, "lab"); got != want {
			t.Errorf("%q: %v, want %v", typed, got, want)
		}
	}
}

func TestFindGivesTheBestFirst(t *testing.T) {
	n := Network{Name: "home", State: Connected}
	for _, name := range []string{"my-nas", "nas-2", "old", "nas"} {
		n.Devices = append(n.Devices, Device{ID: name, Name: name, Addresses: []string{"10.0.0.1"}, Online: name != "nas"})
	}
	var got []string
	for _, f := range n.Find(NewSearch("nas")) {
		got = append(got, f.Device.Name)
	}
	if want := []string{"nas", "nas-2", "my-nas"}; !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

func TestOnlyWholeAddressesAndDomainsAreLookedUp(t *testing.T) {
	for typed, want := range map[string]bool{
		"10.0.5.20": true, "camera.home": true, "nas.example.com.": true, "_http.local": true, "nas": false,
		"10.0.5": false, "10.0.5.": false, "10.0.5.256": false, "a..b": false, ".home": false,
		"my nas.home": false, "书房.home": false, "": false,
	} {
		if got := NewSearch(typed).CanBeResolved(); got != want {
			t.Errorf("%q: %v, want %v", typed, got, want)
		}
	}
}
