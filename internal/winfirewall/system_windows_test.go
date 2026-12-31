//go:build systest

package winfirewall

import (
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// Run only in a disposable Windows VM. These tests change the firewall.
func TestSystemRules(t *testing.T) {
	if os.Getenv("POLYNET_SYSTEST") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires POLYNET_SYSTEST=1 and an administrator in a disposable VM")
	}
	const name = `Polynet's "test" rule`
	t.Cleanup(func() {
		if err := Remove(name); err != nil {
			t.Error(err)
		}
	})
	check := func(when string, want ...string) {
		t.Helper()
		if got := rules(t, name); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: rules %q, want %q", when, got, want)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Remove(name))
	check("at first")
	must(Add(Rule{Name: name, Description: "for a program", Program: `C:\Program Files\pn\x.exe`}))
	program := `Inbound Allow True Any | for a program | C:\Program Files\pn\x.exe | Any | Any`
	check("for a program", program)
	must(Add(Rule{Name: name, Description: "for a program", Program: `C:\Program Files\pn\x.exe`}))
	check("for a program again", program)
	must(Add(Rule{Name: name, LocalAddr: netip.MustParseAddr("198.19.0.1")}))
	check("for an address instead", "Inbound Allow True Any |  | Any | 198.19.0.1 | Any")

	// Several with the same name, as another program could make them.
	for range 2 {
		out, err := exec.Command("netsh.exe", "advfirewall", "firewall", "add", "rule", "name=Polynet twice", "dir=in", "action=allow", "localip=198.19.0.2").CombinedOutput()
		if err != nil {
			t.Fatalf("netsh: %v: %s", err, out)
		}
	}
	if got := rules(t, "Polynet twice"); len(got) != 2 {
		t.Fatalf("rules %q, want 2", got)
	}
	must(Remove("Polynet twice"))
	if got := rules(t, "Polynet twice"); len(got) != 0 {
		t.Errorf("rules %q are left", got)
	}
	must(Remove(name))
	check("removed")
	must(Remove(name)) // not an error
}

// TestSystemUnblock has the rules that Windows adds when a user does not allow a
// program, and others that look like them.
func TestSystemUnblock(t *testing.T) {
	if os.Getenv("POLYNET_SYSTEST") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires POLYNET_SYSTEST=1 and an administrator in a disposable VM")
	}
	const program, other = `C:\Program Files\pn\x.exe`, `C:\Program Files\pn\other.exe`
	add := func(name string, args ...string) {
		t.Helper()
		args = append([]string{"advfirewall", "firewall", "add", "rule", "name=" + name, "dir=in"}, args...)
		if out, err := exec.Command("netsh.exe", args...).CombinedOutput(); err != nil {
			t.Fatalf("netsh: %v: %s", err, out)
		}
	}
	const name = "polynet-test.exe" // Windows gives them the name of the program
	t.Cleanup(func() {
		if err := Remove(name); err != nil {
			t.Error(err)
		}
	})
	add(name, "action=block", "protocol=tcp", "program="+strings.ToUpper(program))
	add(name, "action=block", "protocol=udp", "program="+program)
	add(name, "action=block", "program="+program)
	add(name, "action=block", "protocol=tcp", "program="+other)
	add(name, "action=block", "protocol=tcp", "localport=22", "program="+program)
	add(name, "action=block", "remoteip=192.0.2.0/24", "program="+program)
	add(name, "action=allow", "protocol=udp", "program="+program)
	for range 2 { // the second time, there is nothing to do
		if err := Unblock(program); err != nil {
			t.Fatal(err)
		}
		got := rules(t, name)
		slices.Sort(got)
		want := []string{
			`Inbound Allow True Any |  | C:\Program Files\pn\x.exe | Any | UDP`,
			`Inbound Block True Any |  | C:\Program Files\pn\other.exe | Any | TCP`,
			`Inbound Block True Any |  | C:\Program Files\pn\x.exe | Any | Any`,
			`Inbound Block True Any |  | C:\Program Files\pn\x.exe | Any | TCP`,
		}
		if !slices.Equal(got, want) {
			t.Errorf("rules\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}

// rules asks PowerShell for the rules with this name.
func rules(t *testing.T, name string) []string {
	t.Helper()
	script := strings.ReplaceAll(`$ProgressPreference = 'SilentlyContinue'
Get-NetFirewallRule | ? DisplayName -ceq 'NAME' | % {
	$a = $_ | Get-NetFirewallAddressFilter; $p = $_ | Get-NetFirewallPortFilter
	"{0} {1} {2} {3} | {4} | {5} | {6} | {7}" -f $_.Direction, $_.Action, $_.Enabled, $_.Profile, $_.Description, ($_ | Get-NetFirewallApplicationFilter).Program, $a.LocalAddress, $p.Protocol
}`, "NAME", strings.ReplaceAll(name, "'", "''"))
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "-")
	cmd.Stdin = strings.NewReader(script + "\n\n")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("PowerShell: %v: %s", err, out)
	}
	return strings.FieldsFunc(strings.TrimSpace(string(out)), func(c rune) bool { return c == '\n' || c == '\r' })
}
