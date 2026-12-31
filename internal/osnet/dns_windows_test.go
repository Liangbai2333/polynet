package osnet

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// fakeSystem is a part of the user's own registry that stands in for the
// system's. Nothing in these tests changes the system.
type fakeSystem struct {
	t   *testing.T
	log bytes.Buffer

	rules, policies int // how often Windows was told to read them again
	failure         error
}

func newFakeSystem(t *testing.T) *fakeSystem {
	t.Helper()
	path := `Software\polynet-test-` + rand.Text()
	k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSystem{t: t}
	key, rules, policies := machineKey, reloadRules, reloadPolicies
	machineKey = k
	reloadRules = func() error { s.rules++; return s.failure }
	reloadPolicies = func() error { s.policies++; return s.failure }
	t.Cleanup(func() {
		s.removeAll("")
		machineKey, reloadRules, reloadPolicies = key, rules, policies
		k.Close()
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
			t.Errorf("cannot delete HKCU\\%s: %v", path, err)
		}
	})
	s.create(`SOFTWARE\Policies\Microsoft\Windows NT`).Close() // every Windows has it
	// The computer's own suffixes are of no interest.
	s.write(tcpipKey, searchListName, "lan.example,b.example")
	return s
}

// tun returns a TUN that has just been opened.
func (s *fakeSystem) tun() *TUN {
	s.t.Helper()
	tun := &TUN{search: testSearch, logger: slog.New(slog.NewTextHandler(&s.log, nil))}
	if err := tun.openDNS(); err != nil {
		s.t.Fatal(err)
	}
	tun.dns.listening = true
	return tun
}

func (s *fakeSystem) sync(tun *TUN, want ...string) (taken []string) {
	s.t.Helper()
	taken, err := tun.SyncDNS(want)
	if err != nil {
		s.t.Fatalf("SyncDNS(%q): %v", want, err)
	}
	return taken
}

func (s *fakeSystem) create(path string) registry.Key {
	s.t.Helper()
	k, _, err := registry.CreateKey(machineKey, path, registry.ALL_ACCESS)
	if err != nil {
		s.t.Fatalf("create %s: %v", path, err)
	}
	return k
}

func (s *fakeSystem) write(path, name, value string) {
	s.t.Helper()
	k := s.create(path)
	defer k.Close()
	if err := k.SetStringValue(name, value); err != nil {
		s.t.Fatal(err)
	}
}

