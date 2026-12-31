// Package config owns the configuration file: its format, validation, and
// reading and rewriting it (docs/decisions.md ADR-021, ADR-027).
//
// The file is HuJSON (JSON with comments and trailing commas). It holds only
// what the user wrote; core fills in defaults when it starts a network.
// Setting names match the local API's JSON names.
//
// Values are kept as written, as strings, so that validation is the one
// place that reports bad values, each with the path of its setting. Code
// that runs after validation may parse them without checking again.
package config

import (
	"cmp"
	"net/netip"
	"reflect"
)

// DefaultFakeipRange is used when Config.FakeipRange is empty.
const DefaultFakeipRange = "198.19.0.0/18"

// Config is the configuration file's content.
type Config struct {
	// Operators are standard users who may use Polynet, besides root and
	// admins (ADR-025).
	Operators []string `json:"operators,omitempty"`

	// FakeipRange is where Polynet takes the addresses it makes up from,
	// like "198.19.0.0/18" (ADR-016): this device's address on the local
	// TUN, and later fake IPs. Empty means DefaultFakeipRange. A change
	// takes effect when the daemon starts.
	FakeipRange string `json:"fakeipRange,omitempty"`

	// Networks are in priority order: when an address conflict is
	// otherwise tied, the earlier network wins (ADR-016).
	Networks []Network `json:"networks"`
}

// FakeipPrefix returns the range in FakeipRange, DefaultFakeipRange if it
// is empty. Call it only on a configuration that passed validation.
func (c *Config) FakeipPrefix() netip.Prefix {
	return netip.MustParsePrefix(cmp.Or(c.FakeipRange, DefaultFakeipRange))
}

// LocalAddr returns this device's address on the local TUN, the first
// usable address of FakeipPrefix: 198.19.0.1 by default. Call it only on a
// configuration that passed validation.
func (c *Config) LocalAddr() netip.Addr {
	return c.FakeipPrefix().Addr().Next()
}

// Network is one network. Exactly one of Tailscale and EasyTier is set.
type Network struct {
	// Name is the DNS suffix: hosts are <host>.<name>.
	Name string `json:"name"`

	// Inbound lets the network's devices connect to this one (ADR-031).
	Inbound bool `json:"inbound,omitempty"`

	// Paused keeps the network from connecting. It gives up its addresses and
	// DNS domains, but keeps its name and its login.
	Paused bool `json:"paused,omitempty"`

	Tailscale *Tailscale `json:"tailscale,omitempty"`
	EasyTier  *EasyTier  `json:"easytier,omitempty"`
}

// Equal reports whether n and other are the same network with the same
// settings. A setting that is left out equals one that spells its default out.
func (n Network) Equal(other Network) bool {
	return reflect.DeepEqual(n.spelledOut(), other.spelledOut())
}

// spelledOut returns n in the one form that all equal ones have.
func (n Network) spelledOut() Network {
	if n.Tailscale != nil {
		n.Tailscale = new(n.Tailscale.spelledOut())
	}
	if n.EasyTier != nil {
		n.EasyTier = new(n.EasyTier.spelledOut())
	}
	return n
}

// Tailscale is a tailnet's settings.
type Tailscale struct {
	// ControlURL is empty for Tailscale's own control server, or a
	// Headscale URL.
	ControlURL string `json:"controlUrl,omitempty"`

	// Hostname is empty for this device's name.
	Hostname string `json:"hostname,omitempty"`

	// AcceptRoutes says whether to reach the subnets that peers advertise.
	// Nil means yes; see AcceptsRoutes.
	AcceptRoutes *bool `json:"acceptRoutes,omitempty"`
}

// AcceptsRoutes returns AcceptRoutes, or true if it is not set.
func (t *Tailscale) AcceptsRoutes() bool {
	return t.AcceptRoutes == nil || *t.AcceptRoutes
}

func (t Tailscale) spelledOut() Tailscale {
	if t.ControlServer() == "" {
		t.ControlURL = ""
	}
	t.AcceptRoutes = new(t.AcceptsRoutes())
	return t
}

// EasyTier is an EasyTier network's settings.
type EasyTier struct {
	NetworkName string `json:"networkName"`

	// NetworkSecret appears only in this file and in API requests. It is
	// never logged, shown or returned.
	NetworkSecret string `json:"networkSecret"`

	// Peers are nodes to connect to, like "tcp://node.example.com:11010".
	Peers []string `json:"peers"`

	// IPv4 is this device's address and prefix length in the network, like
	// "10.144.144.5/24".
	IPv4 string `json:"ipv4"`

	// Hostname is empty for this device's name.
	Hostname string `json:"hostname,omitempty"`

	// AcceptRoutes says whether to reach the subnets that peers advertise.
	// Nil means yes; see AcceptsRoutes.
	AcceptRoutes *bool `json:"acceptRoutes,omitempty"`

	// PublicRoutes are ranges like "203.0.113.0/24" that peers may have or
	// advertise, besides the network's own and those for LANs: 10.0.0.0/8,
	// 172.16.0.0/12 and 192.168.0.0/16. Others are not used, because any
	// member can claim them (ADR-031).
	PublicRoutes []string `json:"publicRoutes,omitempty"`
}

// AcceptsRoutes returns AcceptRoutes, or true if it is not set.
func (e *EasyTier) AcceptsRoutes() bool {
	return e.AcceptRoutes == nil || *e.AcceptRoutes
}

func (e EasyTier) spelledOut() EasyTier {
	e.AcceptRoutes = new(e.AcceptsRoutes())
	if len(e.PublicRoutes) == 0 {
		e.PublicRoutes = nil
	}
	return e
}
