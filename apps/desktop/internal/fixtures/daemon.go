package fixtures

import (
	"context"
	"iter"
	"slices"
	"sync"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Daemon is one that is not there. It changes its state as a real one would, but
// at once.
type Daemon struct {
	mu      sync.Mutex
	status  model.Status
	changed chan struct{} // closed and replaced with every change
	// Err is what every call fails with, if it is set.
	Err error
	// Calls are the names of the methods that were called, except the watching.
	Calls []string
}

func NewDaemon(s model.Status) *Daemon { return &Daemon{status: s, changed: make(chan struct{})} }

// Change changes what the daemon says.
func (d *Daemon) Change(f func(*model.Status)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status.Networks = slices.Clone(d.status.Networks)
	f(&d.status)
	close(d.changed)
	d.changed = make(chan struct{})
}

func (d *Daemon) WatchStatus(ctx context.Context) iter.Seq2[model.Status, error] {
	return func(yield func(model.Status, error) bool) {
		for {
			d.mu.Lock()
			s, changed, err := d.status, d.changed, d.Err
			d.mu.Unlock()
			if err != nil {
				yield(model.Status{}, err)
				return
			}
			if !yield(s, nil) {
				return
			}
			select {
			case <-changed:
			case <-ctx.Done():
				yield(model.Status{}, ctx.Err())
				return
			}
		}
	}
}

func (d *Daemon) WatchTraffic(ctx context.Context) iter.Seq2[model.Traffic, error] {
	return func(yield func(model.Traffic, error) bool) {
		for second := uint64(0); ; second++ {
			d.mu.Lock()
			s := d.status
			d.mu.Unlock()
			if !yield(Traffic(s, second), nil) {
				return
			}
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				yield(model.Traffic{}, ctx.Err())
				return
			}
		}
	}
}

// call notes the call and, unless calls fail, changes the network.
func (d *Daemon) call(name, network string, f func(*model.Network)) error {
	d.mu.Lock()
	d.Calls = append(d.Calls, name)
	err := d.Err
	i := slices.IndexFunc(d.status.Networks, func(n model.Network) bool { return n.Name == network })
	d.mu.Unlock()
	if err != nil {
		return err
	}
	if network != "" && i < 0 {
		return &model.DaemonError{Kind: model.Refused, Problems: problems(network, problem.NetworkNotFound)}
	}
	if f != nil {
		d.Change(func(s *model.Status) { f(&s.Networks[i]) })
	}
	return nil
}

func (d *Daemon) Ping(context.Context, model.DeviceKey) (time.Duration, bool, error) {
	return 23 * time.Millisecond, true, d.call("Ping", "", nil)
}

func (d *Daemon) Resolve(_ context.Context, query string) ([]model.Destination, error) {
	if err := d.call("Resolve", "", nil); err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, n := range d.status.Networks {
		for _, dev := range n.Devices {
			if slices.Contains(dev.Addresses, query) || dev.Name+"."+n.Name == query || dev.ShortName && dev.Name == query {
				return []model.Destination{{Network: n.Name, Device: dev.ID, Address: dev.Addresses[0], LocalAddress: dev.LocalAddresses[0]}}, nil
			}
		}
	}
	return nil, nil
}

func (d *Daemon) Add(_ context.Context, network string, s model.Settings) error {
	if err := d.call("Add", "", nil); err != nil {
		return err
	}
	n := model.Network{Name: network, Kind: model.EasyTier, State: model.Connecting}
	if s.Tailscale != nil {
		n.Kind, n.State = model.Tailscale, model.NeedsLogin
	}
	d.Change(func(s *model.Status) { s.Networks = append(s.Networks, n) })
	return nil
}

func (d *Daemon) Remove(_ context.Context, network string) error {
	if err := d.call("Remove", network, nil); err != nil {
		return err
	}
	d.Change(func(s *model.Status) {
		s.Networks = slices.DeleteFunc(s.Networks, func(n model.Network) bool { return n.Name == network })
	})
	return nil
}

func (d *Daemon) Settings(_ context.Context, network string) (model.Settings, string, error) {
	kind := model.Tailscale
	if err := d.call("Settings", network, func(n *model.Network) { kind = n.Kind }); err != nil {
		return model.Settings{}, "", err
	}
	if kind == model.Tailscale {
		return model.Settings{Tailscale: &model.TailscaleSettings{AcceptRoutes: true}}, "my-pc", nil
	}
	return model.Settings{EasyTier: &model.EasyTierSettings{
		NetworkName: "my-" + network, Nodes: []string{"tcp://node.example.com:11010"}, Address: "10.144.144.5/24", AcceptRoutes: true,
	}}, "my-pc", nil
}

func (d *Daemon) Update(_ context.Context, network string, _ model.Settings) error {
	return d.call("Update", network, nil)
}

func (d *Daemon) Login(_ context.Context, network string) error {
	return d.call("Login", network, func(n *model.Network) { n.LoginURL = "https://login.example.com/a/1234567890" })
}

func (d *Daemon) Logout(_ context.Context, network string) error {
	return d.call("Logout", network, func(n *model.Network) { *n = NeedsLogin(*n) })
}

func (d *Daemon) SetPaused(_ context.Context, network string, paused bool) error {
	return d.call("SetPaused", network, func(n *model.Network) {
		if n.Paused = paused; paused {
			return
		}
		for _, was := range []model.Network{Home(), Corp(), Lab(), Friends(), Workshop()} {
			if was.Name == n.Name {
				*n = was
			}
		}
	})
}

func (d *Daemon) SetInbound(_ context.Context, network string, allowed bool) error {
	return d.call("SetInbound", network, func(n *model.Network) { n.Inbound = allowed })
}
