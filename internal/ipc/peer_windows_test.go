package ipc

import (
	"crypto/rand"
	"errors"
	"os/user"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func testPath(*testing.T) string { return pipePrefix + "polynet-test-" + rand.Text() }

// setAccounts makes these the accounts that there are, by name.
func setAccounts(t *testing.T, ids map[string]string) {
	old := accountIDs
	t.Cleanup(func() { accountIDs = old })
	accountIDs = &lookups{ask: func(name string) (string, error) { return ids[name], nil }, wait: time.Minute, keep: time.Hour}
}

// ownName is what a message calls the account of this process.
func ownName(t *testing.T) string {
	t.Helper()
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	computer, err := windows.ComputerName()
	if err != nil {
		t.Fatal(err)
	}
	if domain, name, _ := strings.Cut(u.Username, `\`); strings.EqualFold(domain, computer) {
		return name
	}
	return u.Username
}

// TestOperatorByID: neither a name that is the same nor one that cannot be looked
// up lets anybody in.
func TestOperatorByID(t *testing.T) {
	setAccounts(t, map[string]string{"alice": "50", `DOMAIN\alice`: "60"})
	for _, tc := range []struct {
		id        string
		operators []string
		want      bool
	}{
		{"50", []string{"alice"}, true},
		{"60", []string{"alice"}, false},
		{"60", []string{"bob", `DOMAIN\alice`}, true},
		{"70", []string{"alice", `DOMAIN\alice`, "bob", "70"}, false},
	} {
		p := peer{id: tc.id, name: "alice"}
		if got := allowed(p, tc.operators, false, ""); got != tc.want {
			t.Errorf("%s with the operators %q: allowed = %t, want %t", tc.id, tc.operators, got, tc.want)
		}
	}
}

// TestLookups: a question that takes long or fails keeps nobody else waiting, is
// not asked twice at the same time, and lets nobody in.
func TestLookups(t *testing.T) {
	answers := map[string]chan string{"slow": make(chan string), "good": make(chan string, 1), "bad": make(chan string)}
	answers["good"] <- "1"
	close(answers["bad"])
	var asked atomic.Int32
	l := &lookups{wait: 50 * time.Millisecond, keep: time.Hour, ask: func(key string) (string, error) {
		if key == "slow" {
			asked.Add(1)
		}
		if text, ok := <-answers[key]; ok {
			return text, nil
		}
		return "2", errors.New("no answer")
	}}
	start := time.Now()
	l.wait = time.Minute
	if !l.has([]string{"slow", "bad", "good"}, "1") {
		t.Error("the one that is known does not count")
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Errorf("finding it took %v", d)
	}
	l.wait = 50 * time.Millisecond
	for range 3 {
		if l.has([]string{"slow", "bad"}, "2") || l.has([]string{"slow", "bad"}, "3") {
			t.Error("somebody is let in without an answer")
		}
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("%d questions at the same time, want 1", n)
	}
	answers["slow"] <- "3"
	l.wait = time.Minute
	if !l.has([]string{"slow"}, "3") {
		t.Error("the answer that came late does not count")
	}
	if n := asked.Load(); n != 1 {
		t.Errorf("asked %d times for what is known, want 1", n)
	}
}

// TestLookupsAgain asks again after a while, and keeps the old answer until there
// is a new one.
func TestLookupsAgain(t *testing.T) {
	type reply struct {
		text string
		err  error
	}
	replies := make(chan reply)
	l := &lookups{wait: time.Minute, ask: func(string) (string, error) {
		r := <-replies
		return r.text, r.err
	}}
	next := func(text string, err error) {
		t.Helper()
		l.get("key") // asks, unless somebody does
		replies <- reply{text, err}
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			l.mu.Lock()
			done := l.answers["key"].asked == nil
			l.mu.Unlock()
			if done {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("the answer is not used")
			}
		}
	}
	go func() { replies <- reply{"1", nil} }()
	if got := l.get("key"); got != "1" {
		t.Fatalf("got %q, want the first answer", got)
	}
	next("wrong", errors.New("no answer"))
	if got := l.get("key"); got != "1" {
		t.Errorf("got %q after a failure, want the answer before", got)
	}
	next("2", nil)
	if got := l.get("key"); got != "2" {
		t.Errorf("got %q, want the new answer", got)
	}
	next("", nil)
	go func() { replies <- reply{"", nil} }()
	if got := l.get("key"); got != "" {
		t.Errorf("got %q for an account that is gone", got)
	}
}

// TestAccounts asks the system.
func TestAccounts(t *testing.T) {
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	name := ownName(t)
	full := u.Username
	domain := full[:strings.IndexByte(full, '\\')+1]
	for _, name := range []string{name, full, strings.ToUpper(full), strings.ToLower(full)} {
		if got, err := accountID(name); err != nil || got != ownID() {
			t.Errorf("accountID(%q) = %q, %v; want %q", name, got, err, ownID())
		}
	}
	if got, err := accountName(ownID()); err != nil || got != name {
		t.Errorf("accountName = %q, %v; want %q", got, err, name)
	}
	const nobody = "S-1-5-21-1-2-3-4"
	if got, err := accountName(nobody); err != nil || got != "" {
		t.Errorf("accountName of nobody = %q, %v", got, err)
	}
	if got := nameOf(peer{id: nobody}); got != nobody {
		t.Errorf("nameOf nobody = %q", got)
	}

	groups, err := u.GroupIds()
	if err != nil {
		t.Fatal(err)
	}
	admin := slices.Contains(groups, "S-1-5-32-544")
	short := name[strings.LastIndexByte(name, '\\')+1:]
	for asked, want := range map[string]string{short: short, strings.ToUpper(short): short, strings.ToLower(domain) + short: strings.ToLower(domain) + short} {
		if got, err := LookupAccount(asked); err != nil || got != (Account{Name: want, Admin: admin}) {
			t.Errorf("LookupAccount(%q) = %+v, %v; want %q, admin %t", asked, got, err, want, admin)
		}
	}

	computer, err := windows.ComputerName()
	if err != nil {
		t.Fatal(err)
	}
	everyone, _, _, err := mustSID(t, windows.WinWorldSid).LookupAccount("")
	if err != nil {
		t.Fatal(err)
	}
	admins, _, _, err := mustSID(t, windows.WinBuiltinAdministratorsSid).LookupAccount("")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"polynet-no-such-account", `no-such-domain\` + short, "", `\`, computer, computer + `\`, admins, everyone} {
		if got, err := accountID(name); err != nil || got != "" {
			t.Errorf("accountID(%q) = %q, %v; want none", name, got, err)
		}
		_, err := LookupAccount(name)
		if _, unknown := errors.AsType[user.UnknownUserError](err); !unknown {
			t.Errorf("LookupAccount(%q): %v", name, err)
		}
	}
}

func mustSID(t *testing.T, known windows.WELL_KNOWN_SID_TYPE) *windows.SID {
	t.Helper()
	sid, err := windows.CreateWellKnownSid(known)
	if err != nil {
		t.Fatal(err)
	}
	return sid
}
