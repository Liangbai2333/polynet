package model

import (
	"context"
	"errors"
	"iter"
	"strings"
	"time"
)

// Daemon is what the app can ask the daemon to do. Package daemon talks to the
// real one; package fixtures has one that is not there.
//
// Everything that fails returns a *DaemonError. All methods block, so the
// interface calls them in goroutines (state.App.Do).
type Daemon interface {
	// WatchStatus gives the state now and after every change. It ends only by
	// failing, for example because the daemon was stopped, or with ctx; watch
	// again to go on.
	WatchStatus(ctx context.Context) iter.Seq2[Status, error]
	// WatchTraffic gives the traffic now and then every second. It costs the
	// daemon a little work, so watch it only while something shows it. It ends
	// like WatchStatus.
	WatchTraffic(ctx context.Context) iter.Seq2[Traffic, error]

	// Ping is how long a packet to the device and back takes. Not ok if it does
	// not answer within a few seconds.
	Ping(ctx context.Context, device DeviceKey) (latency time.Duration, ok bool, err error)
	// Resolve is where a name or an address leads from this computer. The first is
	// where it really leads; others have the same address in their network.
	Resolve(ctx context.Context, query string) ([]Destination, error)

	Add(ctx context.Context, network string, s Settings) error
	Remove(ctx context.Context, network string) error
	// Settings are without the secret. The host name is what this computer is
	// called in the network if the settings do not say.
	Settings(ctx context.Context, network string) (s Settings, defaultHostName string, err error)
	Update(ctx context.Context, network string, s Settings) error
	// Login starts a login. Its page then is in Network.LoginURL.
	Login(ctx context.Context, network string) error
	Logout(ctx context.Context, network string) error
	SetPaused(ctx context.Context, network string, paused bool) error
	SetInbound(ctx context.Context, network string, allowed bool) error
}

// Destination is where a name or an address leads.
type Destination struct {
	Network string
	// Device has the address, or is the one whose LAN it is in. Empty if there is
	// none.
	Device       string
	Address      string // in the network
	LocalAddress string // on this computer; empty if it cannot be reached
}

type ErrorKind int

const (
	// OtherError is anything unexpected, with a text in English for the details.
	OtherError ErrorKind = iota
	// Unreachable: nothing answers. The daemon is not installed or not running.
	Unreachable
	// NotAllowed: this account may not use the daemon.
	NotAllowed
	// Outdated: the daemon is too old for what the app asked.
	Outdated
	// Refused: the daemon refused, and says why in Problems.
	Refused
	// Misconfigured: the daemon runs but does nothing yet, because its
	// configuration file has the mistakes in Problems. It continues by itself once
	// they are gone.
	Misconfigured
)

type DaemonError struct {
	Kind     ErrorKind
	Problems []Problem
	Text     string
}

func (e *DaemonError) Error() string {
	switch e.Kind {
	case Unreachable:
		return "the daemon does not answer"
	case NotAllowed:
		return "this account may not use the daemon"
	case Outdated:
		return "the daemon is too old"
	case Refused:
		if len(e.Problems) > 0 {
			return e.Problems[0].String()
		}
	case Misconfigured:
		var lines []string
		for _, p := range e.Problems {
			lines = append(lines, p.String())
		}
		return strings.Join(lines, "\n")
	}
	return e.Text
}

// AsDaemonError is err as one, so that nothing is lost of one that is not.
func AsDaemonError(err error) *DaemonError {
	if e, ok := errors.AsType[*DaemonError](err); ok {
		return e
	}
	return &DaemonError{Text: err.Error()}
}
