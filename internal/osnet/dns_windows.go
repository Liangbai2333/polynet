package osnet

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"tailscale.com/util/winutil/gp"
)

// Windows sends the queries for our domains to listenAddr because of our rules
// in the Name Resolution Policy Table (NRPT), and it looks for names without a
// dot in our domain because of our search list (ADR-042). Both are in the
// registry, where the rules are gone after a restart of the computer.

// listenAddr is where we answer. The NRPT has no ports, so it must be port 53.
// The user's own DNS server is usually at 127.0.0.1.
var listenAddr = netip.MustParseAddrPort("127.53.0.1:53")

// Tests replace these.
var (
	machineKey     = registry.LOCAL_MACHINE
	reloadRules    = reloadDNSClient
	reloadPolicies = (&notice{give: notifyPolicyChange, given: make(chan struct{}, 1)}).wait
)

// systemDNS is what the TUN keeps about the system's DNS settings.
type systemDNS struct {
	opened    bool // openDNS was called: closeDNS has to clean up
	listening bool // ListenDNS has worked

	// mu is held while the settings change, so that the watcher sees all of our
	// changes or none.
	mu      sync.Mutex
	written ownDNS // what the last change left
	pending struct {
		rules    bool // Windows has to be told about our rules
		policies int  // how many times it has to be told about the policies
	}
	foreignList string // another program's search list that is in our way

	logger *slog.Logger // nil for CleanDNS and HoldDNS
}

// ownDNS is our part of the settings.
type ownDNS struct {
	local, policy ruleTable
	list          string
}

func (o ownDNS) equal(p ownDNS) bool {
	return o.local.equal(p.local) && o.policy.equal(p.policy) && o.list == p.list
}

func (r *dnsRegistry) own(search string) ownDNS {
	o := ownDNS{local: r.local.own(), policy: r.policy.own()}
	if ownSearchList(r.policyList, search) {
		o.list = r.policyList
	}
	return o
}

// CleanDNS removes everything that a daemon has written into the system's DNS
// settings and could not remove itself. search is what it gave to Open. There
// must be no daemon running.
func CleanDNS(search string) error {
	var d systemDNS
	d.pending.rules = true // the last daemon may have ended before it told Windows
	err := d.withdraw(search)
	if d.pending.policies > 0 {
		time.Sleep(reloadTime)
		err = errors.Join(err, d.tell())
	}
	return err
}

// openDNS prepares the interface, which Open has just made: nothing may be left
// of what an earlier daemon set.
func (t *TUN) openDNS() error {
	t.dns.mu.Lock()
	defer t.dns.mu.Unlock()
	t.dns.opened = true
	t.dns.logger = t.logger
	t.dns.pending.rules = true
	return t.dns.withdraw(t.search)
}

func (t *TUN) closeDNS() error {
	ReleaseDNS()
	t.dns.mu.Lock()
	defer t.dns.mu.Unlock()
	if !t.dns.opened {
		return nil
	}
	return t.dns.withdraw(t.search)
}

// SyncDNS makes the system send queries for these domains, and no others, to
// where ListenDNS listens. taken are the domains that another program has a
// rule for. Call it serially, before Close.
//
// If there are any domains, the system also looks for names without a dot in
// the search domain given to Open first, and then where it did before.
func (t *TUN) SyncDNS(input []string) (taken []string, err error) {
	want, invalid := checkedDomains(input)
	t.dns.mu.Lock()
	defer t.dns.mu.Unlock()
	if len(want) == 0 {
		return nil, errors.Join(invalid, t.dns.withdraw(t.search))
	}
	if !t.dns.listening {
		return nil, errors.Join(invalid, errors.New("not listening for DNS queries yet"))
	}
	taken, err = t.dns.sync(want, t.search, t.logger)
	return taken, errors.Join(invalid, err)
}

func (d *systemDNS) sync(want domains, search string, logger *slog.Logger) (taken []string, err error) {
	now, err := readDNSRegistry()
	if err != nil {
		return nil, err
	}
	// Of two rules for the same domain, Windows takes the one with the lower ID.
	others := now.local.others()
	maps.Copy(others, now.policy.others())
	mine := maps.Clone(want)
	if search != "" {
		mine[search] = true
	}
	for domain := range others {
		if mine[domain] {
			delete(mine, domain)
			if domain != search {
				taken = append(taken, domain)
			}
		}
	}
	slices.Sort(taken)

	next := ownDNS{local: now.local.place(mine, listenAddr.Addr().String())}
	if now.policyRules() {
		next.policy = next.local
	}
	var listErr error
	switch {
	case search == "":
	case now.policyList == "" || ownSearchList(now.policyList, search):
		d.foreignList = ""
		var settings searchSettings
		if settings, listErr = readSearchSettings(now.userList); listErr != nil {
			next.list = now.policyList // the rules matter more
			break
		}
		next.list = searchList(search, settings.list())
	case now.policyList != d.foreignList:
		d.foreignList = now.policyList
		logger.Warn("a group policy has the list of domains for names without a dot; such names may not lead to the networks", "list", now.policyList)
	}
	return taken, errors.Join(listErr, d.change(now, next, search))
}

// withdraw removes our part of the settings.
func (d *systemDNS) withdraw(search string) error {
	now, err := readDNSRegistry()
	if err != nil {
		return err
	}
	d.foreignList = ""
	return d.change(now, ownDNS{}, search)
}

