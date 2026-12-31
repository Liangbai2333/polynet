package tailscale

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"tailscale.com/net/netns"
	"tailscale.com/tailcfg"
	"tailscale.com/tailcfg/nodecap"
	"tailscale.com/types/logger"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// The login link is logged once, not every five seconds.
func TestSkipRepeats(t *testing.T) {
	var got []string
	logf := skipRepeats(func(format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
	for _, link := range []string{"a", "a", "a", "b", "b", "a"} {
		logf("go to: %s", "https://login.example/"+link+"%20")
	}
	want := []string{"go to: https://login.example/a%20", "go to: https://login.example/b%20", "go to: https://login.example/a%20"}
	if !slices.Equal(got, want) {
		t.Errorf("logged %q, want %q", got, want)
	}
}

// A control server cannot turn off that sockets are bound to the physical
// interface, neither for its own tailnet nor for the others in the process.
func TestKeepBound(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected)
	node := c.Server.AllNodes()[0].Key

	const warning = "wants sockets not to be bound"
	for _, tt := range []struct {
		cap  nodecap.Cap
		says string                  // tsnet, when it flips the switch
		set  func(logger.Logf, bool) // calls the logger if that changes the switch
	}{
		{nodecap.DebugDisableBindConnToInterface, "disableBindConnToInterface changed to true", netns.SetDisableBindConnToInterface},
		{nodecap.BindToInterfaceByRoute, "bindToInterfaceByRoute changed to true", netns.SetBindToInterfaceByRoute},
	} {
		t.Cleanup(func() { tt.set(logger.Discard, false) })
		// The control server may send the capability more than once, and then the
		// switch is on for a moment each time. It cannot be every time that this
		// looks.
		for try := 1; ; try++ {
			logs := n.logs.String()
			said, warned := strings.Count(logs, tt.says), strings.Count(logs, warning)
			c.Server.SetNodeCapMap(node, tailcfg.NodeCapMap{tt.cap: nil})
			waitFor(t, string(tt.cap)+" arrives", func() bool { return strings.Count(n.logs.String(), tt.says) > said })
			waitFor(t, "a warning", func() bool { return strings.Count(n.logs.String(), warning) > warned })
			on := false
			tt.set(func(string, ...any) { on = true }, false)
			if !on {
				break
			}
			if try == 3 {
				t.Errorf("%s has an effect", tt.cap)
				break
			}
			c.Server.SetNodeCapMap(node, nil)
		}
	}
}
