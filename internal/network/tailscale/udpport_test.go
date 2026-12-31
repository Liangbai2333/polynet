package tailscale

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
	"github.com/liangbai2333/polynet/internal/problem"
)

const portWarning = `level=WARN msg="tailscale: cannot use the saved UDP port`

// savedPort returns the port in dir's udp-port file, and fails the test if
// the file is not as it should be or a temporary one was left.
func savedPort(t *testing.T, dir string) uint16 {
	t.Helper()
	path := filepath.Join(dir, "udp-port")
	filestest.Private(t, path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, newline := strings.CutSuffix(string(data), "\n")
	port, err := strconv.Atoi(s)
	if !newline || err != nil || port < 20000 || port > 49151 {
		t.Fatalf("%s holds %q, want a port from 20000 to 49151 and a newline", path, data)
	}
	checkNoTempFiles(t, dir)
	return uint16(port)
}

func checkNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	if m, err := filepath.Glob(filepath.Join(dir, "*udp-port?*")); err != nil || m != nil {
		t.Errorf("temporary files left: %v %v", m, err)
	}
}

// localPort is the port tsnet's IPv4 socket is bound to.
func (n *testNetwork) localPort() uint16 { return n.srv.Sys().MagicSock.Get().LocalPort() }

// startOnPort starts a network with its state in dir and waits until it is
// connected: by then tsnet has set up its engine with the network map, which
// sets the port again.
func startOnPort(t *testing.T, c *tailscaletest.Control, hostname, dir string) *testNetwork {
	t.Helper()
	n := newTestNetwork(t, c, hostname, dir)
	n.start(t)
	n.waitState(t, network.Connected)
	return n
}

// startOnItsPort calls start, which starts a network and returns its state
// directory, until the network uses the port saved there. Now and then the
// port is taken, and tsnet uses another one: Linux hands out ports of the same
// range, and a port that was just closed stays taken while a child process
// starts, which has a copy of the socket until it runs its program.
func startOnItsPort(t *testing.T, start func() (n *testNetwork, dir string)) (n *testNetwork, dir string, port uint16) {
	t.Helper()
	for range 3 {
		n, dir = start()
		port = savedPort(t, dir)
		got := n.localPort()
		if got == port {
			return n, dir, port
		}
		t.Logf("port = %d, want the saved one, %d", got, port)
		n.Close()
	}
	t.Fatal("the network never uses its saved port")
	return nil, "", 0
}

func TestUDPPortStays(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	start := func(hostname string) (*testNetwork, string, uint16) {
		return startOnItsPort(t, func() (*testNetwork, string) {
			dir := filepath.Join(t.TempDir(), hostname)
			return startOnPort(t, c, hostname, dir), dir
		})
	}
	home, homeDir, homePort := start("home")
	_, _, workPort := start("work")
	if homePort == workPort { // by chance once in 29,000 runs
		t.Errorf("both networks have port %d", homePort)
	}
	if strings.Contains(home.logs.String(), portWarning) {
		t.Error("warned about a port file that was not there yet")
	}

	home.Close()
	_, _, got := startOnItsPort(t, func() (*testNetwork, string) { return startOnPort(t, c, "home", homeDir), homeDir })
	if got != homePort {
		t.Errorf("port after a restart = %d, want %d", got, homePort)
	}
}

func TestReadUDPPort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "udp-port")
	for content, want := range map[string]uint16{"20000\n": 20000, "49151\n": 49151, "30000": 30000} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := readUDPPort(path); err != nil || got != want {
			t.Errorf("readUDPPort of %q = %d, %v, want %d", content, got, err, want)
		}
	}
}

