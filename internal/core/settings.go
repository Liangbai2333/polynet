package core

import (
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/problem"
)

// NetworkConfig returns the named network's settings; see ipc.Backend. It reads
// the file, which can differ from what is running, and waits for no other
// operation.
func (c *Core) NetworkConfig(name string) (n config.Network, defaultHostname string, err error) {
	cfg, err := config.Load(c.opts.Paths.Config)
	if err != nil {
		return config.Network{}, "", fileError("reading the configuration file", err)
	}
	found := findNetwork(cfg, name)
	if found == nil {
		return config.Network{}, "", problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
	}
	if found.EasyTier != nil {
		found.EasyTier.NetworkSecret = "" // cfg is only ours
	}
	return *found, hostnameFor(*found, c.env(nil).machine), nil
}

// UpdateNetwork replaces the settings of the network called n.Name in the
// configuration file, then applies the whole new file; see ipc.Backend. The
// network restarts if its settings are different now. With another control
// server, it is another tailnet and needs a new login. Problems:
// network_not_found, invalid_config.
func (c *Core) UpdateNetwork(ctx context.Context, n config.Network) error {
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return errClosed
	}
	cfg, err := config.UpdateNetwork(c.opts.Paths.Config, n)
	if err != nil {
		return fileError("changing the network in the configuration file", err)
	}
	c.log.Info("set the network's settings in the configuration file", "network", n.Name)
	c.apply(ctx, cfg)
	return nil
}

// changesServer reports whether a network with the settings old becomes another
// tailnet with the settings now, because its control server is another one
// (ADR-038).
func changesServer(old, now config.Network) bool {
	return old.Tailscale != nil && now.Tailscale != nil && old.Tailscale.ControlServer() != now.Tailscale.ControlServer()
}

// leaveTailnets logs those of entries out, all at once, that cfg gives another
// control server, so that the device leaves the tailnet rather than staying in
// it offline. As when a network is removed, that may take up to logoutTimeout
// and may fail, and a paused network does not run, so nothing logs it out.
func (c *Core) leaveTailnets(ctx context.Context, entries []*entry, cfg *config.Config) {
	var wg sync.WaitGroup
	for _, e := range entries {
		if n := findNetwork(cfg, e.cfg.Name); n != nil && changesServer(e.cfg, *n) {
			wg.Go(func() { c.logout(ctx, e, "before changing the control server") })
		}
	}
	wg.Wait()
}

// takeState sets e.login and lets e's network have the state directory of the
// network that was called the same until now, was, which is nil if there was
// none. A login for another control server must not reach e's: the directory is
// deleted then. If that fails, the network must not start. was does not run any
// more.
func (c *Core) takeState(e, was *entry) error {
	if e.cfg.Tailscale != nil {
		e.login = new(e.cfg.Tailscale.ControlServer())
	}
	switch {
	case was == nil || was.login == nil:
		return nil
	case e.login == nil: // an EasyTier network, which does not touch it
		e.login = was.login
		return nil
	case *e.login == *was.login:
		return nil
	}
	// config accepted the name as that of a network, so it is one path element
	// inside the state directory.
	if err := os.RemoveAll(c.opts.Paths.NetworkState(e.cfg.Name)); err != nil {
		e.login = was.login
		c.log.Error("cannot delete the login for a network's old control server", "network", e.cfg.Name, "err", err)
		return fmt.Errorf("deleting the login for the old control server: %w", err)
	}
	c.log.Info("the network has another control server now; deleted the login for the old one", "network", e.cfg.Name)
	return nil
}

// foreignLogin reports whether e's state directory still has the login for
// another control server than e's, because it could not be deleted.
func (e *entry) foreignLogin() bool {
	return e.cfg.Tailscale != nil && e.login != nil && *e.login != e.cfg.Tailscale.ControlServer()
}
