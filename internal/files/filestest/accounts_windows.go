//go:build systest

package filestest

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Accounts are real accounts, for tests that ask what each may do. The system
// tests of Windows run as the system, in a virtual machine only: they add two
// users, and remove them again. For example, with a scheduled task:
//
//	$a = New-ScheduledTaskAction cmd '/c set POLYNET_SYSTEST=1&& C:\pn\ipc.exe -test.v -test.run TestSystem > C:\pn\ipc.txt 2>&1'
//	Register-ScheduledTask pn -Action $a -User SYSTEM -RunLevel Highest; Start-ScheduledTask pn
type Accounts struct {
	System   windows.Token // this process
	Elevated windows.Token // an administrator's program that was started as administrator
	Limited  windows.Token // another program of the same administrator
	Standard windows.Token // of a standard user

	// The same two users, logged on as over the network, for example with SSH.
	StandardNetwork, AdminNetwork windows.Token

	StandardName string
}

// NewAccounts skips the test unless it is a system test and runs as the system.
func NewAccounts(t *testing.T) *Accounts {
	t.Helper()
	if os.Getenv("POLYNET_SYSTEST") != "1" || me(t) != "S-1-5-18" {
		t.Skip("set POLYNET_SYSTEST=1 and run this as the system, in a virtual machine")
	}
	a := &Accounts{StandardName: "pn-" + strings.ToLower(rand.Text()[:8])}
	admin, password := "pn-"+strings.ToLower(rand.Text()[:8]), "aB1!"+rand.Text()[:10]
	net := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("net", args...).CombinedOutput(); err != nil {
			t.Fatalf("net %s: %v: %s", args[0], err, out)
		}
	}
	for _, name := range []string{a.StandardName, admin} {
		net("user", name, password, "/add")
		t.Cleanup(func() { net("user", name, "/delete") })
	}
	sid, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		t.Fatal(err)
	}
	administrators, _, _, err := sid.LookupAccount("")
	if err != nil {
		t.Fatal(err)
	}
	net("localgroup", administrators, admin, "/add")

	const interactive, networkCleartext = 2, 8
	a.Standard = logOn(t, a.StandardName, password, interactive)
	a.StandardNetwork = logOn(t, a.StandardName, password, networkCleartext)
	a.AdminNetwork = logOn(t, admin, password, networkCleartext)
	a.Limited = logOn(t, admin, password, interactive)
	if a.Elevated, err = a.Limited.GetLinkedToken(); err != nil {
		t.Fatalf("the administrator's other token, which is there if UAC is on: %v", err)
	}
	t.Cleanup(func() { a.Elevated.Close() })
	return a
}

var logonUser = windows.NewLazySystemDLL("advapi32.dll").NewProc("LogonUserW")

func logOn(t *testing.T, name, password string, kind uintptr) windows.Token {
	t.Helper()
	var strs []uintptr
	for _, s := range []string{name, ".", password} {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			t.Fatal(err)
		}
		strs = append(strs, uintptr(unsafe.Pointer(p)))
	}
	var token windows.Token
	if ok, _, err := logonUser.Call(strs[0], strs[1], strs[2], kind, 0, uintptr(unsafe.Pointer(&token))); ok == 0 {
		t.Fatalf("logging on as %s: %v", name, err)
	}
	t.Cleanup(func() { token.Close() })
	return token
}

// Program is a part of the test that runs in a process of its own.
type Program struct {
	t    *testing.T
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  output
	name string
}

// output is what a program has written so far.
type output struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.text.String()
}

const partEnv = "POLYNET_SYSTEST_PART"

// Start runs the test called name again, in a process that belongs to token, or to
// the system if that is 0. Part returns args there.
func Start(t *testing.T, token windows.Token, name string, args ...string) *Program {
	t.Helper()
	p := &Program{t: t, cmd: exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.timeout=60s"), name: args[0]}
	p.cmd.Env = append(os.Environ(), partEnv+"="+strings.Join(args, "\n"))
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Token: syscall.Token(token)}
	p.cmd.Dir = `C:\`
	p.cmd.Stdout, p.cmd.Stderr = &p.out, &p.out
	var err error
	if p.in, err = p.cmd.StdinPipe(); err == nil {
		err = p.cmd.Start()
	}
	if err != nil {
		t.Fatalf("%s: %v", p.name, err)
	}
	return p
}

// said returns the lines of Say so far.
func (p *Program) said() []string {
	var lines []string
	for line := range strings.Lines(p.out.String()) {
		if text, ok := strings.CutPrefix(line, "said: "); ok {
			lines = append(lines, strings.TrimSpace(text))
		}
	}
	return lines
}

// Await waits until the program has said n lines.
func (p *Program) Await(n int) {
	p.t.Helper()
	for deadline := time.Now().Add(30 * time.Second); len(p.said()) < n; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Fatalf("%s: too slow\n%s", p.name, p.out.String())
		}
	}
}

// Wait closes the standard input of the program and returns what it has said.
func (p *Program) Wait() string {
	p.t.Helper()
	p.in.Close()
	if err := p.cmd.Wait(); err != nil {
		p.t.Errorf("%s: %v\n%s", p.name, err, p.out.String())
	}
	return strings.Join(p.said(), "\n")
}

// Run is Start and Wait.
func Run(t *testing.T, token windows.Token, name string, args ...string) string {
	t.Helper()
	return Start(t, token, name, args...).Wait()
}

// Part returns the arguments of Start in the process that it has started, and nil
// in any other.
func Part() []string {
	if s := os.Getenv(partEnv); s != "" {
		return strings.Split(s, "\n")
	}
	return nil
}

// Say adds a line to what Wait returns.
func Say(format string, args ...any) { fmt.Printf("said: "+format+"\n", args...) }