// addRule adds a rule of another program.
func (s *fakeSystem) addRule(table, id string, names ...string) {
	s.t.Helper()
	k := s.create(table + `\` + id)
	defer k.Close()
	if err := errors.Join(k.SetDWordValue(ruleVersion, 1), k.SetStringsValue(ruleNames, names),
		k.SetStringValue(ruleServers, "192.0.2.1"), k.SetDWordValue(ruleOptions, 8)); err != nil {
		s.t.Fatal(err)
	}
}

// deleteList deletes the search list from the policies.
func (s *fakeSystem) deleteList() {
	s.t.Helper()
	k := s.create(policyKey)
	defer k.Close()
	if err := k.DeleteValue(searchListName); err != nil {
		s.t.Fatal(err)
	}
}

func (s *fakeSystem) remove(path string) {
	s.t.Helper()
	if err := registry.DeleteKey(machineKey, path); err != nil {
		s.t.Fatalf("delete %s: %v", path, err)
	}
}

func (s *fakeSystem) removeAll(path string) {
	k, err := registry.OpenKey(machineKey, path, registry.READ)
	if err != nil {
		return
	}
	names, _ := k.ReadSubKeyNames(0)
	k.Close()
	for _, n := range names {
		s.removeAll(strings.TrimPrefix(path+`\`+n, `\`))
	}
	if path != "" {
		s.remove(path)
	}
}

func (s *fakeSystem) exists(path string) bool {
	k, err := registry.OpenKey(machineKey, path, registry.READ)
	if err == nil {
		k.Close()
	}
	return err == nil
}

// check compares our rules in both places, each like "home a.example", and the
// search list in the policies.
func (s *fakeSystem) check(when, local, policy, list string) {
	s.t.Helper()
	r, err := readDNSRegistry()
	if err != nil {
		s.t.Fatal(err)
	}
	show := func(rules ruleTable) string {
		return strings.Join(slices.Sorted(maps.Keys(covered(s.t, rules))), " ")
	}
	if l, p := show(r.local), show(r.policy); l != local || p != policy || r.policyList != list {
		s.t.Errorf("%s: rules for %q, in the policies for %q, search list %q; want %q, %q, %q", when, l, p, r.policyList, local, policy, list)
	}
}

const (
	testList   = testSearch + ",lan.example,b.example"
	theirRule  = "{11111111-0000-0000-0000-000000000001}"
	theirRule2 = "{99999999-0000-0000-0000-000000000001}"
)

func TestSyncDNSRegistry(t *testing.T) {
	s := newFakeSystem(t)
	tun := s.tun()
	tun.dns.listening = false
	if taken, err := tun.SyncDNS([]string{"home"}); err == nil || taken != nil {
		t.Errorf("before ListenDNS: %q, %v", taken, err)
	}
	s.check("before ListenDNS", "", "", "")
	if taken, err := tun.SyncDNS(nil); err != nil || taken != nil {
		t.Errorf("no domains before ListenDNS: %q, %v", taken, err)
	}
	tun.dns.listening = true

	told := func(when string, rules, policies int) {
		t.Helper()
		if s.rules != rules || s.policies != policies {
			t.Errorf("%s: told Windows about the rules %d times and about the policies %d times, want %d and %d", when, s.rules, s.policies, rules, policies)
		}
		s.rules, s.policies = 0, 0
	}
	s.rules, s.policies = 0, 0
	s.sync(tun, "home", "corp")
	s.check("two domains", "corp home "+testSearch, "", testList)
	told("two domains", 1, 1)
	if s.exists(policyRules) {
		t.Error("made a table in the policies, which makes Windows ignore the local rules")
	}
	s.sync(tun, "corp", "home")
	told("the same again", 0, 1) // Windows may have missed it
	s.sync(tun, "corp", "home")
	told("the same a third time", 0, 0)
	s.sync(tun, "home", "a.example")
	s.check("other domains", "a.example home "+testSearch, "", testList)
	told("other domains", 1, 0)
	s.write(tcpipKey, searchListName, "")
	s.write(tcpipKey, searchListName, "c.example")
	s.sync(tun, "home", "a.example")
	s.check("another list of the user", "a.example home "+testSearch, "", testSearch+",c.example")
	told("another list of the user", 0, 1)
	s.sync(tun, "home", "a.example")
	told("the same again", 0, 1)

	if taken, err := tun.SyncDNS([]string{"home", "bad name"}); err == nil || taken != nil {
		t.Errorf("an invalid domain: %q, %v", taken, err)
	}
	s.check("an invalid domain", "home "+testSearch, "", testSearch+",c.example")

	// A restart of the computer removes the rules, but not the keys around them.
	for _, tt := range []struct {
		key      string
		volatile bool
	}{{localRules, false}, {localRules + `\` + ownRuleID(0), true}, {policyKey, false}} {
		k, _, err := registry.CreateKey(machineKey, tt.key+`\x`, registry.READ)
		if err == nil {
			k.Close()
			s.remove(tt.key + `\x`)
		}
		const childMustBeVolatile = syscall.Errno(1021)
		if tt.volatile != errors.Is(err, childMustBeVolatile) || !tt.volatile && err != nil {
			t.Errorf("a lasting key in %s: %v, want an error: %v", tt.key, err, tt.volatile)
		}
	}

	s.rules, s.policies = 0, 0
	s.sync(tun)
	s.check("no domains", "", "", "")
	told("no domains", 1, 1)
	if s.exists(policyKey) || !s.exists(localRules) {
		t.Errorf("the key of the policies is there: %v, of the local rules: %v", s.exists(policyKey), s.exists(localRules))
	}
	if r, _ := readDNSRegistry(); r.userList != "c.example" {
		t.Errorf("the user's list is %q now", r.userList)
	}

	many := slices.Sorted(maps.Keys(numbered(0, 120)))
	s.sync(tun, many...)
	s.check("many domains", strings.Join(append(many, testSearch), " "), "", testSearch+",c.example")
	if err := tun.closeDNS(); err != nil {
		t.Error(err)
	}
	s.check("closed", "", "", "")
}

func TestSyncDNSOthersRules(t *testing.T) {
	s := newFakeSystem(t)
	s.addRule(localRules, theirRule, ".Tail0000.ts.net", ".")
	tun := s.tun()
	if taken := s.sync(tun, "home", "tail0000.ts.net"); !slices.Equal(taken, []string{"tail0000.ts.net"}) {
		t.Errorf("taken = %q", taken)
	}
	s.check("one is taken", "home "+testSearch, "", testList)

	// Somebody takes one that we have, and our own search domain.
	s.addRule(localRules, theirRule2, ".home", "."+testSearch)
	if taken := s.sync(tun, "home", "tail0000.ts.net"); !slices.Equal(taken, []string{"home", "tail0000.ts.net"}) {
		t.Errorf("taken = %q", taken)
	}
	s.check("all are taken", "", "", testList)

	s.remove(localRules + `\` + theirRule)
	if taken := s.sync(tun, "home", "tail0000.ts.net"); !slices.Equal(taken, []string{"home"}) {
		t.Errorf("taken = %q", taken)
	}
	s.check("one is free again", "tail0000.ts.net", "", testList)
	if err := tun.closeDNS(); err != nil {
		t.Error(err)
	}
	s.check("closed", "", "", "")
	if r, _ := readDNSRegistry(); len(r.local) != 1 || r.local[theirRule2].servers != "192.0.2.1" {
		t.Errorf("rules of others: %+v", r.local)
	}
}

// TestSyncDNSPolicyRules checks what happens where group policies have rules,
// so that Windows ignores the local ones.
func TestSyncDNSPolicyRules(t *testing.T) {
	s := newFakeSystem(t)
	s.create(policyRules).Close()
	tun := s.tun()
	if s.exists(policyRules) || s.policies != 1 {
		t.Errorf("an empty table is still there: %v; told Windows %d times", s.exists(policyRules), s.policies)
	}
	s.sync(tun, "home")
	s.check("no policies", "home "+testSearch, "", testList)

	s.addRule(policyRules, theirRule, ".corp.example")
	if taken := s.sync(tun, "home", "corp.example"); !slices.Equal(taken, []string{"corp.example"}) {
		t.Errorf("taken = %q", taken)
	}
	s.check("with a policy", "home "+testSearch, "home "+testSearch, testList)
	s.sync(tun, "home")
	s.policies = 0
	s.sync(tun, "home", "lab")
	s.check("another domain", "home lab "+testSearch, "home lab "+testSearch, testList)
	if s.policies != 1 {
		t.Errorf("told Windows %d times about the policies", s.policies)
	}

	s.remove(policyRules + `\` + theirRule)
	s.sync(tun, "home")
	s.check("without the policy again", "home "+testSearch, "", testList)
	if s.exists(policyRules) {
		t.Error("the empty table is still there")
	}

	// Values make it a table that somebody uses.
	s.write(policyRules, "x", "y")
	s.sync(tun, "home")
	s.check("a table without rules", "home "+testSearch, "home "+testSearch, testList)
	s.addRule(policyRules, theirRule, ".corp.example")
	if err := tun.closeDNS(); err != nil {
		t.Error(err)
	}
	s.check("closed", "", "", "")
	if r, _ := readDNSRegistry(); len(r.policy) != 1 || !r.policyValues {
		t.Errorf("the policy's table: %+v", r.policy)
	}
}

// TestSyncDNSPolicyList checks that a search list from group policies stays.
func TestSyncDNSPolicyList(t *testing.T) {
	s := newFakeSystem(t)
	tun := s.tun()
	s.sync(tun, "home")
	s.check("no policy", "home "+testSearch, "", testList)
	for range 2 {
		s.write(policyKey, searchListName, "corp.example,lan")
		s.sync(tun, "home")
		s.sync(tun, "home", "lab")
		s.check("a policy", "home lab "+testSearch, "", "corp.example,lan")
		if n := strings.Count(s.log.String(), "corp.example,lan"); n != 1 {
			t.Errorf("%d warnings: %s", n, s.log.String())
		}
		s.log.Reset()

		s.deleteList()
		s.sync(tun, "home", "lab")
		s.check("no policy again", "home lab "+testSearch, "", testList)
	}
	s.write(policyKey, searchListName, "corp.example,lan")
	if err := tun.closeDNS(); err != nil {
		t.Error(err)
	}
	s.check("closed", "", "", "corp.example,lan")

	// Another value in the same key.
	s = newFakeSystem(t)
	s.write(policyKey, "EnableMulticast", "0")
	tun = s.tun()
	s.sync(tun, "home")
	s.sync(tun)
	if !s.exists(policyKey) {
		t.Error("deleted a key with other policies")
	}
}

// TestSyncDNSTellsAgain checks that Windows hears of a change in the end, even
// if there is nothing more to write.
func TestSyncDNSTellsAgain(t *testing.T) {
	s := newFakeSystem(t)
	tun := s.tun()
	s.failure = errors.New("busy")
	for range 2 {
		if _, err := tun.SyncDNS([]string{"home"}); !errors.Is(err, s.failure) {
			t.Fatalf("SyncDNS = %v", err)
		}
	}
	s.failure, s.rules, s.policies = nil, 0, 0
	s.sync(tun, "home")
	if s.rules != 1 || s.policies != 1 {
		t.Errorf("told Windows about the rules %d times and about the policies %d times", s.rules, s.policies)
	}
	s.check("in the end", "home "+testSearch, "", testList)
	for range 3 {
		s.sync(tun, "home")
	}
	if s.rules != 1 || s.policies != 2 {
		t.Errorf("then told Windows about the rules %d times and about the policies %d times", s.rules, s.policies)
	}
}

// TestCleanDNS checks what the next daemon and the uninstaller do after a
// daemon was killed.
func TestCleanDNS(t *testing.T) {
	for _, tt := range []struct {
		name     string
		clean    func() error
		policies int
	}{
		{"the next daemon", func() error { return (&TUN{search: testSearch}).openDNS() }, 1},
		{"the uninstaller", func() error { return CleanDNS(testSearch) }, 2}, // nothing comes after it
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newFakeSystem(t)
			s.addRule(localRules, theirRule, ".corp")
			s.addRule(policyRules, theirRule2, ".corp.example")
			s.sync(s.tun(), slices.Collect(maps.Keys(numbered(0, 70)))...)
			if r, _ := readDNSRegistry(); len(r.local) != 3 || len(r.policy) != 3 || !ownSearchList(r.policyList, testSearch) {
				t.Fatalf("before: %d and %d rules, search list %q", len(r.local), len(r.policy), r.policyList)
			}
			s.rules, s.policies = 0, 0
			for range 2 {
				if err := tt.clean(); err != nil {
					t.Fatal(err)
				}
				s.check("cleaned", "", "", "")
			}
			if r, _ := readDNSRegistry(); len(r.local) != 1 || len(r.policy) != 1 || r.userList != "lan.example,b.example" {
				t.Errorf("others have %+v and %+v, the user has %q", r.local, r.policy, r.userList)
			}
			// The last daemon may have ended before it told Windows about its last
			// change of the rules.
			if s.rules != 2 || s.policies != tt.policies {
				t.Errorf("told Windows about the rules %d times and about the policies %d times, want 2 and %d", s.rules, s.policies, tt.policies)
			}
		})
	}
}

func TestCloseDNSWithoutOpen(t *testing.T) {
	s := newFakeSystem(t)
	s.sync(s.tun(), "home")
	if err := new(TUN).closeDNS(); err != nil {
		t.Error(err)
	}
	s.check("another daemon's settings", "home "+testSearch, "", testList)
}

// TestReadSearchSettings reads this computer's real settings.
func TestReadSearchSettings(t *testing.T) {
	s, err := readSearchSettings("")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.adapters) == 0 { // there is always the loopback one
		t.Error("no interfaces")
	}
}

// changes counts what a watch reports.
type changes chan string

// expect waits for a report, or makes sure that there is none.
func (c changes) expect(t *testing.T, what string, want bool) {
	t.Helper()
	wait := 2 * time.Second
	if !want {
		wait = 150 * time.Millisecond
	}
	select {
	case got := <-c:
		if !want {
			t.Errorf("%s: reported %q", what, got)
		}
	case <-time.After(wait):
		if want {
			t.Errorf("%s: not reported", what)
		}
	}
	// Its other parts.
	for settled := time.After(100 * time.Millisecond); ; {
		select {
		case <-c:
		case <-settled:
			return
		}
	}
}

func TestWatchDNS(t *testing.T) {
	s := newFakeSystem(t)
	const iface = interfacesKey + `\{22222222-0000-0000-0000-000000000001}`
	s.write(iface, "DhcpNameServer", "192.0.2.53")
	tun := s.tun()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := make(changes, 100)
	started, ended := make(chan struct{}), make(chan error, 1)
	go func() { ended <- tun.watchDNS(ctx, func() { close(started) }, func(what string) { c <- what }) }()
	select {
	case <-started:
	case err := <-ended:
		t.Fatal(err)
	}

	for _, tt := range []struct {
		what   string
		change func()
		want   bool
	}{
		{"our own first change", func() { s.sync(tun, "home", "corp") }, false},
		{"our own second change", func() { s.sync(tun, "home") }, false},
		{"another program's rule", func() { s.addRule(localRules, theirRule, ".lab") }, true},
		{"a policy", func() { s.addRule(policyRules, theirRule, ".corp.example") }, true},
		{"our own rules in the policies", func() { s.sync(tun, "home") }, false},
		{"a search list beside the policy", func() { s.write(policyKey, searchListName, "corp.example") }, true},
		{"we leave it alone", func() { s.sync(tun, "home") }, false},
		{"it goes", func() { s.deleteList() }, true},
		{"ours is back", func() { s.sync(tun, "home") }, false},
		{"another program's rule changes", func() { s.addRule(policyRules, theirRule, ".corp.example", ".home") }, true},
		{"the policy goes", func() { s.remove(policyRules + `\` + theirRule) }, true},
		{"we follow", func() { s.sync(tun, "home") }, false},
		{"our rule goes", func() { s.remove(localRules + `\` + ownRuleID(0)) }, true},
		{"we put it back", func() { s.sync(tun, "home") }, false},
		{"another search list", func() { s.write(policyKey, searchListName, "corp.example") }, true},
		{"we leave it alone", func() { s.sync(tun, "home") }, false},
		{"the same DNS server again", func() { s.write(iface, "DhcpNameServer", "192.0.2.53") }, false},
		{"another DNS server", func() { s.write(iface, "DhcpNameServer", "192.0.2.54") }, true},
		{"something else in an interface", func() { s.write(iface, "LeaseObtainedTime", "1") }, false},
		{"a new interface without settings", func() { s.create(iface + "2").Close() }, false},
		{"its suffix", func() { s.write(iface+"2", "Domain", "vpn.example") }, true},
		{"the user's list", func() { s.write(tcpipKey, searchListName, "c.example") }, true},
		{"our last change", func() { s.sync(tun) }, false},
		{"another program's rule goes", func() { s.remove(localRules + `\` + theirRule) }, true},
	} {
		tt.change()
		c.expect(t, tt.what, tt.want)
	}
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("watchDNS = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("watchDNS goes on")
	}
}

// TestWatchDNSBursts checks that a change is reported right after others in
// other keys, while the watch begins again.
func TestWatchDNSBursts(t *testing.T) {
	s := newFakeSystem(t)
	tun := s.tun()
	ctx, cancel := context.WithCancel(t.Context())
	c := make(chan string, 1000)
	started, ended := make(chan struct{}), make(chan error, 1)
	go func() { ended <- tun.watchDNS(ctx, func() { close(started) }, func(what string) { c <- what }) }()
	defer func() { <-ended }()
	defer cancel()
	<-started
	for i := range 100 {
		s.sync(tun, "home", "corp")
		s.sync(tun, "home")
		for _, step := range []struct {
			what   string
			change func()
		}{
			{"a rule", func() { s.addRule(localRules, theirRule, ".lab") }},
			{"a policy", func() { s.addRule(policyRules, theirRule, ".corp.example") }},
			{"a list", func() { s.write(policyKey, searchListName, "corp.example") }},
			{"no list", func() { s.deleteList() }},
			{"no policy", func() { s.remove(policyRules + `\` + theirRule) }},
			{"no rule", func() { s.remove(localRules + `\` + theirRule) }},
		} {
			for len(c) > 0 {
				<-c
			}
			step.change()
			select {
			case <-c:
			case <-time.After(2 * time.Second):
				t.Fatalf("round %d: %s: not reported", i, step.what)
			}
			s.sync(tun, "home")
			time.Sleep(time.Duration(i%9) * 100 * time.Microsecond)
		}
		s.sync(tun)
	}
}

func TestWatchDNSCanceled(t *testing.T) {
	newFakeSystem(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := new(TUN).watchDNS(ctx, func() {}, func(string) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("watchDNS = %v", err)
	}
}

func listenWith(option int) net.ListenConfig {
	return net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) (err error) {
		c.Control(func(fd uintptr) {
			if option != 0 {
				err = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, option, 1)
			}
		})
		return err
	}}
}

// freeAddr returns an address of this computer with a port that is free for
// both UDP and TCP.
func freeAddr(t *testing.T) string {
	t.Helper()
	for range 20 {
		udp, tcp, err := listenExclusive("127.53.0.2:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := udp.LocalAddr().String()
		udp.Close()
		tcp.Close()
		if udp, tcp, err = listenExclusive(addr); err == nil {
			udp.Close()
			tcp.Close()
			return addr
		}
	}
	t.Fatal("no free port")
	return ""
}

// TestListenExclusive checks that nobody else can listen where we do, and what
// it says if somebody already does.
func TestListenExclusive(t *testing.T) {
	addr := freeAddr(t)
	udp, tcp, err := listenExclusive(addr)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []syscall.Conn{udp.(*net.UDPConn), tcp.(*net.TCPListener)} {
		raw, err := c.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		raw.Control(func(fd uintptr) {
			if v, err := windows.GetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, ^windows.SO_REUSEADDR); v != 1 {
				t.Errorf("SO_EXCLUSIVEADDRUSE of a %T is %d, %v", c, v, err)
			}
		})
	}
	for name, option := range map[string]int{"plain": 0, "SO_REUSEADDR": windows.SO_REUSEADDR, "exclusive": ^windows.SO_REUSEADDR} {
		lc := listenWith(option)
		if pc, err := lc.ListenPacket(t.Context(), "udp4", addr); err == nil {
			pc.Close()
			t.Errorf("another UDP socket at our address, %s", name)
		}
		if l, err := lc.Listen(t.Context(), "tcp4", addr); err == nil {
			l.Close()
			t.Errorf("another TCP socket at our address, %s", name)
		}
	}
	udp.Close()
	tcp.Close()

	// Not at all addresses, which TestSystemPortInUse does: the firewall would
	// ask the user about this program, and keep a rule for it.
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := listenExclusive(addr); err == nil || !strings.HasPrefix(err.Error(), "another program uses this address: ") {
		t.Errorf("beside another UDP socket: %v", err)
	}
	pc.Close()
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := listenExclusive(addr); err == nil || !strings.HasPrefix(err.Error(), filepath.Base(os.Args[0])+" uses this address: ") {
		t.Errorf("beside our own TCP socket: %v", err)
	}
	l.Close()
	// Whatever failed has left nothing.
	udp, tcp, err = listenExclusive(addr)
	if err != nil {
		t.Fatal(err)
	}
	udp.Close()
	tcp.Close()
}

// TestNotice has a call to Windows that does not return, as while it shuts down.
func TestNotice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failure := errors.New("denied")
		var err error
		hang := make(chan struct{})
		calls := 0
		n := &notice{given: make(chan struct{}, 1), give: func() error {
			calls++
			<-hang
			return err
		}}
		start := time.Now()
		for i := range 3 {
			if got := n.wait(); got != errNoAnswer {
				t.Errorf("call %d: %v, want %v", i+1, got, errNoAnswer)
			}
		}
		// Only the first one waits, and only it has begun a call.
		if took := time.Since(start); took != noticeTimeout || calls != 1 {
			t.Errorf("took %v, with %d calls that do not return; want %v and one", took, calls, noticeTimeout)
		}
		close(hang)
		synctest.Wait()
		for _, err = range []error{nil, failure} {
			if got := n.wait(); got != err {
				t.Errorf("after that: %v, want %v", got, err)
			}
		}
		if calls != 3 {
			t.Errorf("%d calls, want 3", calls)
		}
	})
}

// TestSyncDNSNoAnswer has Windows not answer about the policies. The settings are
// right all the same, and it hears of them the next time.
func TestSyncDNSNoAnswer(t *testing.T) {
	s := newFakeSystem(t)
	tun := s.tun()
	s.failure = errNoAnswer
	reloadRules = func() error { return nil }
	s.sync(tun, "home")
	s.check("without an answer", "home "+testSearch, "", testList)
	if tun.dns.pending.policies == 0 {
		t.Error("Windows is not told again")
	}
	s.failure = nil
	told := s.policies
	for range 3 {
		s.sync(tun, "home")
	}
	if got := s.policies - told; got != 2 || tun.dns.pending.policies != 0 {
		t.Errorf("told %d times after that, %d are left; want 2 and none", got, tun.dns.pending.policies)
	}
	if err := tun.closeDNS(); err != nil {
		t.Error(err)
	}
}

// holdAt has ListenDNS and HoldDNS use a free port.
func holdAt(t *testing.T) string {
	t.Helper()
	old := listenAddr
	listenAddr = netip.AddrPortFrom(old.Addr(), netip.MustParseAddrPort(freeAddr(t)).Port())
	t.Cleanup(func() {
		ReleaseDNS()
		listenAddr = old
	})
	return listenAddr.String()
}

// TestHoldDNS has the address before there is a TUN, which then takes it over.
func TestHoldDNS(t *testing.T) {
	addr := holdAt(t)
	s := newFakeSystem(t)
	s.sync(s.tun(), "home") // of a daemon that was killed
	rules := s.rules
	if err := HoldDNS(testSearch); err != nil {
		t.Fatal(err)
	}
	// The queries wait, so the rules stay until the TUN is there.
	s.check("while it holds the address", "home "+testSearch, "", testList)
	if s.rules != rules {
		t.Error("told Windows about rules that are the same")
	}
	taken := func() bool {
		udp, tcp, err := listenExclusive(addr)
		if err == nil {
			udp.Close()
			tcp.Close()
		}
		return err != nil
	}
	if !taken() {
		t.Fatal("somebody else can listen there")
	}
	client, err := net.Dial("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Write([]byte("early")); err != nil {
		t.Fatal(err)
	}

	tun := s.tun()
	udp, tcp, err := tun.ListenDNS()
	if err != nil {
		t.Fatal(err)
	}
	ReleaseDNS() // OpenTUN does not, but it would do no harm
	b := make([]byte, 100)
	udp.SetReadDeadline(time.Now().Add(5 * time.Second))
	if n, _, err := udp.ReadFrom(b); string(b[:n]) != "early" || err != nil {
		t.Errorf("the query from before was %q, %v", b[:n], err)
	}
	if conn, err := net.Dial("tcp4", addr); err != nil {
		t.Errorf("over TCP: %v", err)
	} else {
		conn.Close()
	}
	// Somebody listens already, so these are no others.
	if _, _, err := tun.ListenDNS(); err == nil {
		t.Error("listening twice")
	}
	udp.Close()
	tcp.Close()
	udp, tcp, err = tun.ListenDNS() // after the DNS server broke down
	if err != nil {
		t.Fatal(err)
	}
	udp.Close()
	tcp.Close()

	// Without a TUN, and with one that nobody asks to listen.
	for name, release := range map[string]func(){"ReleaseDNS": ReleaseDNS, "Close": func() { s.tun().closeDNS() }} {
		if err := HoldDNS(testSearch); err != nil {
			t.Fatal(err)
		}
		release()
		if taken() {
			t.Errorf("after %s, the address is still taken", name)
		}
	}
}

// TestHoldDNSTaken has another user listen before the daemon is back.
func TestHoldDNSTaken(t *testing.T) {
	addr := holdAt(t)
	s := newFakeSystem(t)
	s.sync(s.tun(), "home")
	other, err := net.ListenPacket("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	s.rules = 0
	if err := HoldDNS(testSearch); err == nil || !strings.Contains(err.Error(), "another program uses this address") {
		t.Errorf("error %v", err)
	}
	s.check("with somebody else there", "", "", "")
	if s.rules != 1 {
		t.Errorf("told Windows %d times that the rules are gone, want once", s.rules)
	}
	other.Close()
	udp, tcp, err := s.tun().ListenDNS() // when the core tries again
	if err != nil {
		t.Fatal(err)
	}
	udp.Close()
	tcp.Close()
}
