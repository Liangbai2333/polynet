package dns

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/router"
)

// Address is an IPv4 address of a name.
type Address struct {
	Remote netip.Addr // in the network, or anywhere else, like on the internet

	// Local is what stands for Remote on this device, often Remote itself.
	// The zero Addr means that the address cannot be used, so DNS answers do
	// not have it: it cannot be reached, or it would lead to another network.
	Local netip.Addr
}

// ErrNotConnected is an error of Lookup: the network is not connected, or paused.
var ErrNotConnected = errors.New("the network is not connected")

func (a Address) usable() bool { return a.Local.IsValid() }

// Lookup returns the IPv4 addresses of name, by the same rules as answers to
// DNS queries, and the port of the network that answers for it.
//
// from is nil if no network does, if Polynet does not forward to that
// network, or if name cannot be a domain name. There are no addresses if the
// name does not exist or has none. It returns an error, but also from, if
// that is not known: the network is not connected (ErrNotConnected) or has too
// many domains, or its resolver fails or takes too long. Callers must not modify
// addrs.
func (t *Table) Lookup(ctx context.Context, name string) (from *router.Port, addrs []Address, err error) {
	name = canonical(name)
	if host, short := shortName(name); short {
		m := t.shortOwner(host)
		if m == nil {
			return nil, nil, nil
		}
		// The answer to the system hides that the network is away.
		name = host + "." + m.Name
	}
	z, _, ok := t.zone(name)
	if !ok || z.Port == nil {
		return nil, nil, nil
	}
	q := dnsmessage.Question{Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}
	if q.Name, err = dnsmessage.NewName(name + "."); err != nil {
		return nil, nil, nil
	}
	// Names that do not fit into a query, like those with empty labels, do
	// not exist in DNS.
	if _, err := (&dnsmessage.Message{Questions: []dnsmessage.Question{q}}).Pack(); err != nil {
		return nil, nil, nil
	}

	a, ask := t.answer(q, reply{})
	if ask != nil {
		ctx, cancel := context.WithTimeout(ctx, queryTimeout)
		defer cancel()
		msg, err := ask.ask(ctx, uint16(rand.Uint32()), q)
		if err != nil {
			return z.Port, nil, fmt.Errorf("no answer from the network's resolver: %w", err)
		}
		a, _ = t.answer(q, reply{ask, msg})
	}
	switch {
	case a.rcode == dnsmessage.RCodeSuccess:
		return z.Port, a.addrs, nil
	case a.rcode == dnsmessage.RCodeNameError:
		return z.Port, nil, nil
	case !z.ready:
		return z.Port, nil, ErrNotConnected
	case z.held:
		return z.Port, nil, errors.New("the network has too many domains, and Polynet does not take on the one that the name is in")
	}
	return z.Port, nil, fmt.Errorf("the network's resolver answered %v", a.rcode)
}
