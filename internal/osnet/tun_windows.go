package osnet

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/winfirewall"
)

const (
	// adapterName is the interface's name in Windows's settings and what it
	// says about its type.
	adapterName = "Polynet"

	// inboundRule is the name of the firewall rule for SetInbound.
	inboundRule = "Polynet: devices in your networks"

	// interfaceMetric makes Windows prefer every other interface where the
	// destination does not decide: for multicasts and broadcasts, by which
	// programs look for devices in the LAN. Of two routes to the same prefix,
	// it makes the other program's win.
	interfaceMetric = 9000

	// Windows removes the interface of a process that was killed right after
	// it, and has the IP settings of a new one a moment later than the
	// interface, longer while the computer starts.
	leftoverTimeout  = 3 * time.Second
	interfaceTimeout = 15 * time.Second
	interfacePoll    = 20 * time.Millisecond
)

// adapterGUID is the interface's. Windows remembers a network and settings for
// each GUID, so a new one at each start would leave more and more of them.
var adapterGUID = windows.GUID{Data1: 0x706f6c79, Data2: 0x6e65, Data3: 0x7400, Data4: [8]byte{0x80, 7: 1}}

// CheckRange reports a fakeip_range_in_use problem if rng is already
// routed or assigned on this machine.
func CheckRange(rng netip.Prefix, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	for until := time.Now().Add(leftoverTimeout); ; time.Sleep(interfacePoll) {
		s, err := readState()
		if err != nil {
			return err
		}
		warnings, err := s.checkRange(rng)
		if err != nil && s.uses(adapterIndex()) && time.Now().Before(until) {
			continue // the last daemon was killed just now, or another one runs
		}
		for _, r := range warnings {
			logger.Warn("Polynet will override part of an existing route", "range", rng, "route", r.dst, "interface", s.names[r.index])
		}
		return err
	}
}

// adapterIndex returns the index of the interface with our GUID, or 0 if there
// is none. For a while there is one after its process has ended.
func adapterIndex() int {
	luid, err := winipcfg.LUIDFromGUID(&adapterGUID)
	if err != nil {
		return 0
	}
	row, err := luid.Interface()
	if err != nil {
		return 0
	}
	return int(row.InterfaceIndex)
}

// uses reports whether the interface has an address or a route.
func (s state) uses(index int) bool {
	for _, i := range s.local {
		if i == index {
			return true
		}
	}
	return slices.ContainsFunc(s.routes, func(r entry) bool { return r.index == index })
}

// TUN is the local TUN, a Wintun interface. Windows removes it with its address
// and its routes when it is closed, and also when the process ends in any other
// way.
type TUN struct {
	tun.Device
	closed atomic.Bool
	luid   winipcfg.LUID
	name   string // when it was opened
	index  int
	addr   netip.Addr
	logger *slog.Logger

	own     *ownTraffic // nil if its rule could not be added
	gate    routeGate
	left    atomic.Pointer[[]netip.Prefix] // by the last Sync, on the interface
	watcher *watcher
	lan     lanServers

	search string // where the system looks for names without a dot; "" for nowhere
	dns    systemDNS
}

// Open creates the local TUN with the address addr and brings it up. LAN
// leaves out DNS servers in the range fakeips. search is for SyncDNS, "" for
// none.
func Open(addr netip.Addr, mtu int, fakeips netip.Prefix, search string, logger *slog.Logger) (_ *TUN, err error) {
	if logger == nil {
		logger = slog.Default()
	}
	if !addr.Is4() || mtu <= 0 || mtu > 65535 {
		return nil, fmt.Errorf("invalid TUN address %v or MTU %d", addr, mtu)
	}
	if search != "" && !validDomain(search) {
		return nil, errors.New("invalid search domain")
	}
	name, err := unusedName()
	if err != nil {
		return nil, err
	}
	if err := enableAdapter(); err != nil {
		logger.Warn("cannot tell whether the interface is turned off", "err", err)
	}
	dev, err := createAdapter(name, mtu, logger)
	if err != nil {
		return nil, err
	}
	luid := winipcfg.LUID(dev.(*tun.NativeTun).LUID())
	d := &device{Device: dev, luid: luid, logger: logger}
	t := &TUN{
		Device: d, luid: luid, name: name, addr: addr, logger: logger, search: search,
	}
	t.lan = lanServers{read: t.dhcpServers, exclude: fakeips, logger: logger}
	defer func() {
		if err != nil {
			t.Close()
		}
	}()
	if err := t.configure(mtu); err != nil {
		return nil, fmt.Errorf("configure %s: %w", name, err)
	}
	// A daemon that was killed may have left the rule. What it let in could not
	// get past nat, so this is no reason not to start.
	if err := t.SetInbound(false); err != nil {
		logger.Warn("cannot remove the firewall rule for connections from the networks", "err", err)
	}
	if own, err := blockOwn(luid); err == nil {
		t.own, d.own = own, own
	} else {
		logger.Warn("cannot keep Polynet's own connections out of the networks while there is no default route", "err", err)
	}
	if err := t.openDNS(); err != nil {
		return nil, err
	}
	t.watcher = watchSystem(t)
	return t, nil
}

