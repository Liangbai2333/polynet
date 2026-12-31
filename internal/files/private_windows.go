package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/privilege"
)

// Everybody may make folders in ProgramData, where the installed service has its
// own, and the service writes there as the system. This is what another user could
// do with that, and what privateDir does about it:
//
//   - Make the folder before we do. It would belong to them, and an owner can
//     always change who has access, so changing that ourselves is not enough: such
//     a folder is refused. We make ours with its access list, in one step, so
//     there is no moment in which it is open to others.
//   - Make a link with that name, to a folder that they want changed or filled. A
//     folder is opened without following links, and a link is refused. From then
//     on everything is about the open folder, not about its name.
//   - Put things into a folder that an administrator made by hand, which others
//     can write to like to all of ProgramData: a configuration of their own, or
//     links to what they want overwritten. So the folder is closed first, and then
//     everything in it is looked at. What is not an administrator's, or a link of
//     any kind, is refused.
//
// Once the folder is closed, nobody else can add, rename or delete anything in
// it, nor the folder itself: that takes rights on it, or on ProgramData that only
// administrators have.
//
// What is in a closed folder is not protected by it. A file that was moved there
// still allows what it did before, and Explorer can give an account access for
// good. So each start gives everything in it the folder's access list again.

// access is who may have access.
type access struct {
	sids    []string       // that get it, in SDDL
	trusted []*windows.SID // that may own and open what is in the folder
}

func newAccess(own bool) (access, error) {
	var a access
	for _, known := range []windows.WELL_KNOWN_SID_TYPE{windows.WinLocalSystemSid, windows.WinBuiltinAdministratorsSid} {
		sid, err := windows.CreateWellKnownSid(known)
		if err != nil {
			return a, err
		}
		a.trusted = append(a.trusted, sid)
		if !own {
			a.sids = append(a.sids, sid.String())
		}
	}
	if own {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			return a, err
		}
		a.trusted = append(a.trusted, user.User.Sid)
		a.sids = []string{user.User.Sid.String()}
	}
	return a, nil
}

// owner is who owns what we make. The system may name the group of the
// administrators, and so can they, with their rights in full.
func (a access) owner() string { return "O:" + a.sids[len(a.sids)-1] }

// list is an access list with everything (FA) for those who get access, and
// nothing for others. The flags of the list are P if it does not take over any of
// the list of the folder above, and ARAI for one that does. Those of the entries
// are OICI if files and folders made in the folder get them too, and ID if they
// come from the folder above.
func (a access) list(flags, entryFlags string) string {
	s := "D:" + flags
	for _, sid := range a.sids {
		s += "(A;" + entryFlags + ";FA;;;" + sid + ")"
	}
	return s
}

func (a access) trusts(sid *windows.SID) bool {
	return slices.ContainsFunc(a.trusted, sid.Equals)
}

func privateDir(dir string, dev bool) error {
	a, err := newAccess(dev)
	if err != nil {
		return err
	}
	if made, err := a.make(dir); made || err != nil {
		return err
	}

	h, err := open(dir)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return foreign(dir) // of someone who keeps even administrators out
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	e, err := look(h)
	switch {
	case err != nil:
		return &fs.PathError{Op: "open", Path: dir, Err: err}
	case e.link:
		return linked(dir)
	case !e.dir:
		return &fs.PathError{Op: "open", Path: dir, Err: windows.ERROR_DIRECTORY}
	case !a.trusts(e.owner):
		return foreign(dir)
	}
	// Whether nobody else can have put anything there. The first list that a
	// folder gets below does not pass this, so if we stop before the second one,
	// the next start looks at everything again.
	const inherited = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
	closed := e.protected && a.only(e.list, inherited)
	if !closed {
		if err := set(h, dir, a.list("P", "")); err != nil {
			return err
		}
	}
	if err := a.contents(dir, closed); err != nil {
		return err
	}
	return set(h, dir, a.list("P", "OICI"))
}

