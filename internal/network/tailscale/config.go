package tailscale

import (
	"log/slog"
	"net/netip"

	"github.com/liangbai2333/polynet/internal/network"
)

// Config is one tailnet's settings. Defaults are filled in by the caller.
type Config struct {
	// Name is the network's name from the configuration. Required.
	Name string

	// ControlURL is the control server's base URL, http or https. Empty
	// means Tailscale's.
	ControlURL string

	// Hostname is the name this device asks the control server for. Required.
	Hostname string

	// AcceptRoutes makes the subnets that peers advertise reachable. Without
	// it, Status shows no Routes.
	AcceptRoutes bool
}

// Options is the environment the network runs in.
type Options struct {
	// StateDir holds this network's tsnet state, such as its node key. Each
	// network needs its own. It is created with mode 0700 if missing.
	// Required; must be absolute.
	StateDir string

	// Receive gets the packets that come in from the tailnet, on tsnet's
	// goroutines. Until it returns, the sending peer's next packets wait.
	// It may call Send. It must not call Close, Login or Logout, nor wait
	// for one that is running: they may wait for it to return. Nil drops
	// the packets.
	Receive network.Receiver

	// RoutedToTUN reports whether what this machine sends to addr goes into
	// Polynet's own TUN, and so to one of its networks. QueryDNS does not
	// ask a DNS server there unless it is in this tailnet, and no connection to
	// the control server goes there. It is called by several goroutines at once
	// and must not block. Nil means that nothing goes there.
	RoutedToTUN func(addr netip.Addr) bool

	// FakeIPs is the range that Polynet takes its own fake IPs from. An address
	// in it is never taken for one that a proxy made up for the control server.
	FakeIPs netip.Prefix

	// Logger receives tsnet's logs: its verbose backend logs at debug level
	// and its messages for users at info level. Nil discards them.
	Logger *slog.Logger

	// UploadLogs lets tsnet upload its logs to Tailscale (log.tailscale.com).
	// Off by default. Turning it off is process-wide and permanent: once any
	// network starts with UploadLogs false, no network in the process
	// uploads logs.
	UploadLogs bool
}