// createAdapter makes the interface. After another program's Wintun interface
// was removed while ours was there, Windows is sometimes unable to start the
// driver for our GUID again, however often it is tried. Wintun gives up after 15
// seconds. Making an interface with another GUID gets Windows out of that.
func createAdapter(name string, mtu int, logger *slog.Logger) (tun.Device, error) {
	tun.WintunTunnelType = adapterName
	dev, err := tun.CreateTUNWithRequestedGUID(name, &adapterGUID, mtu)
	if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		logger.Warn("Windows did not start the interface's driver; trying again after making another interface", "err", err)
		if other, err := tun.CreateTUNWithRequestedGUID(name, nil, mtu); err == nil {
			other.Close()
		} else {
			logger.Warn("cannot make another interface", "err", err)
		}
		dev, err = tun.CreateTUNWithRequestedGUID(name, &adapterGUID, mtu)
	}
	if err != nil {
		return nil, fmt.Errorf("create the interface %s: %w", name, err)
	}
	return dev, nil
}

// unusedName returns the name for our interface: adapterName, or one like it if
// another program's has that. Wintun would rename the other one.
func unusedName() (string, error) {
	rows, err := winipcfg.GetIfTable2Ex(winipcfg.MibIfEntryNormal)
	if err != nil {
		return "", fmt.Errorf("list the interfaces: %w", err)
	}
	used := make(map[string]bool)
	for i := range rows {
		if rows[i].InterfaceGUID != adapterGUID {
			used[strings.ToLower(rows[i].Alias())] = true
		}
	}
	name := adapterName
	for n := 2; used[strings.ToLower(name)]; n++ {
		name = fmt.Sprintf("%s %d", adapterName, n)
	}
	return name, nil
}

