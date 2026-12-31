package easytier

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	corehost "github.com/easytier/easytier/easytier-go"

	"github.com/liangbai2333/polynet/internal/network"
)

// Config is what one EasyTier network needs to run. core translates the
// configuration file into it and fills in the defaults first
// (docs/decisions.md ADR-027).
//
// Printing a Config with fmt or slog never shows NetworkSecret.
type Config struct {
	// Name is the network's name in Polynet; hosts are <host>.<Name>.
	Name string

	// NetworkName and NetworkSecret identify the EasyTier network. The
	// secret must not be empty: an empty secret means an open network.
	NetworkName   string
	NetworkSecret string

	// Peers are the nodes to connect to, like "tcp://node.example.com:11010".
	// Each needs a port. The network only connects out to these and other
	// members; it listens on no port.
	Peers []string

	// IPv4 is this device's address in the network, with the network's
	// prefix length, like 10.144.144.5/24.
	IPv4 netip.Prefix

	// Hostname is this device's name in the network, the final value: at
	// most 32 characters, as EasyTier requires.
	Hostname string

	// AcceptRoutes makes the subnets that peers advertise reachable. Without
	// it, Status shows no Routes and no RefusedRoutes for them.
	AcceptRoutes bool

	// PublicRoutes are ranges that peers may have or advertise besides
	// claimRanges and the network's own (ADR-031). What is in none of them
	// goes to Peer.RefusedRoutes.
	PublicRoutes []netip.Prefix
}

// Format prints c without its secret, for every verb.
func (c Config) Format(f fmt.State, verb rune) {
	// A local type named Config, so that %#v reads easytier.Config{…}.
	type Config struct {
		Name          string
		NetworkName   string
		NetworkSecret string
		Peers         []string
		IPv4          netip.Prefix
		Hostname      string
		AcceptRoutes  bool
		PublicRoutes  []netip.Prefix
	}
	fmt.Fprintf(f, fmt.FormatString(f, verb), Config{
		Name:          c.Name,
		NetworkName:   c.NetworkName,
		NetworkSecret: redactedSecret(c.NetworkSecret),
		Peers:         c.Peers,
		IPv4:          c.IPv4,
		Hostname:      c.Hostname,
		AcceptRoutes:  c.AcceptRoutes,
		PublicRoutes:  c.PublicRoutes,
	})
}

// LogValue logs c without its secret.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("name", c.Name),
		slog.String("network_name", c.NetworkName),
		slog.String("network_secret", redactedSecret(c.NetworkSecret)),
		slog.Any("peers", c.Peers),
		slog.String("ipv4", c.IPv4.String()),
		slog.String("hostname", c.Hostname),
		slog.Bool("accept_routes", c.AcceptRoutes),
		slog.Any("public_routes", c.PublicRoutes),
	)
}

func redactedSecret(s string) string {
	if s == "" {
		return ""
	}
	return redacted
}

// Options are what a network gets from the process rather than from the
// configuration.
type Options struct {
	// Host is the easytier-go Host shared by all EasyTier networks. Required.
	Host *Host

	// Logger receives this network's events and state changes. Nil discards
	// them.
	Logger *slog.Logger

	// Receive takes the packets that the network delivers. Nil drops them.
	Receive network.Receiver

	// Owns reports whether what this device sends to an address ends up with
	// this very network. Packets that carry the network must not go there:
	// they would go around in circles. It is called often and must not
	// block. Nil means that no address does, as without a TUN.
	Owns func(netip.Addr) bool

	// NoSTUN turns off EasyTier's public STUN servers, so the network sends
	// nothing to the internet by itself. Tests set it. Without STUN, hole
	// punching cannot work.
	NoSTUN bool
}

// nodeURL is a peer URL reduced to what identifies the node, to recognize
// connections to the configured nodes.
type nodeURL struct {
	scheme, host, port string
}

// parseNodeURL accepts URLs with an explicit port. IP addresses are
// normalized, host names lowercased.
func parseNodeURL(s string) (nodeURL, bool) {
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return nodeURL{}, false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	if err != nil {
		return nodeURL{}, false
	}
	host := strings.ToLower(u.Hostname())
	if a, err := netip.ParseAddr(host); err == nil {
		host = a.Unmap().String()
	}
	return nodeURL{strings.ToLower(u.Scheme), host, strconv.FormatUint(port, 10)}, true
}

// validate checks c and o and returns the configured nodes.
func validate(c Config, o Options) ([]nodeURL, error) {
	var errs []error
	if c.Name == "" {
		errs = append(errs, errors.New("name is empty"))
	}
	if o.Host == nil {
		errs = append(errs, errors.New("no host"))
	}
	if c.NetworkSecret == "" {
		errs = append(errs, errors.New("network secret is empty"))
	}
	if !c.IPv4.IsValid() || !c.IPv4.Addr().Is4() || c.IPv4.Bits() >= 32 {
		errs = append(errs, fmt.Errorf("ipv4 %v is not an IPv4 address with a prefix shorter than /32", c.IPv4))
	}
	if c.Hostname == "" {
		errs = append(errs, errors.New("hostname is empty"))
	}
	nodes := make([]nodeURL, 0, len(c.Peers))
	for i, p := range c.Peers {
		n, ok := parseNodeURL(p)
		if !ok {
			errs = append(errs, fmt.Errorf("peers[%d] needs a host and a port", i))
			continue
		}
		if !slices.Contains(nodes, n) {
			nodes = append(nodes, n)
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("easytier: invalid config: %w", errors.Join(errs...))
	}

	// Built only for its checks. It cannot set the flags in toml.
	_, err := corehost.NewInstanceConfigBuilder(c.NetworkName).
		NetworkSecret(c.NetworkSecret).
		Hostname(c.Hostname).
		IPv4(c.IPv4).
		AddPeers(c.Peers...).
		Build()
	if err != nil {
		return nil, fmt.Errorf("easytier: %w", err)
	}
	return nodes, nil
}

// toml returns the configuration of the network's instance. mark is what
// sockets knows the network by.
func (c Config) toml(mark uint32, noSTUN bool) string {
	var b strings.Builder
	field := func(k string, v any) {
		j, err := json.Marshal(v) // JSON strings, numbers, booleans and arrays of strings are valid TOML
		if err != nil {
			panic(err) // only for other types
		}
		fmt.Fprintf(&b, "%s = %s\n", k, j)
	}
	field("hostname", c.Hostname)
	field("ipv4", c.IPv4.String())
	field("listeners", []string{})
	if noSTUN {
		field("stun_servers", []string{})
		field("stun_servers_v6", []string{})
	}
	b.WriteString("\n[network_identity]\n")
	field("network_name", c.NetworkName)
	field("network_secret", c.NetworkSecret)
	for _, p := range c.Peers {
		b.WriteString("\n[[peer]]\n")
		field("uri", p)
	}
	b.WriteString("\n[flags]\n")
	// easytier-go passes it on with every request for a socket. It does not
	// put it on any socket itself.
	field("socket_mark", mark)
	// By default, members with KCP or QUIC proxying on send their TCP
	// connections to this device through it. easytier-go cannot take them,
	// and they would hang. With these, the members send plain TCP packets,
	// which go through Polynet's own filter like all others (ADR-030).
	field("disable_kcp_input", true)
	field("disable_quic_input", true)
	return b.String()
}
