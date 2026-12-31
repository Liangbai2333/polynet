package tailscale

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/dns/publicdns"
	"tailscale.com/net/tsdial"
	"tailscale.com/tailcfg"
	"tailscale.com/types/dnstype"
	"tailscale.com/util/dnsname"

	"github.com/liangbai2333/polynet/internal/network"
)

// QueryDNS answers a DNS query with tsnet's resolver, which the official
// client serves at 100.100.100.100: it knows the tailnet's devices and the
// admin's own records, and passes queries for split DNS domains on to the
// servers the admin chose. It reaches a server on a peer, or in a subnet
// that a peer advertises, over the tailnet, whether or not this device
// refuses inbound connections. Any other server it reaches as any program on
// this machine would, over the machine's own routes. If those lead into
// Polynet's TUN (Options.RoutedToTUN), the server's address belongs to
// another network, where some other machine may have it. Then QueryDNS sends
// nothing and returns an error. It does the same for most servers that the
// admin gave as a URL; see elsewhere.
//
// The connections to a server over the tailnet are tsnet's own, and it takes
// the answers. Only what a server still sends once tsnet has closed one, such
// as the end of a TCP connection, goes to Options.Receive like any packet.
//
// It returns an error unless the network is connected. A query that is still
// running when Close is called ends with an error. Without a deadline in
// ctx, tsnet gives up after 10 seconds.
func (n *Network) QueryDNS(ctx context.Context, query []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("tailscale: DNS query: %w", err)
	}
	// This comes before taking n.mu, which Start holds until tsnet is up.
	if s := n.Status().State; s != network.Connected {
		return nil, fmt.Errorf("tailscale: DNS query: the network is not connected: %v", s)
	}
	ctx, done, ok := n.call(ctx)
	if !ok {
		return nil, errors.New("tailscale: DNS query: closed")
	}
	defer done()

	sys := n.srv.Sys()
	manager := sys.DNSManager.Get()
	if name, ok := questionName(query); ok {
		servers := manager.Resolver().GetUpstreamResolvers(name)
		if err := elsewhere(servers, n.inTailnet(sys.Dialer.Get()), n.opts.RoutedToTUN); err != nil {
			return nil, fmt.Errorf("tailscale: DNS query: %w", err)
		}
	}

	// The resolver changes the query it is given, and may still read it
	// after it returns. With "tcp" it does not cut the answer to what fits
	// in a UDP packet, and asks a server over TCP if the server does that.
	answer, err := manager.Query(ctx, slices.Clone(query), "tcp", netip.AddrPort{})
	if err != nil {
		return nil, fmt.Errorf("tailscale: DNS query: %w", err)
	}
	if isTruncated(answer) {
		return nil, errors.New("tailscale: DNS query: the server's answer is truncated, and asking over TCP failed")
	}
	return answer, nil
}

// isTruncated reports whether the DNS message msg has the TC bit set.
func isTruncated(msg []byte) bool { return len(msg) > 2 && msg[2]&0x02 != 0 }

// questionName returns the name in query's first question, in the form in
// which tsnet looks up its DNS servers. tsnet goes by the first question too,
// whatever follows it. ok is false if tsnet cannot read it either, and so
// asks no server.
func questionName(query []byte) (name dnsname.FQDN, ok bool) {
	var p dnsmessage.Parser
	if _, err := p.Start(query); err != nil {
		return "", false
	}
	q, err := p.Question()
	if err != nil {
		return "", false
	}
	name, err = dnsname.ToFQDN(lower(q.Name.String()))
	return name, err == nil
}

// lower returns s with ASCII letters in lower case. A name in DNS can have
// any bytes; strings.ToLower would replace those that are not UTF-8.
func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// inTailnet returns a function that reports whether d reaches an address over
// the tailnet, on another device or in a subnet behind one.
//
// UseNetstackForIP is how tsnet itself decides that, but it includes this
// device's own addresses. There, tsnet's peer API would pass a DNS query on
// to the servers this machine uses.
func (n *Network) inTailnet(d *tsdial.Dialer) func(netip.Addr) bool {
	return func(addr netip.Addr) bool {
		return d.UseNetstackForIP(addr) && !slices.Contains(n.Status().Self.Addrs, addr)
	}
}

// elsewhere returns an error if one of servers must not be asked because of
// where it is.
//
// A server given as an address must not be in another network of Polynet's:
// if it is not in the tailnet, packets to it must not go into the TUN. A nil
// routedToTUN means that none do.
//
// With a URL, the admin chooses the port and the path too, and tsnet POSTs
// the query there. That could set off anything in a service that only this
// machine or its local network can reach. So these are asked only as follows:
//
//   - An http:// server must be in the tailnet, given by its IP address. tsnet
//     means this form for peers alone.
//   - An https:// server must be a public one that tsnet has the addresses of.
//     It connects to any other at addresses that the admin chooses. It wants a
//     valid certificate there, but the server can redirect it to an http://
//     URL at another of these addresses. The tailnet is no exception, because
//     the address can leave it before tsnet follows the redirect.
//
// For tsnet, any other form is not a server that it can ask. That includes
// these two in upper case.
func elsewhere(servers []*dnstype.Resolver, inTailnet, routedToTUN func(netip.Addr) bool) error {
	for _, s := range servers {
		if at, ok := s.IPPort(); ok {
			if !inTailnet(at.Addr()) && routedToTUN != nil && routedToTUN(at.Addr().Unmap()) {
				return fmt.Errorf("the DNS server %q is not in this tailnet, and its address is in another network", s.Addr)
			}
			continue
		}
		switch {
		case strings.HasPrefix(s.Addr, "http://"):
			if host := urlAddr(s.Addr); !host.IsValid() || !inTailnet(host) {
				return fmt.Errorf("the DNS server %q is not on another device in this tailnet", s.Addr)
			}
		case strings.HasPrefix(s.Addr, "https://"):
			if len(publicdns.DoHIPsOfBase(s.Addr)) == 0 { // as tsnet looks them up
				return fmt.Errorf("the DNS server %q is not a public one that tsnet knows", s.Addr)
			}
		}
	}
	return nil
}

