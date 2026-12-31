package core

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/nat"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/tailscale"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// entry is one network from the configuration. It does not change once other
// goroutines can see it, but a new one can take its network over.
type entry struct {
	cfg config.Network

	// net is nil if the network is paused or could not be created.
	net network.Network

	// fixed is the status if it does not come from net: the network is paused,
	// could not be created or did not start.
	fixed *network.Status

	link    *link         // of net
	servers *connectCheck // of net, nil without one

	// login is the control server that the login in the network's state
	// directory is for, as config.Tailscale.ControlServer returns it. It is nil
	// if there was no tailnet of this name since the daemon started. See
	// takeState.
	login *string

	// port connects net to the forwarder. A network that restarts gets a new
	// one, so that nothing meant for the old network reaches the new one. It
	// is nil if no packets are forwarded, and has no Sender if net is nil.
	port *router.Port

	stopWatch chan struct{} // closed to stop the watch goroutine
	watchDone chan struct{} // closed when the watch goroutine returns

	traffic *traffic // of the network, whichever entry it had at the time
}

func (e *entry) status() network.Status {
	if e.fixed != nil {
		return *e.fixed
	}
	return e.net.Status()
}

// apply makes the running networks match cfg: networks no longer in cfg
// stop, new ones start, and those whose settings changed restart. Networks
// whose settings did not change keep running, even if they moved, and so do
// those that only let connections in now, or no longer do. A network that is
// paused stops, and starts when it no longer is. Called with c.ops held.
//
// A tailnet with another control server is another tailnet, and starts without
// anything that the old one left (ADR-038).
//
// Networks start in cfg's order. A network that fails to start stays in
// Status with its problems; apply itself does not fail.
func (c *Core) apply(ctx context.Context, cfg *config.Config) {
	// Starting a network must not end with the request that caused it: the
	// file has changed already.
	ctx = context.WithoutCancel(ctx)

	c.mu.Lock()
	old := c.nets
	c.mu.Unlock()

	// Keep connections out before anything else: the networks below can take
	// seconds to stop and start. Leave alone the networks that keep them out
	// already, because setInbound waits for one that is writing to the TUN.
	for _, e := range old {
		n := findNetwork(cfg, e.cfg.Name)
		if !e.cfg.Inbound || n != nil && n.Inbound && !n.Paused {
			continue
		}
		e.setInbound(false)
		if n != nil && !n.Inbound {
			c.log.Info("switched inbound connections", "network", n.Name, "inbound", false)
		}
	}

	keep := make(map[string]*entry)
	var stop []*entry
	for _, e := range old {
		if n := findNetwork(cfg, e.cfg.Name); n != nil && sameButInbound(*n, e.cfg) && !e.foreignLogin() {
			keep[e.cfg.Name] = e
		} else {
			stop = append(stop, e)
		}
	}
	c.leaveTailnets(ctx, stop, cfg)
	c.stop(stop)

	nets := make([]*entry, 0, len(cfg.Networks))
	for _, n := range cfg.Networks {
		e := keep[n.Name]
		switch {
		case e == nil:
			e = c.start(ctx, n, c.find(n.Name))
		case e.cfg.Inbound != n.Inbound:
			// A copy, because Status may be reading e.
			switched := *e
			switched.cfg = n
			e = &switched
		}
		nets = append(nets, e)
	}

	// Let connections in last, so that they do not come in seconds before
	// Status says that they can. A network that has just started has its
	// setting already.
	for i, n := range cfg.Networks {
		was := c.find(n.Name)
		if was == nil || was.cfg.Inbound || !n.Inbound {
			continue
		}
		if was == keep[n.Name] {
			nets[i].setInbound(true)
		}
		c.log.Info("switched inbound connections", "network", n.Name, "inbound", true)
	}
	c.publish(nets, cfg)
}

// setInbound lets new connections from the network's peers in, or keeps them
// out from when it returns.
func (e *entry) setInbound(open bool) {
	if e.port != nil {
		e.port.SetInbound(open)
	}
}

// sameButInbound reports whether a and b have the same settings apart from
// Inbound.
func sameButInbound(a, b config.Network) bool {
	a.Inbound = b.Inbound
	return a.Equal(b)
}

// publish makes nets and cfg the running ones and tells subscribers.
func (c *Core) publish(nets []*entry, cfg *config.Config) {
	c.mu.Lock()
	if c.fwd != nil {
		// Even if a network with the same name is back before the forwarder
		// looks again. One of the other kind is another network, and so is a
		// tailnet with another control server. trafficOf goes by the same.
		for _, e := range c.nets {
			if n := findNetwork(cfg, e.cfg.Name); n == nil || kindOf(*n) != kindOf(e.cfg) || changesServer(e.cfg, *n) {
				c.forget = append(c.forget, e.cfg.Name)
			}
		}
		// A network that is paused gives up what it had. This includes what
		// the file still has when the daemon starts.
		for _, n := range cfg.Networks {
			paused := func(e *entry) bool { return e.cfg.Name == n.Name && e.cfg.Paused }
			if n.Paused && !slices.ContainsFunc(c.nets, paused) {
				c.forget = append(c.forget, n.Name)
			}
		}
	}
	c.nets = nets
	c.cfg = cfg
	c.restartRequired = c.fwd != nil && cfg.FakeipPrefix() != c.fwd.fakeips
	c.mu.Unlock()
	c.changed()
}

