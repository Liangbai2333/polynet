//go:build unix

package ipc

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// testPath returns a short, unused path for a socket.
func testPath(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "pn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "api")
}

// setAccounts is for Windows, which looks up the ID of an operator. Here, the
// names are compared.
func setAccounts(*testing.T, map[string]string) {}

// ownName is what a message calls the account of this process.
func ownName(*testing.T) string {
	id := strconv.Itoa(os.Geteuid())
	if u, err := user.LookupId(id); err == nil {
		return u.Username
	}
	return id
}

func TestLookupPeer(t *testing.T) {
	t.Run("nobody", func(t *testing.T) {
		u, err := user.Lookup("nobody")
		if err != nil {
			t.Skip("nobody unavailable")
		}
		uid, err := strconv.ParseUint(u.Uid, 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		p, _ := lookupPeer(peerWithID(uint32(uid)), false)
		if p.name != u.Username || allowed(p, nil, false, ownID()) {
			t.Fatal("expected nobody to resolve and be denied")
		}
	})
	t.Run("current user", func(t *testing.T) {
		out, err := exec.Command("id", "-Gn").Output()
		if err != nil {
			t.Fatal(err)
		}
		groups := strings.Fields(string(out))
		want := os.Geteuid() == 0
		for _, name := range adminGroups {
			want = want || slices.Contains(groups, name)
		}
		p, _ := lookupPeer(peerWithID(uint32(os.Geteuid())), false)
		if p.admin != want {
			t.Errorf("admin = %t with the groups %v, want %t", p.admin, groups, want)
		}
	})
}

// TestAdminGroups: which groups make an administrator.
func TestAdminGroups(t *testing.T) {
	for _, member := range []string{"admin", "sudo", "wheel", "staff"} {
		d := peerDirectory{
			lookupID:    func(string) (*user.User, error) { return &user.User{Username: "a"}, nil },
			groupIDs:    func(*user.User) ([]string, error) { return []string{"id of " + member}, nil },
			lookupGroup: func(name string) (*user.Group, error) { return &user.Group{Gid: "id of " + name}, nil },
		}
		want := member == "admin" || runtime.GOOS == "linux" && member != "staff"
		if p, complete := d.lookup(peerWithID(51), false); !complete || p.admin != want {
			t.Errorf("a member of %s: admin %t, complete %t; want %t", member, p.admin, complete, want)
		}
	}
}

func TestPeerDirectoryCache(t *testing.T) {
	fault := errors.New("directory unavailable")
	for _, tc := range []struct {
		name              string
		userErr, groupErr error
		wantLookups       int
	}{
		{"missing group", nil, user.UnknownGroupError("admin"), 1},
		{"missing user", user.UnknownUserIdError(51), nil, 1},
		{"group failure", nil, fault, 2},
		{"user failure", fault, nil, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users := 0
			groups := make(map[string]int)
			d := peerDirectory{
				lookupID: func(string) (*user.User, error) {
					users++
					if tc.userErr != nil {
						return nil, tc.userErr
					}
					return &user.User{Username: "op"}, nil
				},
				groupIDs: func(*user.User) ([]string, error) { return []string{"42"}, nil },
				lookupGroup: func(name string) (*user.Group, error) {
					groups[name]++
					return nil, tc.groupErr
				},
			}
			get := cachedPeer(func() (peer, bool) { return d.lookup(peerWithID(51), false) })
			for range 2 {
				p := get()
				if tc.userErr != nil && p.name != "" {
					t.Fatal("unresolved uid must have no username")
				}
				if p.id != "51" || p.admin || allowed(p, nil, false, "0") {
					t.Fatal("unexpected administrator access")
				}
				if allowed(p, []string{"op", "51", ""}, false, "0") != (tc.userErr == nil) {
					t.Fatal("unexpected operator decision")
				}
			}
			if users != tc.wantLookups {
				t.Errorf("user lookups = %d, want %d", users, tc.wantLookups)
			}
			wantGroups := tc.wantLookups
			if tc.userErr != nil {
				wantGroups = 0
			}
			for _, name := range adminGroups {
				if groups[name] != wantGroups {
					t.Errorf("%s lookups = %d, want %d", name, groups[name], wantGroups)
				}
			}
		})
	}
}