// urlAddr returns the host of rawURL if that is an IP address, and the zero
// Addr otherwise.
func urlAddr(rawURL string) netip.Addr {
	u, err := url.Parse(rawURL)
	if err != nil {
		return netip.Addr{}
	}
	addr, _ := netip.ParseAddr(u.Hostname())
	return addr
}

// keepInTailnet makes the HTTP client with which d asks http:// DNS servers
// connect only where inTailnet says. elsewhere has checked the server's URL
// by then, but the server may redirect the client to any other, and the
// configuration may have changed since. tsnet uses the client only for peers.
//
// The client is not meant to be changed, but has no setting for this. Nothing
// must be using it yet. TestDNSServerURL fails if tsnet stops using it.
func keepInTailnet(d *tsdial.Dialer, inTailnet func(netip.Addr) bool) {
	d.PeerAPITransport().DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		at, err := netip.ParseAddrPort(addr)
		if err != nil {
			return nil, err
		}
		if !inTailnet(at.Addr()) {
			return nil, fmt.Errorf("%v is not on another device in this tailnet", at)
		}
		return d.NetstackDialTCP(ctx, at)
	}
}

// dnsVersion returns a short string for network.Status.DNSVersion, made from
// what the admin configured that decides tsnet's answers: the admin's own
// records, and the split DNS domains with their servers. The order in which
// they come does not matter. It is empty if there are none, or if dns is nil.
//
// Names are taken as they are, because their case matters to tsnet.
func dnsVersion(dns *tailcfg.DNSConfig) string {
	if dns == nil {
		return ""
	}
	var items []string
	for _, r := range dns.ExtraRecords {
		items = append(items, fmt.Sprintf("record %q %q %q", r.Name, r.Type, r.Value))
	}
	for domain, servers := range dns.Routes {
		items = append(items, fmt.Sprintf("domain %q", domain))
		for _, s := range servers {
			items = append(items, fmt.Sprintf("server %q %q %v", domain, s.Addr, s.BootstrapResolution))
		}
	}
	if len(items) == 0 {
		return ""
	}
	slices.Sort(items)
	sum := sha256.Sum256([]byte(strings.Join(items, "\n")))
	return hex.EncodeToString(sum[:8])
}

// dnsDomains returns the domains that tsnet's resolver answers for the
// tailnet, in the form of network.Status.DNSDomains: its MagicDNS suffix, if
// MagicDNS is on, then its split DNS domains, and then the names of the
// admin's own records that are not in any of those. Each group is sorted.
// Both arguments are nil if there is no network map.
func dnsDomains(tailnet *ipnstate.TailnetStatus, dns *tailcfg.DNSConfig) []string {
	if tailnet == nil || dns == nil {
		return nil
	}
	type set = map[dnsname.FQDN]bool
	suffix, domains, records := make(set), make(set), make(set)
	add := func(to set, domain string) {
		// As tsnet does, which skips what is not a domain name. The root is
		// one, but would mean every name; tsnet's resolver is not for that.
		if d, err := dnsname.ToFQDN(lower(domain)); err == nil && d != "." {
			to[d] = true
		}
	}
	if tailnet.MagicDNSEnabled {
		add(suffix, tailnet.MagicDNSSuffix)
	}
	for domain := range dns.Routes {
		add(domains, domain)
	}
	for _, r := range dns.ExtraRecords {
		// The records that tsnet takes. For one outside those domains it
		// also answers for the names under it (coverExtraRecords in
		// ipn/ipnlocal/node_backend.go).
		if _, err := netip.ParseAddr(r.Value); err == nil && (r.Type == "" || r.Type == "A" || r.Type == "AAAA") {
			add(records, r.Name)
		}
	}

	maps.DeleteFunc(domains, func(d dnsname.FQDN, _ bool) bool { return suffix[d] })
	own := make(set) // the records that are not in another domain
	for r := range records {
		covered := suffix[r] || domains[r]
		for up := r.Parent(); up != "" && !covered; up = up.Parent() {
			covered = suffix[up] || domains[up] || records[up]
		}
		if !covered {
			own[r] = true
		}
	}

	var list []string
	for _, group := range []set{suffix, domains, own} {
		start := len(list)
		for d := range group {
			list = append(list, d.WithoutTrailingDot())
		}
		slices.Sort(list[start:])
	}
	return list
}
