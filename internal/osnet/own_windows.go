package osnet

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"sync"

	"github.com/tailscale/wf"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

// ownTraffic keeps this program's own connections out of the TUN. While there
// is no default route, tsnet does not bind its sockets to an interface on
// Windows (net/netns), so they follow the routes, into the TUN too. A tailnet's
// control server says where the relays are, and could make this device connect to
// a device in another network that way.
//
// The rules are in the Windows Filtering Platform, under the firewall. They
// belong to a session that Windows ends with this process, however that ends.
// They apply to every process of the same program file, by its path.
type ownTraffic struct {
	tun winipcfg.LUID
	app string // the program, as WFP calls it

	mu       sync.Mutex
	session  *wf.Session // nil after close
	sublayer wf.SublayerID
	permits  map[permit]wf.RuleID
}

// permit is a destination that this program may connect to through the TUN.
type permit struct {
	proto wf.IPProto
	addr  netip.AddrPort
}

// Weights of the rules. In a sublayer, the first one that applies decides.
const (
	weightBlock  = 0
	weightPermit = 1
)

// blockOwn adds the rule that keeps this program's connections out of the TUN.
func blockOwn(tun winipcfg.LUID) (_ *ownTraffic, err error) {
	program, err := os.Executable()
	if err != nil {
		return nil, err
	}
	o := &ownTraffic{tun: tun, permits: make(map[permit]wf.RuleID)}
	if o.app, err = wf.AppID(program); err != nil {
		return nil, fmt.Errorf("identify %s: %w", program, err)
	}
	o.session, err = wf.New(&wf.Options{Name: "Polynet", Description: "Keeps Polynet's own connections out of its network interface", Dynamic: true})
	if err != nil {
		return nil, fmt.Errorf("connect to the Windows Filtering Platform: %w", err)
	}
	defer func() {
		if err != nil {
			o.session.Close()
		}
	}()
	id, err := windows.GenerateGUID()
	if err != nil {
		return nil, err
	}
	// A block is final, whatever the other sublayers say, unless one that comes
	// before permits it for good. With the highest weight, none does.
	o.sublayer = wf.SublayerID(id)
	if err := o.session.AddSublayer(&wf.Sublayer{ID: o.sublayer, Name: "Polynet", Weight: 0xffff}); err != nil {
		return nil, fmt.Errorf("add a sublayer: %w", err)
	}
	if _, err := o.add("Polynet itself: stay out of the TUN", wf.ActionBlock, weightBlock); err != nil {
		return nil, err
	}
	return o, nil
}

// add adds a rule for this program's connections through the TUN that meet the
// conditions. Windows also applies it to those that are already there, when they
// send something.
func (o *ownTraffic) add(name string, action wf.Action, weight uint64, conditions ...*wf.Match) (wf.RuleID, error) {
	guid, err := windows.GenerateGUID()
	if err != nil {
		return wf.RuleID{}, err
	}
	id := wf.RuleID(guid)
	err = o.session.AddRule(&wf.Rule{
		ID: id, Name: name, Action: action, Weight: weight, Sublayer: o.sublayer,
		// Where a program connects, or sends its first datagram to an address.
		Layer: wf.LayerALEAuthConnectV4,
		Conditions: append([]*wf.Match{
			{Field: wf.FieldALEAppID, Op: wf.MatchTypeEqual, Value: o.app},
			{Field: wf.FieldIPNexthopInterface, Op: wf.MatchTypeEqual, Value: uint64(o.tun)},
		}, conditions...),
	})
	if err != nil {
		return wf.RuleID{}, fmt.Errorf("add the rule %q: %w", name, err)
	}
	return id, nil
}

// permit lets this program connect to exactly these addresses through the TUN.
func (o *ownTraffic) permit(want map[permit]bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.session == nil {
		return nil
	}
	var errs []error
	for p, id := range o.permits {
		if want[p] {
			continue
		}
		if err := o.session.DeleteRule(id); err != nil {
			errs = append(errs, fmt.Errorf("remove the rule for %v: %w", p.addr, err))
			continue
		}
		delete(o.permits, p)
	}
	for p := range want {
		if _, ok := o.permits[p]; ok {
			continue
		}
		id, err := o.add("Polynet itself: a configured EasyTier node", wf.ActionPermit, weightPermit,
			&wf.Match{Field: wf.FieldIPProtocol, Op: wf.MatchTypeEqual, Value: p.proto},
			&wf.Match{Field: wf.FieldIPRemoteAddress, Op: wf.MatchTypeEqual, Value: p.addr.Addr()},
			&wf.Match{Field: wf.FieldIPRemotePort, Op: wf.MatchTypeEqual, Value: p.addr.Port()})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		o.permits[p] = id
	}
	return errors.Join(errs...)
}

// close removes the rules. Call it when the TUN is closed. Safe to call twice.
func (o *ownTraffic) close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.session == nil {
		return nil
	}
	err := o.session.Close()
	o.session = nil
	return err
}

// PermitOwn lets this process itself connect to exactly these addresses through
// the TUN, over TCP and UDP. Its other connections stay out of the TUN. Safe for
// concurrent use, and after Close.
func (t *TUN) PermitOwn(tcp, udp []netip.AddrPort) error {
	if t.own == nil {
		return nil // nothing keeps them out
	}
	want := make(map[permit]bool)
	for proto, addrs := range map[wf.IPProto][]netip.AddrPort{wf.IPProtoTCP: tcp, wf.IPProtoUDP: udp} {
		for _, a := range addrs {
			if a.Addr().Is4() { // no others go to the TUN
				want[permit{proto, a}] = true
			}
		}
	}
	return t.own.permit(want)
}
