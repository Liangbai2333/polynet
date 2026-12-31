package service

import (
	"errors"

	"github.com/liangbai2333/polynet/internal/osnet"
	"github.com/liangbai2333/polynet/internal/winfirewall"
)

// firewallRule is the name of the rule for the program.
const firewallRule = "Polynet"

// firewall is what a manager does with Windows's firewall. Tests have their own.
type firewall interface {
	// allow lets other devices connect to program.
	allow(program string) error

	// remove removes the rules for program.
	remove(program string) error

	// closeInbound removes the rule that a daemon adds while a network may
	// connect to this computer.
	closeInbound() error
}

type systemFirewall struct{}

func (systemFirewall) allow(program string) error {
	return errors.Join(
		// Windows adds rules that block a program when the user does not allow it
		// to listen, and those would win.
		winfirewall.Unblock(program),
		winfirewall.Add(winfirewall.Rule{
			Name: firewallRule,
			Description: "Lets the other devices in your networks connect to Polynet directly, which is faster than through a relay. " +
				"What they can reach on this computer is up to the settings of each network.",
			Program: program,
		}),
	)
}

func (systemFirewall) remove(program string) error {
	return errors.Join(winfirewall.Unblock(program), winfirewall.Remove(firewallRule))
}

func (systemFirewall) closeInbound() error { return new(osnet.TUN).SetInbound(false) }