// enableAdapter turns our interface on again if the user has turned it off in
// Windows's settings. That ends the daemon, and Windows remembers it for the
// GUID, so Wintun could not make the interface any more. The user would have no
// way out: it is not in the settings then. To be without Polynet, the user has
// to stop the service.
func enableAdapter() error {
	devices, err := windows.SetupDiGetClassDevsEx(nil, "SWD", 0, windows.DIGCF_ALLCLASSES, 0, "")
	if err != nil {
		return fmt.Errorf("list the devices: %w", err)
	}
	defer devices.Close()
	for i := 0; ; i++ {
		device, err := devices.EnumDeviceInfo(i)
		if errors.Is(err, windows.ERROR_NO_MORE_ITEMS) {
			return nil // it was never there
		}
		if err != nil {
			return fmt.Errorf("list the devices: %w", err)
		}
		id, err := devices.DeviceInstanceID(device)
		if err != nil || !strings.EqualFold(id, `SWD\Wintun\`+adapterGUID.String()) {
			continue
		}
		const disabled = 1 // CONFIGFLAG_DISABLED
		value, err := devices.DeviceRegistryProperty(device, windows.SPDRP_CONFIGFLAGS)
		flags, ok := value.(uint32)
		if err != nil || !ok || flags&disabled == 0 {
			return err
		}
		err = devices.SetDeviceRegistryProperty(device, windows.SPDRP_CONFIGFLAGS, binary.NativeEndian.AppendUint32(nil, flags&^disabled))
		if err != nil {
			return fmt.Errorf("turn on the interface: %w", err)
		}
		return nil
	}
}

// configure gives the interface its address and settings. Windows may remember
// other settings from the last time.
func (t *TUN) configure(mtu int) error {
	for _, family := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		row, err := t.ipInterface(family)
		if family == windows.AF_INET6 && errors.Is(err, windows.ERROR_NOT_FOUND) {
			continue // IPv6 is turned off
		}
		if err != nil {
			return err
		}
		t.index = int(row.InterfaceIndex)
		row.NLMTU = uint32(mtu)
		if family == windows.AF_INET6 {
			row.NLMTU = max(row.NLMTU, 1280)
		}
		row.UseAutomaticMetric, row.Metric = false, interfaceMetric
		// Nobody answers on the other side. Without this, the address could
		// not be used for the first seconds.
		row.DadTransmits = 0
		row.RouterDiscoveryBehavior = winipcfg.RouterDiscoveryDisabled
		if err := row.Set(); err != nil {
			return fmt.Errorf("set the interface's parameters: %w", err)
		}
	}
	// This removes others, like the link-local IPv6 address.
	if err := t.luid.SetIPAddresses([]netip.Prefix{netip.PrefixFrom(t.addr, 32)}); err != nil {
		return fmt.Errorf("assign %v: %w", t.addr, err)
	}
	return nil
}

// ipInterface returns the interface's parameters for the family. It waits for
// those for IPv4.
func (t *TUN) ipInterface(family winipcfg.AddressFamily) (*winipcfg.MibIPInterfaceRow, error) {
	for until := time.Now().Add(interfaceTimeout); ; time.Sleep(interfacePoll) {
		row, err := t.luid.IPInterface(family)
		if err == nil {
			return row, nil
		}
		if family != windows.AF_INET || !errors.Is(err, windows.ERROR_NOT_FOUND) || time.Now().After(until) {
			return nil, fmt.Errorf("read the interface's parameters: %w", err)
		}
	}
}

// Interface returns the name of the TUN. The user can change it at any time.
func (t *TUN) Interface() string {
	if row, err := t.luid.Interface(); err == nil && row.Alias() != "" {
		return row.Alias()
	}
	return t.name
}

// SetInbound makes Windows's firewall let connections to the TUN's address in,
// whichever program they are for, or keep them out as it does by default. The
// rule survives the process; Open and Close remove it.
//
// It does not help a program that has a rule of its own to block connections.
// Windows adds one if the user does not allow a program that starts to listen.
func (t *TUN) SetInbound(open bool) error {
	if !open {
		return winfirewall.Remove(inboundRule)
	}
	return winfirewall.Add(winfirewall.Rule{
		Name:        inboundRule,
		Description: "Lets devices in the networks where you allow connections reach the programs on this computer. Polynet removes this rule when no network allows them.",
		LocalAddr:   t.addr,
	})
}

func (t *TUN) closeInbound() error {
	if err := t.SetInbound(false); err != nil {
		return fmt.Errorf("remove the firewall rule for connections from the networks: %w", err)
	}
	return nil
}

// PhysicalInterface returns the index of the physical interface that leads to
// the internet, or 0 if there is none. That a VPN has the default route makes
// no difference.
func (t *TUN) PhysicalInterface() int {
	t.gate.wait()
	routes, err := readDefaults(windows.AF_INET)
	if err != nil {
		t.logger.Warn("cannot look for the physical interface", "err", err)
		return 0
	}
	return bestDefault(routes)
}

// DefaultRoute reports whether a physical interface has a default route, for
// IPv4 or for IPv6. That of a VPN does not count.
func (t *TUN) DefaultRoute() (bool, error) {
	var errs []error
	for _, family := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		routes, err := readDefaults(family)
		if bestDefault(routes) != 0 {
			return true, nil
		}
		errs = append(errs, err)
	}
	return false, errors.Join(errs...)
}

// Sync makes the routes to the TUN match want. Call it serially, before Close.
func (t *TUN) Sync(want []netip.Prefix) ([]problem.Problem, error) {
	for _, dst := range want {
		if !dst.IsValid() || !dst.Addr().Is4() {
			return nil, fmt.Errorf("invalid IPv4 route %v", dst)
		}
	}
	s, err := readState()
	if err != nil {
		return nil, err
	}
	if s.names[t.index] == "" {
		return nil, fmt.Errorf("interface %s disappeared", t.name)
	}
	p := s.planRoutes(t.index, t.addr, want)
	for _, addr := range p.skipped {
		t.logger.Debug("skipping local address", "address", addr, "interface", s.names[s.local[addr]])
	}
	err = t.gate.change(func() error {
		// The watcher reads both while no change is running.
		left := p.left(want)
		t.left.Store(&left)
		return p.apply(forwardTable{t})
	})
	return p.problems(s.names), err
}
