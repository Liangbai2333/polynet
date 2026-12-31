//go:build systest

package ipc

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files/filestest"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
)

// listBackend has these operators, and only answers GetStatus.
type listBackend struct {
	Backend
	operators []string
}

func (b *listBackend) Operators() []string { return b.operators }
func (b *listBackend) Status() Status      { return Status{} }

func serveSystem(t *testing.T, path string, dev bool, b Backend) {
	t.Helper()
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(b, dev, nil)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	t.Cleanup(func() {
		srv.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("the server stopped: %v", err)
		}
	})
}

// outcome is what happens when this process uses the API at path.
func outcome(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := NewClient(path).GetStatus(ctx, &pb.GetStatusRequest{})
	switch ps := Problems(err); {
	case err == nil:
		return "yes"
	case len(ps) == 1 && connect.CodeOf(err) == connect.CodePermissionDenied:
		return "no: " + ps[0].Params["user"]
	case strings.Contains(err.Error(), "Access is denied"):
		return "not connected"
	}
	return err.Error()
}

// openPipe says whether this process can open path with these rights, without what
// our own client checks.
func openPipe(path string, access uint32) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := winio.DialPipeAccessImpLevel(ctx, path, access, winio.PipeImpLevelIdentification)
	if err != nil {
		return "not connected"
	}
	c.Close()
	return "connected"
}

func part(args []string) {
	path := args[1]
	switch args[0] {
	case "use":
		filestest.Say("%s", outcome(path))
	case "open":
		filestest.Say("%s", openPipe(path, clientRights))
	case "generic":
		filestest.Say("%s", openPipe(path, windows.GENERIC_READ|windows.GENERIC_WRITE))
	case "make":
		// Another instance of a pipe that is there, or the first one.
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			panic(err)
		}
		h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE, windows.PIPE_UNLIMITED_INSTANCES, 4096, 4096, 0, nil)
		if err != nil {
			filestest.Say("%v", err)
			return
		}
		filestest.Say("made")
		windows.CloseHandle(h)
	case "impostor":
		l, err := winio.ListenPipe(path, nil)
		if err != nil {
			filestest.Say("%v", err)
			return
		}
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				data, _ := io.ReadAll(c)
				filestest.Say("got %d bytes", len(data))
				c.Close()
			}
		}()
		io.Copy(io.Discard, os.Stdin) // until the test is done with it
	case "hold":
		for range 300 {
			c, err := dial(context.Background(), path)
			if err != nil {
				filestest.Say("%v", err)
				return
			}
			defer c.Close()
		}
		filestest.Say("held")
		os.Stdout.Sync()
		io.Copy(io.Discard, os.Stdin)
	}
}

func reservedPath() string { return reservedPrefix + `Polynet\test-` + rand.Text() }

