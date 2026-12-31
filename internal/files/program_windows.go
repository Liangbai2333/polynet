package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The service runs its program as the system. So everybody may read and run what
// is in the folder of that program, and only the system and administrators may
// change it. The folder is made in Program Files, where others can make nothing.
//
// Windows looks for the libraries that a program loads in the program's folder
// first. So it is not enough that the program itself is safe: nobody else may be
// able to add a file next to it, and none that is there may be theirs.
//
// With own, in the functions below, the account of this process may change it too.
// Tests use that.

const (
	// reading is what everybody may do: FILE_GENERIC_READ and
	// FILE_GENERIC_EXECUTE.
	reading = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_EXECUTE

	// replacing is what it takes to put something else in the place of what is in
	// a folder, or of the folder.
	replacing = windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL | fileDeleteChild

	fileDeleteChild = 0x40
)

// sharedList is the owner and the access list of what everybody may read.
// entryFlags are as for list.
func (a access) sharedList(entryFlags string) string {
	return a.owner() + a.list("P", entryFlags) + fmt.Sprintf("(A;%s;%#x;;;BU)", entryFlags, reading)
}

// MkdirShared creates the folder dir, in which everybody may read what is there.
func MkdirShared(dir string, own bool) error {
	a, err := newAccess(own)
	if err != nil {
		return err
	}
	sa, err := attributes(a.sharedList("OICI"))
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err == nil {
		err = windows.CreateDirectory(name, sa)
	}
	if err != nil {
		return &fs.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return nil
}

// CreateShared creates the file at path, for this process to write and for
// everybody to read. It fails if there is something.
func CreateShared(path string, own bool) (*os.File, error) {
	a, err := newAccess(own)
	if err != nil {
		return nil, err
	}
	return create(path, a.sharedList(""), windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE, windows.CREATE_NEW, 0)
}

// Occupy opens the file at path, and creates it if it is missing, so that nobody
// else can open it until it is closed. Then it is deleted. The system closes it
// too when the process is gone. If somebody has it, the error is
// windows.ERROR_SHARING_VIOLATION. Others than administrators cannot even try.
func Occupy(path string, own bool) (*os.File, error) {
	a, err := newAccess(own)
	if err != nil {
		return nil, err
	}
	return create(path, a.owner()+a.list("P", ""), 0, windows.OPEN_ALWAYS, windows.FILE_FLAG_DELETE_ON_CLOSE)
}

func create(path, sddl string, share, disposition, flags uint32) (*os.File, error) {
	sa, err := attributes(sddl)
	if err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &fs.PathError{Op: "create", Path: path, Err: err}
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE|windows.DELETE, share, sa, disposition,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT|flags, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "create", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

func attributes(sddl string) (*windows.SecurityAttributes, error) {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, nil
}

// CheckShared returns an error if others than the system and administrators can
// change the file or folder at path, or what is made in the folder, or if it is a
// link. It does not look into a folder.
func CheckShared(path string, own bool) error { return checkOthers(path, own, false) }

// CheckAbove returns an error if others than the system and administrators can
// rename or delete the folder dir, or what is in it. That they can add something,
// as they can to the root of the disk, is no problem.
func CheckAbove(dir string, own bool) error { return checkOthers(dir, own, true) }

func checkOthers(path string, own, above bool) error {
	a, err := newAccess(own)
	if err != nil {
		return err
	}
	// Windows's own folders belong to the service that installs its updates.
	installer, err := windows.StringToSid("S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464")
	if err != nil {
		return err
	}
	a.trusted = append(a.trusted, installer)
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := windows.CreateFile(name, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	defer windows.CloseHandle(h)
	e, err := look(h)
	switch {
	case err != nil:
		return &fs.PathError{Op: "open", Path: path, Err: err}
	case e.link:
		return fmt.Errorf("%s is a link to something else. If nothing needs it, delete it and try again", path)
	case above && !e.dir:
		return &fs.PathError{Op: "open", Path: path, Err: windows.ERROR_DIRECTORY}
	case !a.trusts(e.owner):
		return fmt.Errorf("%s belongs to a user, who can change it. If nothing needs it, delete it and try again", path)
	}
	allowed, err := a.others(e.list, above)
	if err != nil {
		return &fs.PathError{Op: "open", Path: path, Err: err}
	}
	if above && allowed&replacing != 0 || !above && allowed&^(reading|windows.GENERIC_READ|windows.GENERIC_EXECUTE) != 0 {
		return fmt.Errorf("others than administrators can change %s. If nothing needs it, delete it and try again", path)
	}
	return nil
}

// others returns the rights that list gives to those whom a does not trust. With
// here, those that are only for what will be made in the folder do not count.
func (a access) others(list *windows.ACL, here bool) (windows.ACCESS_MASK, error) {
	if list == nil {
		return windows.GENERIC_ALL, nil // no list is all rights for everybody
	}
	// It stands for whoever makes something in the folder.
	creator, err := windows.CreateWellKnownSid(windows.WinCreatorOwnerSid)
	if err != nil {
		return 0, err
	}
	var rights windows.ACCESS_MASK
	for i := range uint32(list.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(list, i, &ace); err != nil {
			return 0, err
		}
		later := ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0
		switch ace.Header.AceType {
		case windows.ACCESS_DENIED_ACE_TYPE:
			continue
		case windows.ACCESS_ALLOWED_ACE_TYPE:
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			if here && later || a.trusts(sid) || later && sid.Equals(creator) {
				continue
			}
			rights |= ace.Mask
		default:
			return 0, errors.New("its access list has an entry of an unknown kind")
		}
	}
	return rights, nil
}