// make creates dir, and the folders above it that are missing. It reports whether
// dir is new.
func (a access) make(dir string) (bool, error) {
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return false, &fs.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	sa, err := attributes(a.owner() + a.list("P", "OICI"))
	if err != nil {
		return false, err
	}
	err = windows.CreateDirectory(name, sa)
	if parent := filepath.Dir(dir); err == windows.ERROR_PATH_NOT_FOUND && parent != dir {
		if _, err := a.make(parent); err != nil {
			return false, err
		}
		err = windows.CreateDirectory(name, sa)
	}
	switch err {
	case nil:
		return true, nil
	case windows.ERROR_ALREADY_EXISTS:
		return false, nil
	}
	return false, &fs.PathError{Op: "mkdir", Path: dir, Err: err}
}

func mkdirAll(dir string) error {
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		return nil
	}
	a, err := newAccess(!privilege.Full())
	if err != nil {
		return err
	}
	if made, err := a.make(dir); made || err != nil {
		return err
	}
	// Somebody was faster, or it is a file.
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return &fs.PathError{Op: "mkdir", Path: dir, Err: windows.ERROR_DIRECTORY}
	}
	return nil
}

// contents gives everything in dir the access list that new files get there. If
// dir was not closed to others until now, it returns an error for what cannot be
// trusted.
func (a access) contents(dir string, closed bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		isDir, err := a.entry(path, closed)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil && isDir {
			err = a.contents(path, closed)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// entry is contents for one file or folder. It reports whether that is a folder
// to look into.
func (a access) entry(path string, closed bool) (isDir bool, err error) {
	h, err := open(path)
	if closed && errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return false, nil // an administrator wants it like this, and we cannot use it
	}
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(h)
	e, err := look(h)
	mine := err == nil && a.trusts(e.owner)
	switch {
	case err != nil:
		return false, &fs.PathError{Op: "open", Path: path, Err: err}
	case !closed && (e.link || e.links > 1 && !e.dir):
		return false, linked(path)
	case !closed && !mine:
		return false, foreign(path)
	case e.link:
		return false, nil // an administrator's
	case mine && a.only(e.list, 0):
		return e.dir, nil
	}
	list := a.list("ARAI", "ID")
	if e.dir {
		list = a.list("ARAI", "OICIID")
	}
	if !mine {
		list = a.owner() + list
	}
	return e.dir, set(h, path, list)
}

func foreign(path string) error {
	return fmt.Errorf("%s belongs to another user, so what is in it cannot be trusted; delete it and try again", path)
}

func linked(path string) error {
	return fmt.Errorf("%s is a link to something else, so it cannot be trusted; delete it and try again", path)
}

// open opens the file or folder at path to change who has access. It does not
// follow a link there.
func open(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(name, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return h, nil
}

// item is what look finds.
type item struct {
	dir, link bool
	links     uint32 // names that the file has
	owner     *windows.SID
	list      *windows.ACL // nil if everybody has access
	protected bool         // whether the list takes over nothing from the folder above
}

func look(h windows.Handle) (e item, err error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return e, err
	}
	e.dir = info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	e.link = info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
	e.links = info.NumberOfLinks
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return e, err
	}
	control, _, err := sd.Control()
	if err != nil {
		return e, err
	}
	e.protected = control&windows.SE_DACL_PROTECTED != 0
	if e.owner, _, err = sd.Owner(); err != nil {
		return e, err
	}
	if e.list, _, err = sd.DACL(); err != nil && err != windows.ERROR_OBJECT_NOT_FOUND {
		return e, err
	}
	return e, nil
}

// only reports whether list gives access to those that a trusts and nobody else,
// in entries that have these flags.
func (a access) only(list *windows.ACL, flags uint8) bool {
	if list == nil || list.AceCount == 0 {
		return false
	}
	for i := range uint32(list.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(list, i, &ace); err != nil {
			return false
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags&flags != flags ||
			!a.trusts((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return false
		}
	}
	return true
}

// set changes the owner and the access list of the open file or folder at path to
// those in sddl, if they are there. What is in a folder stays as it is.
func set(h windows.Handle, path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	what := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION)
	if strings.HasPrefix(sddl, "O:") {
		what |= windows.OWNER_SECURITY_INFORMATION
	}
	if err := windows.SetKernelObjectSecurity(h, what, sd); err != nil {
		return &fs.PathError{Op: "chmod", Path: path, Err: err}
	}
	return nil
}
