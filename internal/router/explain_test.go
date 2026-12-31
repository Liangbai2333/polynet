package router

import (
	"reflect"
	"testing"

	"github.com/liangbai2333/polynet/internal/network"
)

// Every range that got other addresses says what comes before it.
func TestExplain(t *testing.T) {
	because := func(remote, local string, lan bool, networks ...string) Range {
		return Range{Remote: prefix(remote), Local: prefix(local), LAN: lan, Networks: networks}
	}
	with := func(p string, s network.Status) network.Status {
		s.Prefix = prefix(p)
		return s
	}
	for _, tt := range []struct {
		name string
		lan  []string
		nets []network.Status // the last one is checked
		want []Range
	}{
		{
			name: "nothing",
			lan:  []string{"192.168.1.0/24"},
			nets: []network.Status{advertised("10.0.0.0/24"), advertised("10.0.1.0/24")},
		},
		{
			name: "the LAN",
			lan:  []string{"192.168.1.0/24"},
			nets: []network.Status{advertised("10.0.0.0/24"), advertised("192.168.1.0/24")},
			want: []Range{because("192.168.1.0/24", "198.19.63.0/24", true)},
		},
		{
			name: "one of two networks",
			nets: []network.Status{advertised("10.0.1.0/24"), advertised("10.0.0.0/24"), advertised("10.0.0.0/24")},
			want: []Range{because("10.0.0.0/24", "198.19.63.0/24", false, "b")},
		},
		{
			name: "two networks in configuration order",
			nets: []network.Status{advertised("10.0.0.0/25"), advertised("10.0.0.0/24"), advertised("10.0.0.0/24")},
			want: []Range{because("10.0.0.0/24", "198.19.62.0/24", false, "a", "b")},
		},
		{
			name: "the LAN and three networks",
			lan:  []string{"10.0.0.128/26"},
			nets: []network.Status{
				advertised("10.0.0.0/24"), advertised("10.0.0.7/32"), advertised("10.0.0.0/16"), advertised("10.0.0.0/24"),
			},
			want: []Range{because("10.0.0.0/24", "198.19.61.0/24", true, "a", "b", "c")},
		},
		{
			// The rest of the /16 keeps its addresses.
			name: "parts of a range",
			lan:  []string{"10.0.9.0/24"},
			nets: []network.Status{advertised("10.0.1.0/24", "10.0.3.0/24"), advertised("10.0.2.0/24", "10.0.3.128/25"), advertised("10.0.0.0/16")},
			want: []Range{
				because("10.0.1.0/24", "198.19.62.0/24", false, "a"),
				because("10.0.2.0/24", "198.19.61.0/24", false, "b"),
				because("10.0.3.0/24", "198.19.60.0/24", false, "a", "b"),
				because("10.0.9.0/24", "198.19.59.0/24", true),
			},
		},
		{
			name: "many ranges in one of an earlier network",
			nets: []network.Status{advertised("10.0.0.0/16"), advertised("10.0.1.0/24", "10.0.2.0/24", "10.1.0.0/24")},
			want: []Range{
				because("10.0.1.0/24", "198.19.63.0/24", false, "a"),
				because("10.0.2.0/24", "198.19.62.0/24", false, "a"),
			},
		},
		{
			name: "the prefix of an EasyTier network, which has no peer there",
			nets: []network.Status{with("10.0.0.0/24", joined("10.0.0.1")), advertised("10.0.0.64/26")},
			want: []Range{because("10.0.0.64/26", "198.19.63.192/26", false, "a")},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := request(tt.nets...)
			for _, p := range tt.lan {
				q.LAN = append(q.LAN, prefix(p))
			}
			last := q.Nets[len(q.Nets)-1].Port
			if got := Compute(q).Snapshot.Changed(last); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// Addresses are kept for a network that is not there, so it is still the
// reason.
func TestExplainRemembered(t *testing.T) {
	q := request(advertised("10.0.0.0/24"), advertised("10.0.0.0/24"))
	b := q.Nets[1]
	want := []Range{{Remote: prefix("10.0.0.0/24"), Local: prefix("198.19.63.0/24"), Networks: []string{"a"}}}
	q.Memory = Compute(q).Memory
	for name, nets := range map[string][]Input{
		"paused":        {b},
		"disconnected":  {{Port: q.Nets[0].Port}, b},
		"without peers": {{Port: q.Nets[0].Port, Status: advertised()}, b},
	} {
		q.Nets = nets
		if got := Compute(q).Snapshot.Changed(b.Port); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}

	// Without the memory, nothing has the addresses.
	q.Memory = nil
	q.Nets = []Input{b}
	if got := Compute(q).Snapshot.Changed(b.Port); got != nil {
		t.Errorf("forgotten: got %+v", got)
	}
}
