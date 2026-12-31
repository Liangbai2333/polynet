package daemon

import (
	"log/slog"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/osnet"
)

// holdDNS makes sure that nobody else answers DNS queries for the networks from now
// on, until the daemon does; see osnet.HoldDNS. If that does not work, the daemon
// starts without, and tries again to listen later. release gives the address up if
// there is no TUN after all.
func holdDNS(logger *slog.Logger) (release func()) {
	if err := osnet.HoldDNS(dns.ShortNames); err != nil {
		logger.Warn("cannot answer DNS queries yet", "err", err)
	}
	return osnet.ReleaseDNS
}

// cleanDNS removes what a daemon that was killed has left in the system's DNS
// settings. No daemon may use them.
func cleanDNS() error { return osnet.CleanDNS(dns.ShortNames) }
