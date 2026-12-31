package osnet

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

// Keys in machineKey.
const (
	dnsClientKey = `SYSTEM\CurrentControlSet\Services\Dnscache\Parameters`
	localRules   = dnsClientKey + `\DnsPolicyConfig`

	// Group policies have rules of their own. As long as this key exists, even
	// without any, Windows ignores the local ones.
	policyKey   = `SOFTWARE\Policies\Microsoft\Windows NT\DNSClient`
	policyRules = policyKey + `\DnsPolicyConfig`

	tcpipKey      = `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters`
	interfacesKey = tcpipKey + `\Interfaces`

	searchListName = "SearchList"
)

// dnsRegistry is what the registry says about DNS, as far as it matters here.
type dnsRegistry struct {
	local, policy ruleTable
	policyKey     bool // policyRules exists
	policyValues  bool // and has values itself

	policyList string // the search list from group policies, or ours
	userList   string // the one in the network settings

	interfaces map[string][]string // the DNS settings of each, by its GUID
}

// policyRules reports whether group policies have rules, so that Windows
// ignores the local ones.
func (r *dnsRegistry) policyRules() bool {
	return r.policyValues || len(r.policy) > len(r.policy.own())
}

func readDNSRegistry() (*dnsRegistry, error) {
	r := new(dnsRegistry)
	var err error
	if r.local, _, _, err = readRules(localRules); err != nil {
		return nil, err
	}
	if r.policy, r.policyKey, r.policyValues, err = readRules(policyRules); err != nil {
		return nil, err
	}
	for _, v := range []struct {
		key string
		to  *string
	}{{policyKey, &r.policyList}, {tcpipKey, &r.userList}} {
		if err := withKey(v.key, registry.QUERY_VALUE, func(k registry.Key) (err error) {
			*v.to, _, err = k.GetStringValue(searchListName)
			return ignoreMissing(err)
		}); err != nil {
			return nil, err
		}
	}
	r.interfaces, err = readInterfaces()
	return r, err
}

// withKey calls f with the key, unless there is no such key.
func withKey(path string, access uint32, f func(registry.Key) error) error {
	k, err := registry.OpenKey(machineKey, path, access)
	if err == nil {
		defer k.Close()
		err = f(k)
	}
	if err = ignoreMissing(err); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// ignoreMissing returns nil if err is that a key or a value does not exist, or
// that the key has just been deleted.
func ignoreMissing(err error) error {
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, windows.ERROR_KEY_DELETED) {
		return nil
	}
	return err
}

