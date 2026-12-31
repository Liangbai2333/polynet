//go:build unix

package ipc

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"slices"
	"strconv"
)

// ownID returns the user ID of this process.
func ownID() string { return strconv.Itoa(os.Geteuid()) }

// peerOf returns the user ID of the process at the other end of c, as the kernel
// recorded it.
func peerOf(c net.Conn) (peer, error) {
	conn, ok := c.(*net.UnixConn)
	if !ok {
		return peer{}, errors.ErrUnsupported
	}
	raw, err := conn.SyscallConn()
	if err != nil {
		return peer{}, err
	}
	var uid uint32
	var credErr error
	err = raw.Control(func(fd uintptr) { uid, credErr = peerUID(int(fd)) })
	return peerWithID(uid), errors.Join(err, credErr)
}

func peerWithID(uid uint32) peer {
	return peer{id: strconv.FormatUint(uint64(uid), 10), admin: uid == 0}
}

func isOperator(p peer, operators []string) bool {
	return p.name != "" && slices.Contains(operators, p.name)
}

// nameOf returns p's name for messages.
func nameOf(p peer) string { return cmp.Or(p.name, p.id) }

type peerDirectory struct {
	lookupName  func(string) (*user.User, error)
	lookupID    func(string) (*user.User, error)
	groupIDs    func(*user.User) ([]string, error)
	lookupGroup func(string) (*user.Group, error)
}

// On Darwin os/user calls libSystem's getgrouplist even without cgo.
// LOCAL_PEERCRED alone can truncate the caller's groups at 16.
var systemDirectory = peerDirectory{
	lookupName:  user.Lookup,
	lookupID:    user.LookupId,
	groupIDs:    (*user.User).GroupIds,
	lookupGroup: user.LookupGroup,
}

func lookupPeer(p peer, dev bool) (peer, bool) {
	return systemDirectory.lookup(p, dev)
}

// lookup is find, and reports whether the result is complete. If not, it must
// be retried on the next request.
func (d peerDirectory) lookup(p peer, dev bool) (peer, bool) {
	p, err := d.find(p, dev)
	return p, err == nil
}

// Missing accounts and groups are definitive. Other directory errors
// leave a partial result.
func (d peerDirectory) find(p peer, dev bool) (peer, error) {
	u, err := d.lookupID(p.id)
	if err != nil {
		if _, missing := errors.AsType[user.UnknownUserIdError](err); missing {
			err = nil
		}
		return p, err
	}
	p.name = u.Username
	if dev {
		return p, nil
	}
	ids, err := d.groupIDs(u)
	if err != nil {
		return p, err
	}
	var failed error
	for _, name := range adminGroups {
		g, err := d.lookupGroup(name)
		if err != nil {
			if _, missing := errors.AsType[user.UnknownGroupError](err); !missing {
				failed = err
			}
			continue
		}
		if slices.Contains(ids, g.Gid) {
			p.admin = true
		}
	}
	return p, failed
}

func lookupAccount(name string) (Account, error) { return systemDirectory.account(name) }

func (d peerDirectory) account(name string) (Account, error) {
	u, err := d.lookupName(name)
	if err != nil {
		return Account{}, err
	}
	uid, err := strconv.ParseUint(u.Uid, 10, 32)
	if err != nil {
		return Account{}, err
	}
	p, err := d.find(peerWithID(uint32(uid)), false)
	if err != nil {
		return Account{}, err
	}
	if p.name == "" {
		return Account{}, fmt.Errorf("the system has no name for user ID %d", uid)
	}
	return Account{Name: p.name, Admin: p.admin}, nil
}