func TestBadUDPPortFile(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	content := func(s string) func(string) error {
		return func(path string) error { return os.WriteFile(path, []byte(s), 0o600) }
	}
	for _, tt := range []struct {
		name string
		make func(path string) error
	}{
		{"empty", content("")},
		{"not a number", content("port\n")},
		{"more than a number", content("30000x")},
		{"negative", content("-3000\n")},
		{"below the range", content("19999\n")},
		{"above the range", content("49152\n")},
		{"above all ports", content("95536\n")}, // 30000 in 16 bits
		{"too long", content("0030000" + strings.Repeat("0", 100) + "\n")},
		{"cannot be read", func(path string) error {
			if runtime.GOOS == "windows" { // where links are not for everybody
				err := os.WriteFile(path, []byte("30000\n"), 0o600)
				filestest.Unreadable(t, path)
				return err
			}
			return os.Symlink(path, path) // to itself, which not even root can open
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel() // a start and a close take a while
			n, _, _ := startOnItsPort(t, func() (*testNetwork, string) {
				dir := t.TempDir()
				if err := tt.make(filepath.Join(dir, "udp-port")); err != nil {
					t.Fatal(err)
				}
				return startOnPort(t, c, "mac", dir), dir
			})
			if !strings.Contains(n.logs.String(), portWarning) {
				t.Error("no warning in the logs")
			}
		})
	}
}

func TestUDPPortCannotBeSaved(t *testing.T) {
	for _, tt := range []struct {
		name string
		make func(t *testing.T, dir string)
	}{
		{"a directory is in the way", func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "udp-port"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		{"read-only state directory", func(t *testing.T, dir string) {
			filestest.ReadOnly(t, dir)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			tt.make(t, dir)
			n, err := New(Config{Name: "home", ControlURL: "http://127.0.0.1:1", Hostname: "mac"}, Options{StateDir: dir})
			if err != nil {
				t.Fatal(err)
			}
			defer n.Close()

			err = n.Start(testCtx(t))
			var perr *problem.Error
			if !errors.As(err, &perr) {
				t.Fatalf("Start = %v, want a *problem.Error", err)
			}
			p := perr.Problems[0]
			if p.Code != problem.NetworkStartFailed || !strings.Contains(p.Params[problem.ParamDetail], "saving the UDP port") {
				t.Errorf("Start's problem = %v, want network_start_failed about saving the port", p)
			}
			if st := n.Status(); st.State != network.Failed {
				t.Errorf("state = %v, want failed", st.State)
			}
			checkNoTempFiles(t, dir)
		})
	}
}

// holdUDPPort takes a port from the range for IPv4 and IPv6, as another
// program might.
func holdUDPPort(t *testing.T) (port uint16, release func()) {
	t.Helper()
	var err error
	for range 100 {
		port = pickUDPPort()
		var conns []*net.UDPConn
		for _, nw := range []string{"udp4", "udp6"} {
			var conn *net.UDPConn
			if conn, err = net.ListenUDP(nw, &net.UDPAddr{Port: int(port)}); err != nil {
				break
			}
			conns = append(conns, conn)
		}
		release = func() {
			for _, conn := range conns {
				conn.Close()
			}
		}
		if err == nil {
			t.Cleanup(release)
			return port, release
		}
		release()
	}
	t.Fatalf("no free port: %v", err)
	return 0, nil
}

func TestUDPPortTaken(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	port, release := holdUDPPort(t)
	dir := t.TempDir()
	saved := fmt.Appendf(nil, "%d\n", port)
	if err := os.WriteFile(filepath.Join(dir, "udp-port"), saved, 0o600); err != nil {
		t.Fatal(err)
	}

	n := startOnPort(t, c, "mac", dir)
	if got := n.localPort(); got == port || got == 0 {
		t.Errorf("port = %d while %d is taken, want another one", got, port)
	}
	if got := savedPort(t, dir); got != port {
		t.Errorf("saved port = %d, want it to stay %d", got, port)
	}
	n.Close()

	release()
	_, _, got := startOnItsPort(t, func() (*testNetwork, string) { return startOnPort(t, c, "mac", dir), dir })
	if got != port {
		t.Errorf("port once it is free = %d, want %d", got, port)
	}
}

func TestPickUDPPort(t *testing.T) {
	// Enough picks to get every port, the ends of the range too, many times
	// over.
	got := make([]uint16, 1_000_000)
	for i := range got {
		got[i] = pickUDPPort()
	}
	if lo, hi := slices.Min(got), slices.Max(got); lo != 20000 || hi != 49151 {
		t.Errorf("picked ports from %d to %d, want 20000 to 49151", lo, hi)
	}
	if slices.Contains(got, 41641) {
		t.Error("picked 41641, the official client's port")
	}
}
