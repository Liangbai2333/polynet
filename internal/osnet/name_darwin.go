package osnet

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// DeviceName returns the name this Mac has on the local network, like
// "MacBook-Pro", which macOS makes from the name in System Settings.
//
// os.Hostname is no good for this: unless someone set a host name, it is what
// the DHCP server or DNS of the current network calls this Mac, so the device
// would get another name in its networks after a start in another place.
// DeviceName returns it only together with an error.
func DeviceName() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), scutilTimeout)
	defer cancel()
	out, err := scutilCommand(ctx, "--get", "LocalHostName").Output()
	if err == nil {
		if name := strings.TrimSpace(string(out)); name != "" {
			return name, nil
		}
		err = errors.New("scutil printed nothing")
	}
	fallback, _ := os.Hostname()
	return fallback, fmt.Errorf("no LocalHostName, using %q: %w", fallback, err)
}
