package fixtures

import (
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// Latencies are a minute of a device that is usually this far away.
func Latencies(around time.Duration) []time.Duration {
	shape := []float64{0, 0, .05, 0, -.05, -.1, 0, .1, .6, .3, 0, 0, 0, .05, 0, -.1, -.05, 0, 0}
	all := make([]time.Duration, 61)
	for second := range all {
		position := float64(second) * .3
		i := int(position)
		next := shape[min(i+1, len(shape)-1)]
		all[second] = time.Duration(float64(around) * (1 + shape[i] + (next-shape[i])*(position-float64(i))))
	}
	return all
}

// SharedAddress is an address behind a device in home and, at another address on
// this computer, behind one in lab.
func SharedAddress() []model.Destination {
	return []model.Destination{
		{Network: "home", Device: "nas", Address: "10.0.5.20", LocalAddress: "10.0.5.20"},
		{Network: "lab", Device: "pi", Address: "10.0.5.20", LocalAddress: "198.19.63.20"},
	}
}

// LongName is as long as a name can be.
const LongName = "the-very-long-name-of-a-network-that-goes-on-until-it-is-too-long"

// TroubledDevices have everything that can be different from the design:
// addresses that are taken, other relays, long names and addresses.
func TroubledDevices() model.Status {
	lab := Lab()
	lab.Mappings = append(lab.Mappings,
		model.Mapping{Remote: "10.144.144.2/32", Local: "198.19.1.2", TakenByLAN: true},
		model.Mapping{Remote: "192.168.1.0/24", TakenBy: []string{"home"}})
	lab.Devices = []model.Device{
		device("nas", "10.144.144.2", local("198.19.1.2"), routes("10.0.5.0/24", "172.16.0.0/16", "192.168.1.0/24"), noShortName, endpoint("node.example.com:11010")),
		device("pi", "10.144.144.3", relayed(model.Relay{Kind: model.RelayDevice, Name: "router"})),
		device("router", "10.144.144.1", local(), relayed(model.Relay{}), noShortName),
	}
	long := device("the-very-long-name-of-a-device-that-goes-on-until-it-is-too-long", "100.100.100.102",
		routes("203.0.113.128/25"), noShortName, system("android"), endpoint("[2001:db8:ab12:cd34:ef56:ab12:cd34:ef56]:41641"))
	long.ID = "long"
	long.Addresses = append(long.Addresses, "2001:db8:ab12:cd34:ef56:ab12:cd34:ef56")
	return Status(Home(), lab, model.Network{
		Name: LongName, Kind: model.Tailscale, State: model.Connected, HostName: "my-pc", Addresses: []string{"100.100.100.105"},
		Devices: []model.Device{long},
	})
}
