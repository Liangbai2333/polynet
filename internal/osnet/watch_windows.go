package osnet

import (
	"context"
	"fmt"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

// readInterval is the least time between two looks at the system's settings.
// Windows reports each route of a large change.
const readInterval = 50 * time.Millisecond

// watchSystem watches everything but what t does itself.
func watchSystem(t *TUN) *watcher {
	return startWatcher(t.logger, asleep, source{"network", t.watchNetwork}, source{"DNS settings", t.watchDNS})
}

var queryUnbiasedInterruptTime = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryUnbiasedInterruptTime")

// asleep returns how long the machine has slept since it started. Both clocks
// began then, but the second one stops during sleep. Neither follows the time
// of day.
func asleep() (time.Duration, error) {
	total := windows.DurationSinceBoot()
	var awake uint64 // in units of 100 ns
	if ok, _, err := queryUnbiasedInterruptTime.Call(uintptr(unsafe.Pointer(&awake))); ok == 0 {
		return 0, fmt.Errorf("QueryUnbiasedInterruptTime: %w", err)
	}
	return total - time.Duration(awake)*100, nil
}

// watchNetwork is a source for the watcher. Windows tells it about changes to
// the routes, addresses and interfaces.
func (t *TUN) watchNetwork(ctx context.Context, started func(), changed func(what string)) error {
	events := make(chan struct{}, 1)
	routes, err := winipcfg.RegisterRouteChangeCallback(func(winipcfg.MibNotificationType, *winipcfg.MibIPforwardRow2) { notify(events) })
	if err != nil {
		return fmt.Errorf("watch the routes: %w", err)
	}
	defer routes.Unregister()
	addrs, err := winipcfg.RegisterUnicastAddressChangeCallback(func(winipcfg.MibNotificationType, *winipcfg.MibUnicastIPAddressRow) { notify(events) })
	if err != nil {
		return fmt.Errorf("watch the addresses: %w", err)
	}
	defer addrs.Unregister()
	ifaces, err := winipcfg.RegisterInterfaceChangeCallback(func(winipcfg.MibNotificationType, *winipcfg.MibIPInterfaceRow) { notify(events) })
	if err != nil {
		return fmt.Errorf("watch the interfaces: %w", err)
	}
	defer ifaces.Unregister()

	last, err := t.networkState()
	if err != nil {
		return err
	}
	started()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-events:
		}
		now, err := t.networkState()
		if err != nil {
			return err // the watcher starts again, and that counts as a change
		}
		if what := now.changedSince(last); what != "" {
			changed(what)
		}
		last = now
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(readInterval):
		}
	}
}

// networkState reads the state while no Sync is changing the routes.
func (t *TUN) networkState() (networkState, error) {
	t.gate.wait()
	var s networkState
	add := func(format string, args ...any) { s.others = append(s.others, fmt.Sprintf(format, args...)) }
	ifaces, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return s, fmt.Errorf("list the interfaces: %w", err)
	}
	for i := range ifaces {
		r := &ifaces[i]
		if r.InterfaceLUID != t.luid && r.OperStatus == winipcfg.IfOperStatusUp && r.InterfaceAndOperStatusFlags&winipcfg.IAOSFFilterInterface == 0 {
			add("interface %d up", r.InterfaceIndex)
		}
	}
	addrs, err := winipcfg.GetUnicastIPAddressTable(windows.AF_UNSPEC)
	if err != nil {
		return s, fmt.Errorf("list the addresses: %w", err)
	}
	for i := range addrs {
		r := &addrs[i]
		if r.InterfaceLUID == t.luid {
			continue
		}
		// It has a route at once, but programs can use it only when Windows
		// knows that no other device has it.
		usable := r.DadState == winipcfg.DadStatePreferred || r.DadState == winipcfg.DadStateDeprecated
		add("address %v/%d of interface %d, usable %t", r.Address.Addr(), r.OnLinkPrefixLength, r.InterfaceIndex, usable)
	}
	rows, err := readForwardRows()
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		if r.index != t.index && len(entries([]forwardRow{r})) != 0 {
			add("route %v via %v on interface %d", r.dst, r.nextHop, r.index)
		}
	}
	for _, family := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		defaults, err := readDefaults(family)
		if err != nil {
			return s, err
		}
		// The metrics count only for this.
		if i := bestDefault(defaults); i != 0 {
			add("physical interface %d for family %d", i, family)
		}
	}
	if left := t.left.Load(); left != nil {
		for _, dst := range missing(*left, entries(rows), t.index) {
			s.gone = append(s.gone, fmt.Sprintf("no more route %v to the TUN", dst))
		}
	}
	slices.Sort(s.others)
	slices.Sort(s.gone)
	return s, nil
}