// TestAccount looks accounts up by name, and checks that what it says about each
// is what connecting to the API finds for the same user ID.
func TestAccount(t *testing.T) {
	fault := errors.New("directory unavailable")
	group := adminGroups[0]
	names := map[string]string{"root": "0", "admin": "501", "alice": "502", "Alice Example": "502", "lost": "503", "odd": "x", "broken": "504", "groups": "505"}
	ids := map[string]string{"0": "root", "501": "admin", "502": "alice", "505": "groups"}
	d := peerDirectory{
		lookupName: func(name string) (*user.User, error) {
			switch uid, ok := names[name]; {
			case name == "fault":
				return nil, fault
			case ok:
				return &user.User{Uid: uid, Username: name}, nil
			}
			return nil, user.UnknownUserError(name)
		},
		lookupID: func(uid string) (*user.User, error) {
			switch name, ok := ids[uid]; {
			case uid == "504":
				return nil, fault
			case ok:
				return &user.User{Uid: uid, Username: name}, nil
			}
			return nil, user.UnknownUserIdError(503)
		},
		groupIDs: func(u *user.User) ([]string, error) {
			switch u.Username {
			case "admin":
				return []string{"20", "80"}, nil
			case "groups":
				return nil, fault
			}
			return []string{"20"}, nil
		},
		lookupGroup: func(name string) (*user.Group, error) {
			if name == group {
				return &user.Group{Gid: "80"}, nil
			}
			return nil, user.UnknownGroupError(name)
		},
	}
	for name, want := range map[string]Account{
		"root": {Name: "root", Admin: true}, "admin": {Name: "admin", Admin: true},
		"alice": {Name: "alice"}, "Alice Example": {Name: "alice"},
	} {
		got, err := d.account(name)
		if err != nil || got != want {
			t.Errorf("%s: %+v, %v; want %+v", name, got, err, want)
		}
		uid, err := strconv.ParseUint(names[name], 10, 32)
		if err != nil {
			t.Fatal(err)
		}
		p, complete := d.lookup(peerWithID(uint32(uid)), false)
		if !complete || allowed(p, nil, false, "1") != want.Admin || !allowed(p, []string{got.Name}, false, "1") {
			t.Errorf("%s connects as %+v, complete %t", name, p, complete)
		}
	}
	if _, err := d.account("bob"); err != user.UnknownUserError("bob") {
		t.Errorf("no such account: %v", err)
	}
	for _, name := range []string{"fault", "broken", "groups"} {
		if got, err := d.account(name); err != fault || got != (Account{}) {
			t.Errorf("%s: %+v, %v; want the error of the directory", name, got, err)
		}
	}
	for _, name := range []string{"lost", "odd"} {
		got, err := d.account(name)
		if _, unknown := errors.AsType[user.UnknownUserError](err); err == nil || unknown || got != (Account{}) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}

	// A group that cannot be looked up may be the one that counts.
	d.lookupGroup = func(string) (*user.Group, error) { return nil, fault }
	if got, err := d.account("alice"); err != fault || got != (Account{}) {
		t.Errorf("without groups: %+v, %v", got, err)
	}
}

// TestLookupAccount asks the system.
func TestLookupAccount(t *testing.T) {
	me, err := user.LookupId(strconv.Itoa(os.Geteuid()))
	if err != nil {
		t.Skip(err)
	}
	p, _ := lookupPeer(peerWithID(uint32(os.Geteuid())), false)
	want := Account{Name: me.Username, Admin: p.admin}
	if got, err := LookupAccount(me.Username); err != nil || got != want {
		t.Errorf("%+v, %v; want %+v", got, err, want)
	}
	if got, err := LookupAccount("root"); err != nil || got != (Account{Name: "root", Admin: true}) {
		t.Errorf("root: %+v, %v", got, err)
	}
	for _, name := range []string{"polynet-no-such-account", ""} {
		_, err := LookupAccount(name)
		if _, unknown := errors.AsType[user.UnknownUserError](err); !unknown {
			t.Errorf("%q: %v", name, err)
		}
	}
	if runtime.GOOS == "darwin" {
		if got, err := LookupAccount("NOBODY"); err != nil || got != (Account{Name: "nobody"}) {
			t.Errorf("another way to write nobody: %+v, %v", got, err)
		}
	}
}
