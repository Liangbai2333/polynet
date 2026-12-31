package winfirewall

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

// Rule lets connections in, over every protocol and in every kind of network:
// public, private and domain. It has to say to what: a rule without Program and
// LocalAddr is refused.
//
// A rule that blocks a program wins over one that allows it.
type Rule struct {
	Name        string // identifies the rule; the user sees it in the firewall's settings
	Description string
	Program     string     // full path of the only program it is for, "" for all
	LocalAddr   netip.Addr // the only address of this computer that it is for, the zero Addr for all
}

// Values of the firewall's COM interface (netfw.h).
const (
	policyClass = "{E2B3C97F-6AE1-41AC-817A-F6F92166D7DD}" // NetFwPolicy2
	ruleClass   = "{2C5BC43E-3369-4C33-AB0C-BE9469677AF4}" // NetFwRule

	directionIn = 1
	actionBlock = 0
	actionAllow = 1
	anyProtocol = 256
	allProfiles = 0x7fffffff
)

// Add adds the rule, in place of all others with its name. The caller needs
// administrator rights.
func Add(r Rule) error {
	if r.Name == "" || r.Program == "" && !r.LocalAddr.IsValid() {
		return fmt.Errorf("incomplete firewall rule %+v", r)
	}
	return withRules(func(rules *ole.IDispatch) error {
		if err := remove(rules, r.Name); err != nil {
			return err
		}
		rule, err := create(ruleClass)
		if err != nil {
			return fmt.Errorf("create a firewall rule: %w", err)
		}
		defer rule.Release()
		type property struct {
			name  string
			value any
		}
		// The protocol comes first: the firewall checks the others against it.
		set := []property{
			{"Name", r.Name}, {"Description", r.Description}, {"Protocol", anyProtocol},
			{"Direction", directionIn}, {"Action", actionAllow}, {"Profiles", allProfiles},
		}
		if r.Program != "" {
			set = append(set, property{"ApplicationName", r.Program})
		}
		if r.LocalAddr.IsValid() {
			set = append(set, property{"LocalAddresses", r.LocalAddr.String()})
		}
		for _, p := range append(set, property{"Enabled", true}) {
			v, err := oleutil.PutProperty(rule, p.name, p.value)
			if err != nil {
				return fmt.Errorf("set %s of the firewall rule %q: %w", p.name, r.Name, err)
			}
			v.Clear()
		}
		v, err := oleutil.CallMethod(rules, "Add", rule)
		if err != nil {
			return fmt.Errorf("add the firewall rule %q: %w", r.Name, err)
		}
		return v.Clear()
	})
}

// Remove removes all rules with this name. It is not an error if there are none.
// The caller needs administrator rights.
func Remove(name string) error {
	return withRules(func(rules *ole.IDispatch) error { return remove(rules, name) })
}

func remove(rules *ole.IDispatch, name string) error {
	for range 100 { // each call removes one
		found, err := exists(rules, name)
		if err != nil || !found {
			return err
		}
		v, err := oleutil.CallMethod(rules, "Remove", name)
		if err != nil {
			return fmt.Errorf("remove the firewall rule %q: %w", name, err)
		}
		v.Clear()
	}
	return fmt.Errorf("the firewall rule %q does not go away", name)
}

func exists(rules *ole.IDispatch, name string) (bool, error) {
	v, err := oleutil.CallMethod(rules, "Item", name)
	if hresult(err) == hresultOf(windows.ERROR_FILE_NOT_FOUND) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look for the firewall rule %q: %w", name, err)
	}
	return true, v.Clear()
}

// withRules calls f with the firewall's list of rules (INetFwRules).
func withRules(f func(rules *ole.IDispatch) error) error {
	runtime.LockOSThread() // COM is set up for each thread
	defer runtime.UnlockOSThread()
	err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	switch hresult(err) {
	case 0, uint32(windows.S_FALSE): // the latter if it was set up already
		defer ole.CoUninitialize()
	case uint32(windows.RPC_E_CHANGED_MODE): // also set up, in another way that will do
	default:
		return fmt.Errorf("set up COM: %w", err)
	}
	policy, err := create(policyClass)
	if err != nil {
		return fmt.Errorf("connect to the firewall: %w", err)
	}
	defer policy.Release()
	v, err := oleutil.GetProperty(policy, "Rules")
	if err != nil {
		return fmt.Errorf("list the firewall's rules: %w", err)
	}
	defer v.Clear()
	return f(v.ToIDispatch())
}

func create(class string) (*ole.IDispatch, error) {
	unknown, err := oleutil.CreateObject(class)
	if err != nil {
		return nil, err
	}
	defer unknown.Release()
	return unknown.QueryInterface(ole.IID_IDispatch)
}

// hresult returns the code of an error from COM, 0 if err is nil. A method's own
// code is in what it says about the exception.
func hresult(err error) uint32 {
	e, ok := errors.AsType[*ole.OleError](err)
	if !ok {
		if err == nil {
			return 0
		}
		return uint32(windows.E_FAIL)
	}
	if info, ok := e.SubError().(ole.EXCEPINFO); ok && uint32(e.Code()) == uint32(windows.DISP_E_EXCEPTION) {
		return info.SCODE()
	}
	return uint32(e.Code())
}

// hresultOf returns the HRESULT for a Win32 error.
func hresultOf(err windows.Errno) uint32 { return 0x80070000 | uint32(err) }

// Unblock removes the rules that keep every other device from connecting to
// program, which is the full path. Windows adds such rules if the user does not
// allow a program that starts to listen. Rules that somebody has made to block only
// some devices or ports stay. The caller needs administrator rights.
func Unblock(program string) error {
	const name = "Polynet: to be removed"
	return withRules(func(rules *ole.IDispatch) error {
		var blocks []*ole.IDispatch
		defer func() {
			for _, rule := range blocks {
				rule.Release()
			}
		}()
		err := oleutil.ForEach(rules, func(v *ole.VARIANT) error {
			rule := v.ToIDispatch() // of ours: ForEach does not release it
			if blocksAll(rule, program) {
				blocks = append(blocks, rule)
			} else {
				rule.Release()
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("look for firewall rules that block %s: %w", program, err)
		}
		// The firewall removes rules by their name, which programs of others can
		// have too. So give them one of their own first.
		for _, rule := range blocks {
			v, err := oleutil.PutProperty(rule, "Name", name)
			if err != nil {
				return fmt.Errorf("rename a firewall rule that blocks %s: %w", program, err)
			}
			v.Clear()
		}
		return remove(rules, name)
	})
}

// blocksAll reports whether rule keeps everybody from connecting to program.
func blocksAll(rule *ole.IDispatch, program string) bool {
	get := func(name string) any {
		v, err := oleutil.GetProperty(rule, name)
		if err != nil {
			return nil
		}
		defer v.Clear()
		return v.Value()
	}
	path, _ := get("ApplicationName").(string)
	if !strings.EqualFold(path, program) || get("Action") != int32(actionBlock) || get("Direction") != int32(directionIn) {
		return false
	}
	for _, name := range []string{"LocalPorts", "RemotePorts", "LocalAddresses", "RemoteAddresses"} {
		// Without a port, for a protocol that has none, there is no value.
		if s, _ := get(name).(string); s != "*" && s != "" {
			return false
		}
	}
	return true
}