// change writes our part of the settings, next, over what there is of it, and
// tells Windows. If a part fails, the rest is done anyway.
func (d *systemDNS) change(now *dnsRegistry, next ownDNS, search string) error {
	var errs []error
	rules := func(err error) {
		d.pending.rules = true
		errs = append(errs, err)
	}
	policies := func(err error) {
		d.pending.policies = 2
		errs = append(errs, err)
	}
	// The names of the networks must not go to another server. So the list,
	// which leads to more of them, comes last and goes first.
	old := now.own(search)
	if old.list != "" && next.list == "" {
		policies(removeSearchList())
	}
	for _, t := range []struct {
		key       string
		now, next ruleTable
		done      func(error)
	}{
		{localRules, now.local, next.local, rules},
		{policyRules, now.policy, next.policy, policies},
	} {
		write, remove := t.now.changes(t.next)
		for _, id := range write {
			t.done(writeRule(t.key, id, t.next[id]))
		}
		for _, id := range remove {
			t.done(removeRule(t.key, id))
		}
	}
	if now.policyKey && !now.policyRules() {
		policies(removeEmptyKey(policyRules))
	}
	if next.list != "" && next.list != old.list {
		policies(writeSearchList(next.list))
	}
	if err := errors.Join(errs...); err != nil {
		// Do not compare with what may not be there.
		d.written = ownDNS{}
		return errors.Join(err, d.tell())
	}
	d.written = next
	return d.tell()
}

// reloadTime is more than Windows takes to read the policies.
const reloadTime = 400 * time.Millisecond

// tell makes Windows read what has changed. It looks at the local rules by
// itself, but misses a change right after another one: in a VM, 28 of 200
// rules stayed in effect after they were deleted. It does not look at policies,
// and even missed 7 of 552 times that it was told about them. So it is told
// again by the next SyncDNS, or by Close.
func (d *systemDNS) tell() error {
	if d.pending.rules {
		if err := reloadRules(); err != nil {
			return fmt.Errorf("tell the DNS client service about its settings: %w", err)
		}
		d.pending.rules = false
	}
	if d.pending.policies > 0 {
		err := reloadPolicies()
		if err == errNoAnswer {
			// It stays pending, for the next time.
			if d.logger != nil {
				d.logger.Debug("Windows does not say that it has told the programs about its policies; it may be shutting down")
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("tell Windows about its policies: %w", err)
		}
		d.pending.policies--
	}
	return nil
}

// noticeTimeout is how long to wait for notifyPolicyChange, which normally takes
// milliseconds. While Windows shuts down, it does not return at all (seen in a VM,
// Windows 11 10.0.26300, in GenerateGPNotification), and the computer would have
// to wait for the daemon until that gives up.
const noticeTimeout = 2 * time.Second

var errNoAnswer = errors.New("no answer from Windows")

// notice is something to tell Windows with a call that may never return.
type notice struct {
	give  func() error
	given chan struct{} // full while a call goes on
}

// wait calls give, and returns its error, or errNoAnswer if that takes longer than
// noticeTimeout. While the last call still goes on, it does not make another one.
func (n *notice) wait() error {
	select {
	case n.given <- struct{}{}:
	default:
		return errNoAnswer
	}
	done := make(chan error, 1)
	go func() {
		err := n.give()
		<-n.given
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(noticeTimeout):
		return errNoAnswer
	}
}

// notifyPolicyChange tells every program that waits for changes of policies, the
// DNS client service among them.
func notifyPolicyChange() error {
	err := gp.NotifyMachinePolicyChange()
	if errors.Is(err, windows.ERROR_INVALID_ACCESS) {
		// Only SYSTEM may do that. An administrator, like whoever runs the
		// uninstaller, can make Windows apply all policies again. In a VM, that
		// took up to 17 seconds, after this had returned.
		err = gp.RefreshMachinePolicy(true)
	}
	return err
}

func reloadDNSClient() error {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(m)
	s, err := windows.OpenService(m, windows.StringToUTF16Ptr("Dnscache"), windows.SERVICE_PAUSE_CONTINUE)
	if err != nil {
		return err
	}
	defer windows.CloseServiceHandle(s)
	var status windows.SERVICE_STATUS
	return windows.ControlService(s, windows.SERVICE_CONTROL_PARAMCHANGE, &status)
}

var procDnsFlushResolverCache = windows.NewLazySystemDLL("dnsapi.dll").NewProc("DnsFlushResolverCache")

// FlushDNS empties the system's cache of answers.
func (t *TUN) FlushDNS() error {
	if err := procDnsFlushResolverCache.Find(); err != nil {
		return err
	}
	if ok, _, err := procDnsFlushResolverCache.Call(); ok == 0 {
		return fmt.Errorf("DnsFlushResolverCache: %w", err)
	}
	return nil
}

// describe returns what the settings of others are, for the watcher.
func (r *dnsRegistry) describe(search string) string {
	var b strings.Builder
	for _, t := range []struct {
		name  string
		rules ruleTable
	}{{"rule", r.local}, {"policy rule", r.policy}} {
		for _, id := range slices.Sorted(maps.Keys(t.rules)) {
			if !isOwnRule(id) {
				fmt.Fprintf(&b, "%s %s %+v\n", t.name, id, t.rules[id])
			}
		}
	}
	list := r.policyList
	if ownSearchList(list, search) {
		list = ""
	}
	fmt.Fprintf(&b, "search lists %q %q\n", list, r.userList)
	for _, id := range slices.Sorted(maps.Keys(r.interfaces)) {
		fmt.Fprintf(&b, "interface %s %q\n", id, r.interfaces[id])
	}
	return b.String()
}
