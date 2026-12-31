package router

import (
	"maps"
	"net/netip"
	"slices"
	"time"
)

// Memory is what Compute remembers from one call to the next. It is saved to
// disk, so that addresses stay the same after a restart, whichever network
// connects first (ADR-028). It is never modified after Compute returned it.
type Memory struct {
	// Fakeips is the range that the mappings are in. If it changes, they are
	// all forgotten.
	Fakeips netip.Prefix `json:"fakeipRange"`

	// Claims are the addresses that each network had, by its name.
	Claims map[string][]Claim `json:"claims,omitempty"`

	// Mappings are the fake IPs given out.
	Mappings []Mapping `json:"mappings,omitempty"`
}

// Claim is a peer's address or a subnet that peers advertise.
type Claim struct {
	Prefix netip.Prefix `json:"prefix"`

	// MissingSince is when the network was first connected without it, and
	// zero while it has it.
	MissingSince time.Time `json:"missingSince,omitzero"`
}

// Mapping is a range of a network with a block of the fake IP range.
type Mapping struct {
	Network string       `json:"network"`
	Remote  netip.Prefix `json:"remote"`
	Local   netip.Prefix `json:"local"`

	// UnusedSince is when the range last needed the block, and zero while it
	// does.
	UnusedSince time.Time `json:"unusedSince,omitzero"`
}

// Forget returns a copy without network's claims or fake IPs, for logout.
func (m *Memory) Forget(network string) *Memory {
	if m == nil {
		return nil
	}
	out := &Memory{Fakeips: m.Fakeips, Claims: make(map[string][]Claim)}
	for name, claims := range m.Claims {
		if name != network {
			out.Claims[name] = slices.Clone(claims)
		}
	}
	for _, a := range m.Mappings {
		if a.Network != network {
			out.Mappings = append(out.Mappings, a)
		}
	}
	return out
}

func (m *Memory) equal(other *Memory) bool {
	return m.Fakeips == other.Fakeips && slices.Equal(m.Mappings, other.Mappings) &&
		maps.EqualFunc(m.Claims, other.Claims, slices.Equal[[]Claim])
}

// remember keeps nested claims separately: the withdrawal of a subnet
// must not start the clock for a peer that is still present inside it.
func remember(old []Claim, current []netip.Prefix, self []netip.Addr, fakeips netip.Prefix, connected bool, now time.Time) []Claim {
	since := make(map[netip.Prefix]time.Time, max(len(old), len(current)))
	for _, p := range current {
		since[p] = time.Time{}
	}
	var parts []netip.Prefix
	for _, c := range old {
		p := c.Prefix
		if _, present := since[p]; present || !validClaim(p, fakeips) {
			continue
		}
		// A disconnect does not reset the clock. Wait for the network's
		// own address before confirming a withdrawal after a restart.
		t := c.MissingSince
		switch {
		case t.After(now) || (connected && t.IsZero()):
			t = now
		case connected && len(self) != 0 && now.Sub(t) >= 7*24*time.Hour:
			continue
		}
		parts = appendExceptSelf(parts[:0], p, self)
		for _, part := range parts {
			if _, ok := since[part]; !ok {
				since[part] = t
			}
		}
	}
	out := make([]Claim, 0, len(since))
	for p, t := range since {
		out = append(out, Claim{Prefix: p, MissingSince: t})
	}
	slices.SortFunc(out, func(a, b Claim) int { return a.Prefix.Compare(b.Prefix) })
	return out
}
