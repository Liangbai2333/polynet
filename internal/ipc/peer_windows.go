package ipc

import (
	"cmp"
	"errors"
	"net"
	"os/user"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// ownID returns the SID of the account that this process runs as.
func ownID() string {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "" // nobody's
	}
	return u.User.Sid.String()
}

// peerOf returns whose program is at the other end of c, as the kernel recorded
// it when the program opened the pipe. That tells all we need: whether the
// account may do everything, and otherwise which account it is.
//
// It fails for a program that does not let us know who it is.
func peerOf(c net.Conn) (peer, error) {
	pipe, ok := c.(*pipeConn)
	if !ok {
		return peer{}, errors.ErrUnsupported
	}
	token, err := clientToken(pipe.handle)
	if err != nil {
		return peer{}, err
	}
	defer token.Close()
	return peerWithToken(token)
}

var impersonateNamedPipeClient = windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient")

// clientToken returns the token of the program at the other end of pipe. The only
// way to get it is to act as that account for a moment. That is up to the thread,
// so it is one that does nothing else meanwhile, and that ends if it cannot go
// back to our own account.
func clientToken(pipe windows.Handle) (token windows.Token, err error) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		if ok, _, e := impersonateNamedPipeClient.Call(uintptr(pipe)); ok == 0 {
			runtime.UnlockOSThread()
			err = e
			return
		}
		// As ourselves: the other account need not have access to its own token.
		err = windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &token)
		if e := windows.RevertToSelf(); e != nil {
			if err == nil {
				token.Close()
			}
			err = e
			return // the goroutine takes the thread with it
		}
		runtime.UnlockOSThread()
	}()
	<-done
	return token, err
}

func peerWithToken(token windows.Token) (peer, error) {
	u, err := token.GetTokenUser()
	if err != nil {
		return peer{}, err
	}
	groups, err := token.GetTokenGroups()
	if err != nil {
		return peer{}, err
	}
	p := peer{id: u.User.Sid.String(), admin: u.User.Sid.IsWellKnown(windows.WinLocalSystemSid)}
	if p.id == "" {
		return peer{}, errors.New("the account has no usable SID")
	}
	for _, g := range groups.AllGroups() {
		// Whatever its attributes are. The programs of an administrator that were
		// not started as administrator have the group only to deny access.
		if g.Sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
			p.admin = true
		}
	}
	return p, nil
}

// lookupPeer has nothing to add to what the token says.
func lookupPeer(p peer, _ bool) (peer, bool) { return p, true }

// isOperator compares accounts, not names: an account has many names, and two
// accounts can have the same name, one on this computer and one in a domain.
func isOperator(p peer, operators []string) bool { return accountIDs.has(operators, p.id) }

// nameOf returns p's name for messages.
func nameOf(p peer) string { return cmp.Or(accountNames.get(p.id), p.id) }

var (
	accountIDs   = &lookups{ask: accountID, wait: 5 * time.Second, keep: 10 * time.Second}
	accountNames = &lookups{ask: accountName, wait: 5 * time.Second, keep: 10 * time.Second}
)

// lookups asks the system about accounts, and remembers the answers. When a
// domain controller has to answer, that can take long or fail. So:
//
//   - There is one question at a time for each key, however many requests wait for
//     the answer. Each question takes a thread, and requests only a goroutine.
//   - A request waits only so long, and then does without the answer.
//   - An answer is used until there is a newer one, also if the system could not
//     answer this time. Without any, the account is not known.
type lookups struct {
	ask  func(key string) (string, error) // "" if there is no such account
	wait time.Duration                    // for an answer
	keep time.Duration                    // before asking again

	mu      sync.Mutex
	answers map[string]*answer
}

type answer struct {
	text  string
	at    time.Time
	asked chan struct{} // nil, or closed when the system has answered
}

// get returns the answer for key, or "".
func (l *lookups) get(key string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	a := l.answers[key]
	if a == nil {
		a = &answer{}
		if l.answers == nil {
			l.answers = make(map[string]*answer)
		}
		l.answers[key] = a
	}
	if a.asked == nil && time.Since(a.at) >= l.keep {
		a.asked = make(chan struct{})
		go l.renew(key, a)
	}
	if asked := a.asked; asked != nil && a.text == "" {
		l.mu.Unlock()
		select {
		case <-asked:
		case <-time.After(l.wait):
		}
		l.mu.Lock()
	}
	return a.text
}

func (l *lookups) renew(key string, a *answer) {
	text, err := l.ask(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err == nil {
		a.text = text
	}
	a.at = time.Now()
	close(a.asked)
	a.asked = nil
}

// has reports whether text is the answer for one of keys. It does not wait for
// the others once it has found it.
func (l *lookups) has(keys []string, text string) bool {
	found := make(chan bool, len(keys))
	for _, key := range keys {
		go func() { found <- l.get(key) == text }()
	}
	for range keys {
		if <-found {
			return true
		}
	}
	return false
}

// accountID returns the SID of the user called name: alice, COMPUTER\alice or
// DOMAIN\alice, in upper or lower case. A group is not a user.
func accountID(name string) (string, error) {
	sid, err := findAccount(name)
	if sid == nil {
		return "", err
	}
	return sid.String(), nil
}

// findAccount returns nil if there is no user called name.
func findAccount(name string) (*windows.SID, error) {
	if name == "" {
		return nil, nil
	}
	sid, _, kind, err := windows.LookupSID("", name)
	if err == windows.ERROR_NONE_MAPPED {
		return nil, nil
	}
	if err != nil || kind != windows.SidTypeUser {
		return nil, err
	}
	return sid, nil
}

// accountName returns the name of the user with this SID, with the domain unless
// that is this computer.
func accountName(id string) (string, error) {
	sid, err := windows.StringToSid(id)
	if err != nil {
		return "", err
	}
	name, domain, _, err := sid.LookupAccount("")
	if err == windows.ERROR_NONE_MAPPED {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if computer, err := windows.ComputerName(); domain != "" && (err != nil || !strings.EqualFold(domain, computer)) {
		name = domain + `\` + name
	}
	return name, nil
}

// lookupAccount keeps the domain of name, if it has one. Then Name means the same
// account later on, and it is the domain as the user knows it.
func lookupAccount(name string) (Account, error) {
	sid, err := findAccount(name)
	if err != nil {
		return Account{}, err
	}
	if sid == nil {
		return Account{}, user.UnknownUserError(name)
	}
	short, _, _, err := sid.LookupAccount("")
	if err != nil {
		return Account{}, err
	}
	groups, err := (&user.User{Uid: sid.String()}).GroupIds()
	if err != nil {
		return Account{}, err
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return Account{}, err
	}
	return Account{
		Name:  name[:strings.LastIndexByte(name, '\\')+1] + short,
		Admin: slices.Contains(groups, admins.String()),
	}, nil
}
