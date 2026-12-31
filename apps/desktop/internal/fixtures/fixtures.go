// Package fixtures has made-up networks, for pictures, tests and the app
// without a daemon: names and addresses from ranges that are reserved for this.
// The app for macOS has the same (PolynetFixtures), so that the pictures of both
// can be compared.
package fixtures

import (
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// device has what most of them have in common: it is online, with a direct
// path, a short name and the same address everywhere.
func device(name, address string, change ...func(*model.Device)) model.Device {
	d := model.Device{ID: name, Name: name, Addresses: []string{address}, LocalAddresses: []string{address}, Online: true, Path: model.Direct, ShortName: true}
	for _, f := range change {
		f(&d)
	}
	return d
}

func system(name string) func(*model.Device)      { return func(d *model.Device) { d.System = name } }
func endpoint(at string) func(*model.Device)      { return func(d *model.Device) { d.Endpoint = at } }
func routes(ranges ...string) func(*model.Device) { return func(d *model.Device) { d.Routes = ranges } }
func local(addresses ...string) func(*model.Device) {
	return func(d *model.Device) { d.LocalAddresses = addresses }
}
func noShortName(d *model.Device) { d.ShortName = false }
func idle(d *model.Device)        { d.Path, d.Endpoint = model.UnknownPath, "" }
func offline(d *model.Device)     { d.Online, d.Path = false, model.UnknownPath }

func relayed(r model.Relay) func(*model.Device) {
	return func(d *model.Device) { d.Path, d.Relay = model.Relayed, r }
}

func magicDNS(suffix string) *model.MagicDNS { return &model.MagicDNS{Enabled: true, Suffix: suffix} }

func problems(network string, code problem.Code, params ...string) []model.Problem {
	p := model.Problem{Code: code, Params: map[string]string{problem.ParamNetwork: network}}
	for i := 0; i < len(params); i += 2 {
		p.Params[params[i]] = params[i+1]
	}
	return []model.Problem{p}
}

// Home, Corp and Lab are the networks of the design.
func Home() model.Network {
	return model.Network{
		Name: "home", Kind: model.Tailscale, State: model.Connected, HostName: "my-pc", Addresses: []string{"100.64.0.5"},
		Devices: []model.Device{
			device("mac-mini", "100.64.0.3", system("macOS"), endpoint("203.0.113.8:41641")),
			device("nas", "100.64.0.2", routes("10.0.5.0/24"), system("linux"), endpoint("203.0.113.7:41641")),
			device("old-laptop", "100.64.0.6", offline, system("windows")),
			device("phone", "100.64.0.4", relayed(model.Relay{Kind: model.RelayServer, Code: "tok", Name: "Tokyo"}), system("iOS")),
		},
		MagicDNS: magicDNS("tail1234.ts.net"),
	}
}

func Corp() model.Network {
	n := model.Network{
		Name: "corp", Kind: model.Tailscale, State: model.Connected, HostName: "my-pc", Addresses: []string{"100.64.0.9"},
		MagicDNS: magicDNS("tail5678.ts.net"),
	}
	for i, name := range []string{"build", "ci", "db", "gitlab", "wiki"} {
		at := string(rune('1' + i))
		d := device(name, "100.64.0.2"+at, system("linux"), endpoint("203.0.113.2"+at+":41641"))
		if name == "ci" || name == "wiki" {
			idle(&d)
		}
		n.Devices = append(n.Devices, d)
	}
	return n
}

func Lab() model.Network {
	return model.Network{
		Name: "lab", Kind: model.EasyTier, State: model.Connected, Inbound: true, HostName: "my-pc",
		Addresses: []string{"10.144.144.5"},
		Devices: []model.Device{
			device("nas", "10.144.144.2", noShortName),
			device("pi", "10.144.144.3", routes("10.0.5.0/24")),
			device("router", "10.144.144.1"),
		},
		Mappings: []model.Mapping{{Remote: "10.0.5.0/24", Local: "198.19.63.0/24", TakenBy: []string{"home"}}},
	}
}

// Friends and Workshop are networks that are joined.
func Friends() model.Network {
	return model.Network{
		Name: "friends", Kind: model.Tailscale, State: model.Connected, HostName: "my-pc", Addresses: []string{"100.64.0.31"},
		Devices: []model.Device{
			device("nas", "100.64.0.32", noShortName, system("linux")),
			device("printer", "100.64.0.33", idle, system("linux")),
		},
		MagicDNS: magicDNS("tail9012.ts.net"),
	}
}

func Workshop() model.Network {
	return model.Network{
		Name: "workshop", Kind: model.EasyTier, State: model.Connected, HostName: "my-pc", Addresses: []string{"10.200.0.5"},
		Devices: []model.Device{device("nas", "10.200.0.2", noShortName), device("render", "10.200.0.3")},
	}
}

// Paused is a network that is off.
func Paused(n model.Network) model.Network {
	return model.Network{Name: n.Name, Kind: n.Kind, Paused: true}
}

// NeedsLogin, LoginExpired and the others are networks that are not doing as
// well.
func NeedsLogin(n model.Network) model.Network {
	return model.Network{Name: n.Name, Kind: n.Kind, State: model.NeedsLogin}
}

func LoginExpired(n model.Network) model.Network {
	n = NeedsLogin(n)
	n.Problems = problems(n.Name, problem.LoginExpired)
	return n
}

func Connecting(n model.Network) model.Network {
	return model.Network{Name: n.Name, Kind: n.Kind, State: model.Connecting}
}

func NeedsApproval(n model.Network) model.Network {
	return model.Network{
		Name: n.Name, Kind: n.Kind, State: model.Connecting, HostName: n.HostName, Addresses: n.Addresses,
		Problems: problems(n.Name, problem.NeedsApproval),
	}
}

func CannotConnect(n model.Network) model.Network {
	n = Connecting(n)
	n.Problems = problems(n.Name, problem.CannotConnect)
	return n
}

// ServersLost was connected, and lost its servers.
func ServersLost(n model.Network) model.Network {
	n.Problems = problems(n.Name, problem.CannotConnect)
	return n
}

func Failed(n model.Network) model.Network {
	return model.Network{
		Name: n.Name, Kind: n.Kind, State: model.Failed,
		Problems: problems(n.Name, problem.NetworkStartFailed, "detail", "easytier: starting the instance: listen tcp 0.0.0.0:11010: bind: address already in use"),
	}
}

// Overlaps has LANs that overlap in every way there is, and an address that is
// taken.
func Overlaps() model.Network {
	return model.Network{
		Name: "office", Kind: model.Tailscale, State: model.Connected, HostName: "my-pc", Addresses: []string{"100.64.0.12"},
		Devices: []model.Device{
			device("gate-a", "100.64.0.40", routes("10.0.5.0/24", "192.168.0.0/16")),
			device("gate-b", "100.64.0.41", routes("10.0.5.0/24", "172.16.8.0/24")),
			device("nas", "100.64.0.2", local("198.19.7.2"), noShortName),
			device("old-gate", "100.64.0.42", routes("172.20.0.0/16"), offline),
		},
		Mappings: []model.Mapping{
			{Remote: "10.0.5.0/24", Local: "198.19.64.0/24", TakenBy: []string{"home"}},
			{Remote: "100.64.0.2/32", Local: "198.19.7.2/32", TakenBy: []string{"home"}},
			{Remote: "172.16.8.0/24", TakenBy: []string{"lab"}},
			{Remote: "192.168.1.0/24", Local: "198.19.65.0/24", TakenByLAN: true},
		},
		MagicDNS: &model.MagicDNS{},
	}
}

// Long has names as long as they can be, and addresses that are longer than
// usual.
func Long() model.Network {
	return model.Network{
		Name: "headquarters-and-all-the-branch-offices-of-the-entire-company", Kind: model.Tailscale, State: model.Connected,
		HostName: "the-laptop-that-stands-on-the-desk-next-to-the-window-upstairs", Addresses: []string{"fd7a:115c:a1e0:ab12:4843:cd96:6258:b240"},
		Devices: []model.Device{
			device("build-server-with-the-longest-name-that-a-device-can-ever-have1", "100.100.100.101", routes("100.100.200.0/24")),
			device("build-server-with-the-longest-name-that-a-device-can-ever-have2", "fd7a:115c:a1e0:ab12:4843:cd96:6258:b241", relayed(model.Relay{})),
		},
		Mappings: []model.Mapping{{Remote: "100.100.200.0/24", Local: "198.19.63.0/24", TakenBy: []string{"home"}}},
		MagicDNS: magicDNS("headquarters-and-all-the-branch-offices.example.com"),
	}
}

// Many are more networks than fit into the panel or the sidebar.
func Many() []model.Network {
	all := []model.Network{Home(), Corp(), Lab()}
	for i := range 12 {
		n := Workshop()
		n.Name = "site-" + strconv.Itoa(i+1)
		if i == 0 {
			n.Name, n.State = "a-network-with-the-longest-name-that-somebody-would-type", model.Connecting
		}
		all = append(all, n)
	}
	return all
}

// Status is a daemon with these networks, or with those of the design.
func Status(networks ...model.Network) model.Status {
	if len(networks) == 0 {
		networks = []model.Network{Home(), Corp(), Lab()}
	}
	return model.Status{StartedAt: time.Unix(1_798_000_000, 0), Networks: networks}
}

// NoNetworks is a daemon without any.
func NoNetworks() model.Status {
	s := Status()
	s.Networks = nil
	return s
}

// Offline is a computer without a network connection.
func Offline() model.Status {
	home := Home()
	home.State = model.Connecting
	s := Status(home, Connecting(Workshop()))
	s.Offline = true
	return s
}

// Meter is the traffic of these networks, with the speeds of the design.
func Meter(s model.Status) model.Meter { return model.Meter{}.Add(Traffic(s, 0)).Add(Traffic(s, 1)) }

// Traffic is what the daemon says about their traffic at a second.
func Traffic(s model.Status, second uint64) model.Traffic {
	// In KB: what was there at second 0, and what is added every second.
	total := func(received, sent, down, up uint64) model.Bytes {
		return model.Bytes{Sent: (sent + up*second) * 1000, Received: (received + down*second) * 1000}
	}
	all := map[string]model.NetworkTraffic{
		"home": {
			Total:   total(1_204_800, 341_100, 32, 4),
			Devices: map[string]model.Bytes{"nas": total(1_200_000, 340_000, 28, 3), "phone": total(4800, 1100, 4, 1)},
			Minutes: minutes(187, 143, .02, bump{17, 3, .1}, bump{51, 3, 1}),
		},
		"corp": {
			Total:   total(820_000, 96_000, 12, 1),
			Devices: map[string]model.Bytes{"gitlab": total(820_000, 96_000, 12, 1)},
			Minutes: minutes(144, 44, .02, bump{15, 3, 1}, bump{52, 3, .2}),
		},
		"lab": {
			Total:   total(210_000, 62_000, 4, 1),
			Devices: map[string]model.Bytes{"nas": total(210_000, 62_000, 4, 1)},
			Minutes: minutes(47, 17, .02, bump{16, 4, .5}, bump{34, 2, 1}, bump{51, 3, .4}),
		},
		"friends":  {Total: total(300, 100, 2, 1), Minutes: minutes(.3, .1, 0, bump{59, .7, 1})},
		"workshop": {Total: total(300, 100, 2, 1), Minutes: minutes(.3, .1, 0, bump{59, .7, 1})},
	}
	t := model.Traffic{Elapsed: 2*time.Hour + time.Duration(second)*time.Second, Networks: map[string]model.NetworkTraffic{}}
	for _, n := range s.Networks {
		if traffic, ok := all[n.Name]; ok {
			t.Networks[n.Name] = traffic
		}
	}
	return t
}

type bump struct{ at, width, height float64 }

// minutes is an hour with some megabytes in all, most of it around some minutes.
func minutes(received, sent, quiet float64, bumps ...bump) []model.Bytes {
	weights, sum := make([]float64, 60), 0.0
	for i := range weights {
		weights[i] = quiet
		for _, b := range bumps {
			d := (float64(i) - b.at) / b.width
			weights[i] += b.height * math.Exp(-d*d)
		}
		sum += weights[i]
	}
	return slices.Collect(func(yield func(model.Bytes) bool) {
		for _, w := range weights {
			if !yield(model.Bytes{Sent: uint64(sent * 1e6 * w / sum), Received: uint64(received * 1e6 * w / sum)}) {
				return
			}
		}
	})
}

// Mistakes are what is wrong with a configuration file that somebody has edited.
func Mistakes() []model.Problem {
	var out []model.Problem
	for _, m := range [][2]string{
		{"networks[0].name", problem.ReasonReservedName},
		{"networks[1].easytier.ipv4", problem.ReasonInvalid},
		{"networks[1].easytier.peer", problem.ReasonUnknownField},
		{"networks[1].easytier.peers", problem.ReasonMissing},
		{"networks[2]", problem.ReasonKindCount},
	} {
		out = append(out, model.Problem{Code: problem.InvalidConfig, Params: map[string]string{problem.ParamField: m[0], problem.ParamReason: m[1]}})
	}
	return out
}
