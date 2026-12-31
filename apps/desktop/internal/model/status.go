// Package model has what the app knows and the rules about it, as plain Go
// values. It knows neither MyGo nor protobuf. The app for macOS has the same in
// PolynetModel.
package model

import (
	"slices"
	"strings"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

// Status is the full state of the daemon. Each new one replaces the one before.
type Status struct {
	StartedAt time.Time
	// Networks are in configuration order: the first with a name or an address
	// wins.
	Networks []Network
	// Problems belong to no single network, such as conflicts.
	Problems []Problem
	// Offline says that this computer has no network connection at all, so no
	// network is connected.
	Offline bool
}

type Kind int

const (
	Tailscale Kind = iota + 1
	EasyTier
)

// Name is a product name, the same in every language.
func (k Kind) Name() string {
	switch k {
	case Tailscale:
		return "Tailscale"
	case EasyTier:
		return "EasyTier"
	}
	return ""
}

type NetworkState int

const (
	Stopped NetworkState = iota
	Starting
	NeedsLogin
	Connecting
	Connected
	Failed
)

// Network is identified by its name.
type Network struct {
	Name   string
	Kind   Kind
	State  NetworkState
	Paused bool
	// Inbound says whether the network's devices may connect to this computer.
	Inbound bool
	// LoginURL is set while a login waits for the user.
	LoginURL string
	Problems []Problem
	// HostName and Addresses are this computer's in the network.
	HostName  string
	Addresses []string
	Devices   []Device // sorted by name
	// Mappings are ranges that have other addresses on this computer, because
	// they were taken.
	Mappings []Mapping
	// MagicDNS is for tailnets only, and only when it is known.
	MagicDNS *MagicDNS
}

// MagicDNS is whether a tailnet has names of its own for its devices, and in
// which domain.
type MagicDNS struct {
	Enabled bool
	Suffix  string // "tail1234.ts.net"
}

// Condition is how a network is doing, as the user should see it.
type Condition int

const (
	IsConnected Condition = iota
	IsConnecting
	IsPaused
	NeedsUserLogin
	// NeedsApproval: logged in, but the tailnet's admin has to let this computer
	// in first.
	NeedsApproval
	// CannotConnect: the daemon has not reached the network for a while and keeps
	// trying. A tailnet that was connected before still has its devices, and those
	// with a direct path may work.
	CannotConnect
	// HasFailed: it does not try any more; the problems say why.
	HasFailed
)

func (n Network) Condition() Condition {
	if n.Paused {
		return IsPaused
	}
	stuck := n.has(problem.CannotConnect) || n.has(problem.FakeIP)
	switch n.State {
	case Connected:
		if stuck {
			return CannotConnect
		}
		return IsConnected
	case NeedsLogin:
		return NeedsUserLogin
	case Failed:
		return HasFailed
	}
	if n.has(problem.NeedsApproval) {
		return NeedsApproval
	}
	if stuck {
		return CannotConnect
	}
	return IsConnecting
}

func (n Network) has(code problem.Code) bool {
	return slices.ContainsFunc(n.Problems, func(p Problem) bool { return p.Code == code })
}

// LoginExpired says that this computer was logged in, and the user did not log
// out. Most often the key expired; the tailnet's admin can also remove it.
func (n Network) LoginExpired() bool {
	return n.Condition() == NeedsUserLogin && n.has(problem.LoginExpired)
}

// Online is how many devices are online, and Offline how many are not.
func (n Network) Online() int {
	count := 0
	for _, d := range n.Devices {
		if d.Online {
			count++
		}
	}
	return count
}

func (n Network) Offline() int { return len(n.Devices) - n.Online() }

// OrderedDevices are as lists show them: the ones that are online first.
func (n Network) OrderedDevices() []Device {
	devices := slices.Clone(n.Devices)
	slices.SortStableFunc(devices, func(a, b Device) int {
		switch {
		case a.Online == b.Online:
			return 0
		case a.Online:
			return -1
		}
		return 1
	})
	return devices
}

// Reconnecting is the network as the pages show it while this computer is
// offline: whether it was connected or could not connect before, it will be
// connected again without the user.
func (n Network) Reconnecting(is bool) Network {
	switch n.Condition() {
	case IsConnected, IsConnecting, CannotConnect:
		if is {
			n.State, n.Problems = Connecting, nil
		}
	}
	return n
}

// Reconnecting is the status as lists show it, also while this computer is
// offline.
func (s Status) Reconnecting() Status {
	networks := make([]Network, len(s.Networks))
	for i, n := range s.Networks {
		networks[i] = n.Reconnecting(s.Offline)
	}
	s.Networks = networks
	return s
}

// Network returns the network with this name.
func (s Status) Network(name string) (Network, bool) {
	i := slices.IndexFunc(s.Networks, func(n Network) bool { return n.Name == name })
	if i < 0 {
		return Network{}, false
	}
	return s.Networks[i], true
}

// Device is another device in a network.
type Device struct {
	ID   string // stable within its network, and only there
	Name string // the <host> in <host>.<network>
	// Addresses are its own in the network. LocalAddresses are those to use for it
	// on this computer; there are none if it cannot be reached.
	Addresses      []string
	LocalAddresses []string
	Routes         []string // the LAN ranges behind it
	Online         bool
	Path           Path
	// Relay is what is between, if the path is Relayed. Its kind is 0 if it is
	// not known.
	Relay Relay
	// ShortName says whether the name alone, without the network's, leads to this
	// device.
	ShortName bool
	// System is as the device reports it: "linux", "macOS", "windows", "iOS",
	// "android". Empty if it is not known, as always in EasyTier networks.
	System string
	// Endpoint is where the device is if the path is direct,
	// "203.0.113.5:41641". Empty if it is not known.
	Endpoint string
}

// DeviceKey is a device of any network.
type DeviceKey struct{ Network, Device string }

type Path int

const (
	UnknownPath Path = iota
	Direct
	Relayed
)

type RelayKind int

const (
	// RelayServer is one of Tailscale's.
	RelayServer RelayKind = iota + 1
	// RelayDevice is another device in the network; its name may be empty.
	RelayDevice
)

type Relay struct {
	Kind RelayKind
	Code string // of a server's region, "tok"
	Name string // of the region, in English, or of the device
}

// Mapping is a range of a network's addresses and what stands for it on this
// computer.
type Mapping struct {
	Remote string
	// Local is empty if there was no room: the range cannot be reached.
	Local string
	// What has the range: the LAN that this computer is in, earlier networks, or
	// both.
	TakenByLAN bool
	TakenBy    []string
}

// Problem is something that the daemon reports. The app chooses the words; the
// codes and their parameters are in internal/problem.
type Problem = problem.Problem

// ofDevice says whether the mapping is for the address of a device,
// "100.64.0.1/32", and not for a LAN behind one.
func (n Network) ofDevice(m Mapping) bool {
	address, ok := strings.CutSuffix(m.Remote, "/32")
	return ok && slices.ContainsFunc(n.Devices, func(d Device) bool { return slices.Contains(d.Addresses, address) })
}