// TestSystemAccounts has real accounts use the API, each in a process of its own.
func TestSystemAccounts(t *testing.T) {
	if args := filestest.Part(); args != nil {
		part(args)
		return
	}
	a := filestest.NewAccounts(t)
	computer, err := windows.ComputerName()
	if err != nil {
		t.Fatal(err)
	}
	b := &listBackend{}
	path := reservedPath()
	serveSystem(t, path, false, b)
	check := func(who string, token windows.Token, want string) {
		t.Helper()
		if got := filestest.Run(t, token, "TestSystemAccounts", "use", path); got != want {
			t.Errorf("%s, operators %q: %s; want %s", who, b.operators, got, want)
		}
	}
	check("the system", a.System, "yes")
	check("an administrator", a.Elevated, "yes")
	check("an administrator's other programs", a.Limited, "yes")
	name := a.StandardName
	for _, operators := range [][]string{
		nil, {"Users"}, {"INTERACTIVE"}, {"Everyone"}, {computer}, {"no-such-user", `NO-DOMAIN\` + name}, {name + "x"},
	} {
		b.operators = operators
		check("a standard user", a.Standard, "no: "+name)
	}
	for _, operator := range []string{name, strings.ToUpper(name), computer + `\` + name, strings.ToLower(computer) + `\` + name} {
		b.operators = []string{"no-such-user", operator}
		check("an operator", a.Standard, "yes")
	}
	check("an operator who is logged in over the network", a.StandardNetwork, "yes")
	b.operators = nil
	check("a standard user who is logged in over the network", a.StandardNetwork, "no: "+name)
	check("an administrator who is logged in over the network", a.AdminNetwork, "yes")
}

// TestSystemRemote connects by way of the network, although to this computer.
// That does not work with any instance of the pipe: each connection that stays
// open leaves the next one with another instance.
func TestSystemRemote(t *testing.T) {
	if args := filestest.Part(); args != nil {
		part(args)
		return
	}
	a := filestest.NewAccounts(t)
	for _, path := range []string{reservedPath(), testPath(t)} {
		dev := !hasPrefix(path, reservedPrefix)
		serveSystem(t, path, dev, &listBackend{operators: []string{a.StandardName}})
		tokens := map[string]windows.Token{"the system": a.System}
		if !dev {
			tokens["a standard user"], tokens["an administrator"], tokens["an administrator on the network"] = a.Standard, a.Elevated, a.AdminNetwork
		}
		for range 3 {
			for who, token := range tokens {
				if got := filestest.Run(t, token, "TestSystemRemote", "open", path); got != "connected" {
					t.Errorf("%s: %s", who, got)
				}
				for _, computer := range []string{"localhost", "127.0.0.1"} {
					if got := filestest.Run(t, token, "TestSystemRemote", "open", `\\`+computer+`\pipe\`+path[len(pipePrefix):]); got != "not connected" {
						t.Errorf("%s by way of %s: %s", who, computer, got)
					}
				}
			}
			c, err := dial(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
		}
	}
	// The way itself works: this pipe lets other computers in.
	open := testPath(t)
	name, err := windows.UTF16PtrFromString(open)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX, windows.PIPE_TYPE_BYTE, 1, 4096, 4096, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if got := filestest.Run(t, a.System, "TestSystemRemote", "open", `\\localhost\pipe\`+open[len(pipePrefix):]); got != "connected" {
		t.Errorf("a pipe that is open to other computers: %s", got)
	}
}

// TestSystemImpostor: nobody can take the clients of the service, neither before
// it runs nor while it does. In dev mode somebody can be faster, and then a client
// notices.
func TestSystemImpostor(t *testing.T) {
	if args := filestest.Part(); args != nil {
		part(args)
		return
	}
	const denied = "Access is denied."
	a := filestest.NewAccounts(t)
	path := reservedPath()
	try := func(when, path, want string) {
		t.Helper()
		for who, token := range map[string]windows.Token{"a standard user": a.Standard, "an administrator's other programs": a.Limited} {
			if got := filestest.Run(t, token, "TestSystemImpostor", "make", path); got != want {
				t.Errorf("%s makes the pipe %s: %s, want %s", who, when, got, want)
			}
		}
	}
	try("before the service", path, denied)
	serveSystem(t, path, false, &listBackend{})
	try("while the service runs", path, denied)
	if got := filestest.Run(t, a.Standard, "TestSystemImpostor", "generic", path); got != "not connected" {
		t.Errorf("a standard user gets more rights than ours: %s", got)
	}
	if got := outcome(path); got != "yes" {
		t.Errorf("the service: %s", got)
	}

	dev := testPath(t)
	impostor := filestest.Start(t, a.Standard, "TestSystemImpostor", "impostor", dev)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(dev); !errors.Is(err, os.ErrNotExist) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the impostor does not start")
		}
	}
	if _, err := Listen(dev); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Errorf("Listen: %v", err)
	}
	for who, token := range map[string]windows.Token{"the system": a.System, "an administrator": a.Elevated} {
		if got := filestest.Run(t, token, "TestSystemImpostor", "use", dev); !strings.Contains(got, "belongs to another user") {
			t.Errorf("%s at the impostor's: %s", who, got)
		}
	}
	if got := impostor.Wait(); strings.Trim(strings.ReplaceAll(got, "got 0 bytes", ""), "\n") != "" || strings.Count(got, "got") < 2 {
		t.Errorf("the impostor: %s", got)
	}

	// A daemon with --dev is only for its own account.
	dev = testPath(t)
	serveSystem(t, dev, true, &listBackend{})
	for who, token := range map[string]windows.Token{"a standard user": a.Standard, "an administrator": a.Elevated} {
		if got := filestest.Run(t, token, "TestSystemImpostor", "use", dev); got != "not connected" {
			t.Errorf("%s at the system's own daemon: %s", who, got)
		}
	}
	try("of a daemon with --dev", dev, denied)
}

// TestSystemHeld has a standard user keep many connections open.
func TestSystemHeld(t *testing.T) {
	if args := filestest.Part(); args != nil {
		part(args)
		return
	}
	a := filestest.NewAccounts(t)
	path := reservedPath()
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	var open atomic.Int32
	srv := NewServer(&listBackend{}, false, nil)
	srv.ReadHeaderTimeout, srv.ReadTimeout = 0, 0 // they would close them after a while
	srv.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			open.Add(1)
		}
	}
	go srv.Serve(l)
	defer srv.Close()
	holder := filestest.Start(t, a.Standard, "TestSystemHeld", "hold", path)
	for deadline := time.Now().Add(40 * time.Second); open.Load() < 300; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d connections, want 300", open.Load())
		}
	}
	for who, token := range map[string]windows.Token{"the system": a.System, "an administrator's other programs": a.Limited} {
		if got := filestest.Run(t, token, "TestSystemHeld", "use", path); got != "yes" {
			t.Errorf("%s: %s", who, got)
		}
	}
	// A daemon that starts now gets the name, although the clients still have
	// their ends.
	srv.Close()
	serveSystem(t, path, false, &listBackend{})
	if got := filestest.Run(t, a.Limited, "TestSystemHeld", "use", path); got != "yes" {
		t.Errorf("after a restart: %s", got)
	}
	if got := holder.Wait(); got != "held" {
		t.Errorf("the holder: %s", got)
	}
}
