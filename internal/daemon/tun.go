package daemon

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/core"
	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/network/tailscale"
	"github.com/liangbai2333/polynet/internal/osnet"
)

// tunMTU is the smallest MTU of the networks, Tailscale's.
const tunMTU = 1280

// TUNOpener opens the local TUN for a configuration. It leaves nothing
// behind if it fails.
type TUNOpener func(cfg *config.Config, logger *slog.Logger) (core.TUN, error)

// OpenTUN is the real TUNOpener. It checks that fakeipRange is free, creates
// the TUN with the first address in it, and tells the tailnets about it. Call
// it as root and before any network starts, because the last part is not safe
// later.
func OpenTUN(cfg *config.Config, logger *slog.Logger) (_ core.TUN, err error) {
	release := holdDNS(logger) // before everything that takes time
	defer func() {
		if err != nil {
			release()
		}
	}()
	if err := osnet.CheckRange(cfg.FakeipPrefix(), logger); err != nil {
		return nil, fmt.Errorf("checking fakeipRange: %w", err)
	}
	t, err := osnet.Open(cfg.LocalAddr(), tunMTU, cfg.FakeipPrefix(), dns.ShortNames, logger)
	if err != nil {
		return nil, fmt.Errorf("opening the local TUN: %w", err)
	}
	tailscale.SetTUN(t)
	return t, nil
}

// openTUN opens the local TUN, or returns nil if packets are not forwarded.
func openTUN(opts Options, cfg *config.Config, logger *slog.Logger) (core.TUN, error) {
	if !opts.isRoot() {
		return nil, nil
	}
	if opts.OpenTUN == nil {
		logger.Warn("not forwarding packets: Options.OpenTUN is not set")
		return nil, nil
	}
	t, err := opts.OpenTUN(cfg, logger)
	if errors.Is(err, errors.ErrUnsupported) {
		logger.Warn("not forwarding packets: this system is not supported yet", "err", err)
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	logger.Info("forwarding packets", "interface", t.Interface(), "address", cfg.LocalAddr(), "fakeipRange", cfg.FakeipPrefix())
	return t, nil
}