func readRules(path string) (rules ruleTable, exists, values bool, err error) {
	rules = make(ruleTable)
	err = withKey(path, registry.READ, func(k registry.Key) error {
		exists = true
		info, err := k.Stat()
		if err != nil {
			return err
		}
		values = info.ValueCount > 0
		ids, err := k.ReadSubKeyNames(0)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := withKey(path+`\`+id, registry.QUERY_VALUE, func(k registry.Key) error {
				rules[strings.ToUpper(id)] = readRule(k)
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return rules, exists, values, err
}

const (
	ruleVersion = "Version"
	ruleNames   = "Name"
	ruleServers = "GenericDNSServers"
	ruleOptions = "ConfigOptions"
)

// readRule leaves out what is missing or has another type: another program may
// be writing the rule.
func readRule(k registry.Key) rule {
	version, _, _ := k.GetIntegerValue(ruleVersion)
	names, _, _ := k.GetStringsValue(ruleNames)
	servers, _, _ := k.GetStringValue(ruleServers)
	options, _, _ := k.GetIntegerValue(ruleOptions)
	return rule{version: uint32(version), names: names, servers: servers, options: uint32(options)}
}

// writeRule writes a rule that is gone after a restart of the computer.
func writeRule(table, id string, r rule) error {
	path := table + `\` + id
	// Below a key like that there can only be others like it. Do not make table
	// one: other programs have their rules there.
	base, _, err := registry.CreateKey(machineKey, table, registry.CREATE_SUB_KEY)
	if err != nil {
		return fmt.Errorf("create %s: %w", table, err)
	}
	defer base.Close()
	k, err := createVolatileKey(base, id)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer k.Close()
	// The names come last: before that, it is not a rule yet.
	if err := errors.Join(
		k.SetDWordValue(ruleVersion, r.version),
		k.SetStringValue(ruleServers, r.servers),
		k.SetDWordValue(ruleOptions, r.options),
		k.SetStringsValue(ruleNames, r.names),
	); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

var procRegCreateKeyEx = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW")

func createVolatileKey(parent registry.Key, name string) (registry.Key, error) {
	const optionVolatile = 1
	name16, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var k windows.Handle
	if r, _, _ := procRegCreateKeyEx.Call(uintptr(parent), uintptr(unsafe.Pointer(name16)), 0, 0,
		optionVolatile, registry.SET_VALUE, 0, uintptr(unsafe.Pointer(&k)), 0); r != 0 {
		return 0, syscall.Errno(r)
	}
	return registry.Key(k), nil
}

func removeRule(table, id string) error {
	path := table + `\` + id
	if err := ignoreMissing(registry.DeleteKey(machineKey, path)); err != nil {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	return nil
}

// removeEmptyKey deletes a key that has neither values nor other keys in it.
func removeEmptyKey(path string) error {
	empty := false
	if err := withKey(path, registry.QUERY_VALUE, func(k registry.Key) error {
		info, err := k.Stat()
		if err == nil {
			empty = info.SubKeyCount == 0 && info.ValueCount == 0
		}
		return err
	}); err != nil || !empty {
		return err
	}
	// It fails if there is another key in it by now.
	if err := ignoreMissing(registry.DeleteKey(machineKey, path)); err != nil {
		return fmt.Errorf("delete %s: %w", path, err)
	}
	return nil
}

// writeSearchList puts our list where those of group policies are. It precedes
// the user's own, which stays as it is.
func writeSearchList(list string) error {
	// Not a volatile key: group policies may add keys to it later.
	k, _, err := registry.CreateKey(machineKey, policyKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create %s: %w", policyKey, err)
	}
	defer k.Close()
	if err := k.SetStringValue(searchListName, list); err != nil {
		return fmt.Errorf("write the search list: %w", err)
	}
	return nil
}

func removeSearchList() error {
	if err := withKey(policyKey, registry.SET_VALUE, func(k registry.Key) error {
		return k.DeleteValue(searchListName)
	}); err != nil {
		return err
	}
	return removeEmptyKey(policyKey)
}

// readInterfaces returns the DNS settings of all interfaces that have any. The values from
// DHCP are written again with every lease, mostly without a change.
func readInterfaces() (map[string][]string, error) {
	all := make(map[string][]string)
	err := withKey(interfacesKey, registry.READ, func(k registry.Key) error {
		ids, err := k.ReadSubKeyNames(0)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := withKey(interfacesKey+`\`+id, registry.QUERY_VALUE, func(k registry.Key) error {
				var values []string
				for _, name := range []string{"NameServer", "DhcpNameServer", "Domain", "DhcpDomain", searchListName} {
					value, _, _ := k.GetStringValue(name) // "" is the same as none
					values = append(values, value)
				}
				if strings.Join(values, "") != "" {
					all[strings.ToUpper(id)] = values
				}
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	})
	return all, err
}

// readSearchSettings returns what Windows would make the search list of. user is
// the list in the network settings.
func readSearchSettings(user string) (searchSettings, error) {
	s := searchSettings{user: user}
	if len(suffixes(user)) > 0 {
		return s, nil // nothing else counts
	}
	var err error
	if s.primary, err = primaryDomain(); err != nil {
		return s, fmt.Errorf("read this computer's domain: %w", err)
	}
	s.forest = forestDomain()
	// Without the DNS servers, it leaves suffixes out too.
	addresses, err := winipcfg.GetAdaptersAddresses(windows.AF_UNSPEC, winipcfg.GAAFlagSkipUnicast|winipcfg.GAAFlagSkipAnycast|winipcfg.GAAFlagSkipMulticast)
	if err != nil {
		return s, fmt.Errorf("list the network interfaces: %w", err)
	}
	slices.SortStableFunc(addresses, func(a, b *winipcfg.IPAdapterAddresses) int { return int(a.Ipv4Metric) - int(b.Ipv4Metric) })
	for _, a := range addresses {
		if a.OperStatus != winipcfg.IfOperStatusUp {
			continue
		}
		list := []string{a.DNSSuffix()}
		for x := a.FirstDNSSuffix; x != nil; x = x.Next {
			list = append(list, x.String())
		}
		s.adapters = append(s.adapters, list)
	}
	return s, nil
}

func primaryDomain() (string, error) {
	n := uint32(256)
	for {
		buf := make([]uint16, n)
		err := windows.GetComputerNameEx(windows.ComputerNameDnsDomain, &buf[0], &n)
		if err == nil {
			return windows.UTF16ToString(buf), nil
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return "", err
		}
	}
}

var (
	netapi32                              = windows.NewLazySystemDLL("netapi32.dll")
	procDsRoleGetPrimaryDomainInformation = netapi32.NewProc("DsRoleGetPrimaryDomainInformation")
	procDsRoleFreeMemory                  = netapi32.NewProc("DsRoleFreeMemory")
)

// forestDomain returns the root domain of the Active Directory forest that this
// computer is in, "" if it is in none or that is not known.
func forestDomain() string {
	// DSROLE_PRIMARY_DOMAIN_INFO_BASIC.
	var info *struct {
		role, flags       uint32
		flat, dns, forest *uint16
		id                windows.GUID
	}
	if r, _, _ := procDsRoleGetPrimaryDomainInformation.Call(0, 1, uintptr(unsafe.Pointer(&info))); r != 0 {
		return ""
	}
	defer procDsRoleFreeMemory.Call(uintptr(unsafe.Pointer(info)))
	return windows.UTF16PtrToString(info.forest)
}
