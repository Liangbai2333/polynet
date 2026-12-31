package osnet

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"golang.org/x/sys/windows/registry"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

func TestAssignedServers(t *testing.T) {
	for _, tc := range []struct {
		name string
		text map[string]string
		dhcp int // EnableDHCP, or -1 if it is not there
		want []string
	}{
		{"nothing", nil, -1, nil},
		{"DHCP", map[string]string{"DhcpNameServer": "10.0.0.53 10.0.0.54"}, 1, []string{"10.0.0.53", "10.0.0.54"}},
		{"the user has none", map[string]string{"DhcpNameServer": "10.0.0.53", "NameServer": "", "ProfileNameServer": " "}, 1, []string{"10.0.0.53"}},
		{"DHCP without servers", map[string]string{"DhcpNameServer": ""}, 1, nil},
		{"the user has a server", map[string]string{"DhcpNameServer": "10.0.0.53", "NameServer": "100.100.100.100"}, 1, nil},
		{"the user has one for this Wi-Fi", map[string]string{"DhcpNameServer": "10.0.0.53", "ProfileNameServer": "100.100.100.100"}, 1, nil},
		{"no DHCP any more", map[string]string{"DhcpNameServer": "10.0.0.53"}, 0, nil},
		{"never any DHCP", map[string]string{"DhcpNameServer": "10.0.0.53"}, -1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := fmt.Sprintf(`Software\polynet-test-%d`, os.Getpid())
			key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				key.Close()
				if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
					t.Error(err)
				}
			}()
			for name, value := range tc.text {
				if err := key.SetStringValue(name, value); err != nil {
					t.Fatal(err)
				}
			}
			if tc.dhcp >= 0 {
				if err := key.SetDWordValue("EnableDHCP", uint32(tc.dhcp)); err != nil {
					t.Fatal(err)
				}
			}
			if got, err := assignedServers(key); err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("servers %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestKindOf(t *testing.T) {
	const up, down = winipcfg.IfOperStatusUp, winipcfg.IfOperStatusDown
	for _, tc := range []struct {
		name   string
		typ    winipcfg.IfType
		flags  winipcfg.InterfaceAndOperStatusFlags
		status winipcfg.IfOperStatus
		want   linkKind
	}{
		{"Ethernet", winipcfg.IfTypeEthernetCSMACD, winipcfg.IAOSFHardwareInterface | winipcfg.IAOSFConnectorPresent, up, hardware},
		{"Wi-Fi", winipcfg.IfTypeIEEE80211, winipcfg.IAOSFHardwareInterface, up, hardware},
		{"no cable", winipcfg.IfTypeEthernetCSMACD, winipcfg.IAOSFHardwareInterface, down, notPhysical},
		{"Hyper-V, or a VPN that looks like Ethernet", winipcfg.IfTypeEthernetCSMACD, 0, up, otherLink},
		{"PPP", winipcfg.IfTypePPP, 0, up, dialUp},
		{"Wintun", winipcfg.IfTypePropVirtual, 0, up, notPhysical},
		{"Teredo", winipcfg.IfTypeTunnel, 0, up, notPhysical},
		{"loopback", winipcfg.IfTypeSoftwareLoopback, 0, up, notPhysical},
	} {
		if got := kindOf(&winipcfg.MibIfRow2{Type: tc.typ, InterfaceAndOperStatusFlags: tc.flags, OperStatus: tc.status}); got != tc.want {
			t.Errorf("%s: kind %d, want %d", tc.name, got, tc.want)
		}
	}
}
