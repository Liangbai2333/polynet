package config

import (
	"fmt"
	"log/slog"
	"strings"
)

// redacted replaces a network secret in fmt and slog output.
const redacted = "<redacted>"

// The types below hide EasyTier.NetworkSecret from fmt (every verb,
// including %v, %+v and %#v) and from slog (every handler, including
// slog.JSONHandler, which would otherwise use encoding/json).
//
// encoding/json itself still sees the secret: it writes the configuration
// file. So slog.JSONHandler leaks the secret from a value that holds these
// types without being one, like a []Network; log the Config or each
// Network instead. slog.TextHandler and internal/logs format such values
// with fmt and are safe.

// redactedEasyTier is EasyTier without its methods, for formatting.
type redactedEasyTier EasyTier

// Format implements fmt.Formatter. It formats e with the secret replaced.
func (e EasyTier) Format(f fmt.State, verb rune) {
	r := redactedEasyTier(e)
	if r.NetworkSecret != "" {
		r.NetworkSecret = redacted
	}
	s := fmt.Sprintf(fmt.FormatString(f, verb), r)
	if verb == 'v' && f.Flag('#') {
		s = strings.Replace(s, "config.redactedEasyTier", "config.EasyTier", 1)
	}
	fmt.Fprint(f, s)
}

// LogValue implements slog.LogValuer. It logs e with the secret replaced.
func (e EasyTier) LogValue() slog.Value {
	secret := e.NetworkSecret
	if secret != "" {
		secret = redacted
	}
	return slog.GroupValue(
		slog.String("networkName", e.NetworkName),
		slog.String("networkSecret", secret),
		slog.Any("peers", e.Peers),
		slog.String("ipv4", e.IPv4),
		slog.String("hostname", e.Hostname),
		slog.Bool("acceptRoutes", e.AcceptsRoutes()),
		slog.Any("publicRoutes", e.PublicRoutes),
	)
}

// LogValue implements slog.LogValuer, so that Network logs its settings
// with the same names whichever kind it is.
func (t Tailscale) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("controlUrl", t.ControlURL),
		slog.String("hostname", t.Hostname),
		slog.Bool("acceptRoutes", t.AcceptsRoutes()),
	)
}

// LogValue implements slog.LogValuer. The EasyTier settings are logged
// without the secret.
func (n Network) LogValue() slog.Value {
	attrs := []slog.Attr{slog.String("name", n.Name), slog.Bool("inbound", n.Inbound)}
	if n.Tailscale != nil {
		attrs = append(attrs, slog.Any("tailscale", *n.Tailscale))
	}
	if n.EasyTier != nil {
		attrs = append(attrs, slog.Any("easytier", *n.EasyTier))
	}
	return slog.GroupValue(attrs...)
}

// LogValue implements slog.LogValuer. Networks are logged without their
// secrets, as a group per network keyed by its position.
func (c Config) LogValue() slog.Value {
	var attrs []slog.Attr
	if len(c.Operators) > 0 {
		attrs = append(attrs, slog.Any("operators", c.Operators))
	}
	if c.FakeipRange != "" {
		attrs = append(attrs, slog.String("fakeipRange", c.FakeipRange))
	}
	nets := make([]slog.Attr, len(c.Networks))
	for i, n := range c.Networks {
		nets[i] = slog.Any(fmt.Sprint(i), n)
	}
	return slog.GroupValue(append(attrs, slog.Attr{Key: "networks", Value: slog.GroupValue(nets...)})...)
}
