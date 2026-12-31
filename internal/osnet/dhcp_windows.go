package osnet

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

// dhcpServers returns the GUID of the physical interface that leads to the
// internet, and its DNS servers if they came from DHCP.
func (t *TUN) dhcpServers() (service string, servers []string, err error) {
	routes, err := readDefaults(windows.AF_INET)
	index := bestDefault(routes)
	if err != nil || index == 0 {
		return "", nil, err
	}
	luid, err := winipcfg.LUIDFromIndex(uint32(index))
	if err != nil {
		return "", nil, fmt.Errorf("find interface %d: %w", index, err)
	}
	guid, err := luid.GUID()
	if err != nil {
		return "", nil, fmt.Errorf("find the GUID of interface %d: %w", index, err)
	}
	service = guid.String()
	path := `SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\` + service
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
	if err != nil {
		return service, nil, fmt.Errorf("open the settings of interface %d: %w", index, err)
	}
	defer key.Close()
	servers, err = assignedServers(key)
	return service, servers, err
}

// assignedServers returns the DNS servers in an interface's settings if they
// came from DHCP. Those that the user entered may well be in a network. The
// user can enter some for the interface and others for a single Wi-Fi network.
func assignedServers(key registry.Key) ([]string, error) {
	text := func(name string) (string, error) {
		s, _, err := key.GetStringValue(name)
		if errors.Is(err, registry.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("read %s: %w", name, err)
		}
		return strings.TrimSpace(s), nil
	}
	for _, name := range []string{"NameServer", "ProfileNameServer"} {
		if s, err := text(name); s != "" || err != nil {
			return nil, err
		}
	}
	// What DHCP said last stays there when the user turns it off.
	dhcp, _, err := key.GetIntegerValue("EnableDHCP")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return nil, fmt.Errorf("read EnableDHCP: %w", err)
	}
	if dhcp == 0 {
		return nil, nil
	}
	s, err := text("DhcpNameServer")
	return strings.FieldsFunc(s, func(c rune) bool { return c == ' ' || c == ',' }), err
}
