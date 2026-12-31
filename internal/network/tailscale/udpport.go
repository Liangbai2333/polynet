package tailscale

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/liangbai2333/polynet/internal/files"
)

// A tailnet keeps its UDP port for WireGuard and peer-to-peer traffic in its
// state directory, so that peers find this device again soon after a restart
// (ADR-032). Each tailnet has a port of its own. If another program has it,
// tsnet takes a temporary one instead and tries this one again next time.
const (
	udpPortFile = "udp-port" // the port in decimal and a newline

	minUDPPort = 20000
	maxUDPPort = 49151
	// officialUDPPort is the default of the official client, which may run
	// too. It is never picked.
	officialUDPPort = 41641

	maxUDPPortFileLen = len("49151\n")
)

// udpPort returns the port saved in the state directory. If there is none, or
// the file is not as it should be, it picks one and saves it first.
func (n *Network) udpPort() (uint16, error) {
	path := filepath.Join(n.opts.StateDir, udpPortFile)
	port, err := readUDPPort(path)
	if err == nil {
		return port, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		n.log.Warn("tailscale: cannot use the saved UDP port; picking another", "err", err)
	}
	port = pickUDPPort()
	// A temporary file renamed over path: all of it is written, or nothing.
	if err := files.WriteFile(path, fmt.Appendf(nil, "%d\n", port)); err != nil {
		return 0, fmt.Errorf("saving the UDP port: %w", err)
	}
	return port, nil
}

func readUDPPort(path string) (uint16, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	// One byte more than fits, to see that there is more.
	data, err := io.ReadAll(io.LimitReader(f, int64(maxUDPPortFileLen)+1))
	if err != nil {
		return 0, err
	}
	if len(data) > maxUDPPortFileLen {
		return 0, fmt.Errorf("%s is too long", path)
	}
	port, err := strconv.ParseUint(strings.TrimSuffix(string(data), "\n"), 10, 16)
	if err != nil || port < minUDPPort || port > maxUDPPort {
		return 0, fmt.Errorf("%s holds %q, not a port from %d to %d", path, data, minUDPPort, maxUDPPort)
	}
	return uint16(port), nil
}

// pickUDPPort picks a port at random. The range is below the ephemeral ports
// of macOS.
func pickUDPPort() uint16 {
	for {
		if port := uint16(minUDPPort + rand.IntN(maxUDPPort-minUDPPort+1)); port != officialUDPPort {
			return port
		}
	}
}
