package core

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// logoutTimeout bounds the logout before a tailnet is removed or gets another
// control server. Tests shorten it.
var logoutTimeout = 5 * time.Second

// AddNetwork appends n to the configuration file, then applies the whole
// new file. Problems: network_exists, invalid_config.
func (c *Core) AddNetwork(ctx context.Context, n config.Network) error {
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return errClosed
	}
	cfg, err := config.AddNetwork(c.opts.Paths.Config, n)
	if err != nil {
		return fileError("adding the network to the configuration file", err)
	}
	c.log.Info("added network to the configuration file", "network", n.Name)
	c.apply(ctx, cfg)
	return nil
}

// RemoveNetwork removes the network from the configuration file, applies
// the whole new file and deletes the network's state directory, so that a
// network added later with the same name starts afresh. A tailnet is
// logged out first, so that the device leaves the tailnet rather than
// staying in it offline; that may take up to logoutTimeout and may fail. A
// paused one does not run, so nothing logs it out. Problems:
// network_not_found.
func (c *Core) RemoveNetwork(ctx context.Context, name string) error {
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return errClosed
	}
	cfg, err := config.RemoveNetwork(c.opts.Paths.Config, name)
	if err != nil {
		return fileError("removing the network from the configuration file", err)
	}
	c.log.Info("removed network from the configuration file", "network", name)
	if e := c.find(name); e != nil {
		c.logout(ctx, e, "before removing the network")
	}
	c.apply(ctx, cfg)
	// config accepted name as the name of a network, so it is one path
	// element inside the state directory.
	dir := c.opts.Paths.NetworkState(name)
	if err := os.RemoveAll(dir); err != nil {
		c.log.Error("cannot delete the state of a removed network", "network", name, "err", err)
		return fmt.Errorf("core: deleting the state of network %s: %w", name, err)
	}
	return nil
}

// logout logs e out if it is a tailnet that runs, giving up after
// logoutTimeout. before is for the log: what comes next in any case.
func (c *Core) logout(ctx context.Context, e *entry, before string) {
	a, ok := e.net.(network.Authenticator)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), logoutTimeout)
	defer cancel()
	if err := a.Logout(ctx); err != nil {
		c.log.Warn("logging out "+before+" failed; going on without it", "network", e.cfg.Name, "err", err)
		return
	}
	c.log.Info("logged out "+before, "network", e.cfg.Name)
}

// SetInbound sets whether the named network's devices may connect to this
// one, in the configuration file, then applies the whole new file. When it
// returns, new connections are let in or kept out; those that are open stay
// open. Problems: network_not_found, invalid_config.
func (c *Core) SetInbound(ctx context.Context, name string, inbound bool) error {
	return c.setSwitch(ctx, name, inbound, config.SetInbound)
}

// SetPaused sets whether the named network is paused, in the configuration
// file, then applies the whole new file. A paused network does not run and
// leaves its addresses and DNS domains to the others, as if it were not in the
// file. But it keeps its place in Status, its name and its state directory, so
// it needs no new login when it is resumed. Problems: network_not_found,
// invalid_config.
func (c *Core) SetPaused(ctx context.Context, name string, paused bool) error {
	return c.setSwitch(ctx, name, paused, config.SetPaused)
}

// setSwitch changes the configuration file with set and applies it.
func (c *Core) setSwitch(ctx context.Context, name string, on bool, set func(path, name string, on bool) (*config.Config, error)) error {
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return errClosed
	}
	cfg, err := set(c.opts.Paths.Config, name, on)
	if err != nil {
		return fileError("changing the network in the configuration file", err)
	}
	c.apply(ctx, cfg)
	return nil
}

// Reload reads the configuration file and applies it. If the file is
// invalid, nothing changes. Problems: invalid_config.
func (c *Core) Reload(ctx context.Context) error {
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return errClosed
	}
	cfg, err := config.Load(c.opts.Paths.Config)
	if err != nil {
		var pe *problem.Error
		if errors.As(err, &pe) {
			// Problems name settings and never hold their values.
			c.log.Warn("reload refused: the configuration file is invalid", "problems", pe.Error())
		}
		return fileError("reading the configuration file", err)
	}
	c.log.Info("reloading the configuration file")
	c.apply(ctx, cfg)
	return nil
}

// Login starts a login on the named network; see network.Authenticator.
// Problems: network_not_found, login_not_supported, network_paused, and
// network_start_failed if the network could not be created.
func (c *Core) Login(ctx context.Context, name, authKey string) error {
	e, a, err := c.authenticator(name)
	if err != nil {
		return err
	}
	undo := e.servers.beginLogin()
	if err := a.Login(ctx, authKey); err != nil {
		undo()
		return err
	}
	e.servers.update()
	return nil
}

// Logout logs the named network out, and forgets the addresses that its peers
// had, its DNS domains and its traffic. Problems: network_not_found,
// login_not_supported, network_paused, and network_start_failed if the network
// could not be created.
func (c *Core) Logout(ctx context.Context, name string) error {
	e, a, err := c.authenticator(name)
	if err != nil {
		return err
	}
	e.servers.endLogin()
	if err := a.Logout(ctx); err != nil {
		return err
	}
	c.forgetNetwork(name)
	c.resetTraffic(name)
	return nil
}

func (c *Core) authenticator(name string) (*entry, network.Authenticator, error) {
	e := c.find(name)
	params := map[string]string{problem.ParamNetwork: name}
	if e == nil {
		return nil, nil, problem.New(problem.NetworkNotFound, params)
	}
	if e.net == nil && kindOf(e.cfg) == network.KindTailscale {
		if e.cfg.Paused {
			return nil, nil, problem.New(problem.NetworkPaused, params)
		}
		return nil, nil, &problem.Error{Problems: e.fixed.Problems}
	}
	a, ok := e.net.(network.Authenticator)
	if !ok {
		return nil, nil, problem.New(problem.LoginNotSupported, params)
	}
	return e, a, nil
}

// fileError returns err from reading or changing the configuration file
// for the API. A *problem.Error is returned as it is. File system errors
// name a path and the system's reason, and are wrapped. Any other error
// may come from parsing or patching the file and quote it, secrets
// included, and the API logs the errors of some calls; so only its type is
// kept.
func fileError(doing string, err error) error {
	var pe *problem.Error
	if errors.As(err, &pe) {
		return pe
	}
	switch err.(type) {
	case *fs.PathError, *os.LinkError, *os.SyscallError:
		return fmt.Errorf("core: %s: %w", doing, err)
	}
	return fmt.Errorf("core: %s: unexpected %T", doing, err)
}