// start creates and starts the network n, unless it is paused. was is what had
// its name until now, or nil.
func (c *Core) start(ctx context.Context, n config.Network, was *entry) *entry {
	e := &entry{cfg: n, link: new(link), traffic: trafficOf(n, was)}
	log := c.log.With("network", n.Name)
	if c.fwd != nil {
		e.port = &router.Port{Name: n.Name, Filter: inboundFilter(n)}
		e.setInbound(n.Inbound)
	}
	stateErr := c.takeState(e, was)
	if n.Paused {
		// Without an address or a prefix, all it keeps from the other networks
		// is its name and the servers that it needs.
		log.Info("not starting the network, because it is paused")
		e.fixed = &network.Status{State: network.Stopped}
		return e
	}
	if stateErr != nil {
		e.fixed = startFailed(n, stateErr) // until the next apply, which tries again
		return e
	}
	nw, err := c.newNetwork(n, e.port)
	if err != nil {
		// The error comes from checking the settings and holds no secrets.
		log.Error("cannot create network", "err", err)
		e.fixed = startFailed(n, err)
		return e
	}
	e.net = nw
	if e.port != nil {
		e.port.Sender = nw
	}
	e.servers = c.newConnectCheck(n, nw)
	e.stopWatch = make(chan struct{})
	e.watchDone = make(chan struct{})
	go c.watch(e)
	c.mu.Lock()
	c.running = append(c.running, nw)
	c.mu.Unlock()
	log.Info("starting network", "kind", kindOf(n), "inbound", n.Inbound)
	if err := nw.Start(ctx); err != nil {
		log.Error("network did not start", "err", err)
		var pe *problem.Error
		if !errors.As(err, &pe) {
			// A *problem.Error is in the network's status already.
			e.fixed = startFailed(n, err)
		}
	}
	return e
}

// stop closes the networks of entries, all at once, and waits.
func (c *Core) stop(entries []*entry) {
	var wg sync.WaitGroup
	for _, e := range entries {
		if e.net == nil {
			continue
		}
		wg.Go(func() {
			close(e.stopWatch)
			<-e.watchDone
			e.servers.stop()
			if err := e.net.Close(); err != nil {
				c.log.Error("closing network failed", "network", e.cfg.Name, "err", err)
			}
			c.mu.Lock()
			c.running = slices.DeleteFunc(c.running, func(n network.Network) bool { return n == e.net })
			c.mu.Unlock()
			c.log.Info("stopped network", "network", e.cfg.Name)
		})
	}
	wg.Wait()
	if len(entries) > 0 {
		c.changed()
	}
}

// watch passes e's status changes on until stopWatch.
func (c *Core) watch(e *entry) {
	defer close(e.watchDone)
	for {
		select {
		case <-e.net.Changed():
			// The forwarder looks later, and could miss that the network was
			// connected in between.
			e.link.look(e.net.Status)
			e.servers.update()
			c.changed()
		case <-e.stopWatch:
			return
		}
	}
}

// inboundFilter returns what decides which packets from the peers in n's
// network reach this device. Without a filter, none do, so that a new kind of
// network starts with that.
func inboundFilter(n config.Network) router.Filter {
	if n.Tailscale != nil || n.EasyTier != nil {
		return nat.NewFilter()
	}
	return nil
}

// createNetwork creates the network for n with the real implementations and
// connects it to port, which is nil if no packets are forwarded.
func (c *Core) createNetwork(n config.Network, port *router.Port) (network.Network, error) {
	env := c.env(port)
	switch {
	case n.Tailscale != nil:
		nw, err := tailscale.New(tailscaleSettings(n, env))
		if err != nil {
			return nil, err
		}
		return nw, nil
	case n.EasyTier != nil:
		nw, err := easytier.New(easyTierSettings(n, env))
		if err != nil {
			return nil, err
		}
		return nw, nil
	}
	return nil, errors.New("core: network has no kind") // validation prevents it
}

// env returns what translation adds to the configuration of the network that
// port is for.
func (c *Core) env(port *router.Port) env {
	machine, err := c.opts.DeviceName()
	if err != nil {
		c.log.Warn("cannot read this device's name", "err", err)
	}
	e := env{
		paths:   c.opts.Paths,
		host:    c.host,
		logger:  c.log,
		machine: machine,
		noSTUN:  c.opts.NoSTUN,
		fakeips: c.opts.FakeipRange,
	}
	if port != nil {
		e.receive = c.fwd.engine.Receiver(port)
		e.routedToTUN = c.fwd.routedToTUN
		e.owns = func(a netip.Addr) bool { return c.fwd.owns(port, a) }
	}
	return e
}

// find returns the running entry called name, or nil.
func (c *Core) find(name string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.nets {
		if e.cfg.Name == name {
			return e
		}
	}
	return nil
}

func findNetwork(cfg *config.Config, name string) *config.Network {
	for i := range cfg.Networks {
		if cfg.Networks[i].Name == name {
			return &cfg.Networks[i]
		}
	}
	return nil
}

func kindOf(n config.Network) network.Kind {
	switch {
	case n.Tailscale != nil:
		return network.KindTailscale
	case n.EasyTier != nil:
		return network.KindEasyTier
	}
	return 0
}

// startFailed is the status of the network n if it could not be created or
// started. An EasyTier network keeps its prefix all the same: packets for its
// devices must not leave through the default route, and later networks must
// not get the addresses (ADR-030).
func startFailed(n config.Network, err error) *network.Status {
	return &network.Status{
		State: network.Failed,
		Problems: []problem.Problem{{
			Code: problem.NetworkStartFailed,
			Params: map[string]string{
				problem.ParamNetwork: n.Name,
				problem.ParamDetail:  err.Error(),
			},
		}},
		Prefix: easyTierIPv4(n).Masked(),
	}
}
