package tailscale

import (
	"context"
	"time"

	"tailscale.com/derp"
	"tailscale.com/health"
	"tailscale.com/net/netcheck"
)

// reportMaxAge is how old tsnet's last network check can be to say something
// about the relays, and the least time between two that Polynet asks for.
const reportMaxAge = 30 * time.Second

// relayMaxSilence is how long nothing can come from a relay that works. It sends
// something every 60 to 65 seconds, and tsnet can note that 5 seconds late.
const relayMaxSilence = derp.KeepAlive + 15*time.Second

// cutOff finds out whether a tailnet that is connected has lost both its
// control server and its relays (ADR-038). tsnet itself stays in the state
// Running then. It belongs to refreshLoop.
type cutOff struct {
	gone  bool      // what update last returned
	lost  time.Time // when the control server was found to be gone, or the zero Time
	since time.Time // when both were, or the zero Time
	asked time.Time // for a check of the network
	last  time.Time // the last update
}

// connections is what tsnet says about its connections.
type connections struct {
	control bool // it hears from the control server

	// up means that some interface has an address. Without one, tsnet does not
	// check the network, and keeps the report from before.
	up     bool
	report *netcheck.Report // of the last check, nil before that
	heard  time.Time        // when something last came from a relay in report, or the zero Time
}

// relays returns whether there is a relay that works, by the last check.
//
// If none answers over UDP, tsnet asks them over HTTPS, and also pings the
// computers they run on. Only root may, so this does not happen in a test. Such
// a computer still answers when its relay is gone, and the report does not say
// which of the two worked. Then the relay must have said something itself.
func (c connections) relays(now time.Time) bool {
	r := c.report
	return len(r.RegionLatency) > 0 && (r.UDP || !r.ICMPv4 || now.Sub(c.heard) <= relayMaxSilence)
}

// lastHeard returns when something last came from one of the relays in r.
//
// The tracker's warnings do not help: while tsnet does not hear from the control
// server, it starts the one about the relay anew all the time, so that it never
// gets old enough to show (tailscale.com v1.106.7, updateBuiltinWarnablesLocked).
func lastHeard(h *health.Tracker, r *netcheck.Report) time.Time {
	var last time.Time
	if r != nil {
		for region := range r.RegionLatency {
			if t := h.GetDERPRegionReceivedTime(region); t.After(last) {
				last = t
			}
		}
	}
	return last
}

// update returns whether the tailnet is cut off, which it is once both have
// been gone for the time hold: after a change of Wi-Fi or a sleep, and whenever
// tsnet connects to the control server again, they are for a moment. ask means
// that tsnet has to check the network again.
func (c *cutOff) update(now time.Time, hold time.Duration, conns connections) (gone, ask bool) {
	if conns.control {
		*c = cutOff{asked: c.asked, last: now}
		return false, false
	}
	if c.lost.IsZero() || !c.gone && olderThan(3*hold, c.last, now) { // the device has slept
		c.lost, c.since = now, time.Time{}
	}
	c.last = now
	switch r := conns.report; {
	case !conns.up:
		if c.since.IsZero() {
			c.since = now
		}
	case r == nil || r.Now.Before(c.lost) || olderThan(reportMaxAge, r.Now, now):
		// While tsnet hears from the control server, it can have found no relays
		// long ago, or not have looked: it stops when nothing uses the tailnet.
		if !c.gone {
			c.since = time.Time{}
		}
		if ask = olderThan(reportMaxAge, c.asked, now); ask {
			c.asked = now
		}
	case conns.relays(now):
		c.since = time.Time{}
	case c.since.IsZero():
		c.since = r.Now
	}
	c.gone = !c.since.IsZero() && now.Sub(c.since) >= hold
	return c.gone, ask
}

// olderThan reports whether t was more than d before now. It goes by the wall
// clock, because the monotonic one stands still while the device sleeps. If t
// is in the future, someone has set the clock, and it counts as older.
func olderThan(d time.Duration, t, now time.Time) bool {
	age := now.Round(0).Sub(t.Round(0))
	return age > d || age < 0
}

// isCutOff is update with what tsnet says now. connected is whether the tailnet
// is.
func (n *Network) isCutOff(c *cutOff, connected bool) bool {
	if !connected {
		*c = cutOff{asked: c.asked}
		return false
	}
	sys := n.srv.Sys()
	conn, health := sys.MagicSock.Get(), sys.HealthTracker.Get()
	report := conn.GetLastNetcheckReport(context.Background())
	before := c.since
	gone, ask := c.update(time.Now(), n.pollInterval, connections{
		control: health.GetInPollNetMap(),
		up:      sys.NetMon.Get().InterfaceState().AnyInterfaceUp(),
		report:  report,
		heard:   lastHeard(health, report),
	})
	if ask {
		conn.ReSTUN("polynet-control-lost") // does not wait
	}
	if c.since != before && !gone && !c.since.IsZero() {
		time.AfterFunc(n.pollInterval-time.Since(c.since), n.poke) // the next poll can be just too early
	}
	return gone
}
