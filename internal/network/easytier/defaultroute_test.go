package easytier

import (
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"syscall"
	"testing"

	"tailscale.com/net/netmon"
)

func TestDefaultRouteRetries(t *testing.T) {
	// The error as netmon returns it.
	grown := fmt.Errorf("route.FetchRIB: %w", os.NewSyscallError("sysctl", syscall.ENOMEM))
	other := errors.New("no gateway index found")
	for _, tt := range []struct {
		name  string
		errs  []error // of the first reads; the others work
		reads int
		err   error
	}{
		{"works", nil, 1, nil},
		{"grows twice", []error{grown, grown}, 3, nil},
		{"no default route", []error{other}, 1, other},
		{"grows forever", []error{grown, grown, grown, grown, grown, grown, grown, grown, grown, grown, grown}, 10, grown},
	} {
		reads := 0
		route, err := retryRead(func() (netmon.DefaultRouteDetails, error) {
			reads++
			if reads <= len(tt.errs) {
				return netmon.DefaultRouteDetails{}, tt.errs[reads-1]
			}
			return netmon.DefaultRouteDetails{InterfaceIndex: 7}, nil
		})
		if reads != tt.reads || err != tt.err || (err == nil) != (route.InterfaceIndex == 7) {
			t.Errorf("%s: %+v, %v after %d reads, want %v after %d", tt.name, route, err, reads, tt.err, tt.reads)
		}
	}
}

func TestPhysicalWithoutDefaultRoute(t *testing.T) {
	all, err := net.Interfaces()
	if err != nil || len(all) < 2 {
		t.Skipf("needs two interfaces, not %v, %v", all, err)
	}
	route, other := all[0].Index, all[1].Index
	found := func() (netmon.DefaultRouteDetails, error) {
		return netmon.DefaultRouteDetails{InterfaceIndex: route}, nil
	}
	none := func() (netmon.DefaultRouteDetails, error) {
		return netmon.DefaultRouteDetails{}, errors.New("no gateway index found")
	}
	index := func(i int) func() int { return func() int { return i } }
	preferred := route
	if runtime.GOOS == "windows" {
		preferred = other // the route can be a VPN's
	}
	for _, tt := range []struct {
		name     string
		read     func() (netmon.DefaultRouteDetails, error)
		physical func() int
		want     int
	}{
		{"a default route", found, index(other), preferred},
		{"a default route and nobody to ask", found, nil, route},
		{"a VPN has it", none, index(other), other},
		{"no network", none, index(0), 0},
		{"nobody to ask", none, nil, 0},
	} {
		if got := currentPhysical(tt.read, tt.physical); got.index != tt.want {
			t.Errorf("%s: interface %d, want %d", tt.name, got.index, tt.want)
		}
	}
}
