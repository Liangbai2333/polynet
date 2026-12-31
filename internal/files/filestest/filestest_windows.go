package filestest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// what is what descriptor returns.
const what = windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION

// descriptor returns who owns the file or folder at path and who has access to
// it, in SDDL. It does not follow a link there.
func descriptor(t testing.TB, path string) string {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.READ_CONTROL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer windows.CloseHandle(h)
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, what)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return sd.String()
}

// parts finds the owner and the entries of an access list. In between there can be
// the group of the owner, which means nothing.
var parts = regexp.MustCompile(`^O:([^:]*?)(?:G:[^:]*)?D:[A-Z]*((?:\([^()]*\))+)$`)

func private(t testing.TB, path string) {
	t.Helper()
	got := descriptor(t, path)
	sd, err := windows.SecurityDescriptorFromString("O:" + me(t))
	if err != nil {
		t.Fatal(err)
	}
	// Well-known accounts have two letters in what String returns.
	allowed := []string{"SY", "BA", strings.TrimPrefix(sd.String(), "O:")}
	m := parts.FindStringSubmatch(got)
	if m == nil {
		t.Errorf("%s: %s, want an owner and an access list", path, got)
		return
	}
	who := []string{m[1]}
	for entry := range strings.SplitSeq(strings.Trim(m[2], "()"), ")(") {
		who = append(who, entry[strings.LastIndexByte(entry, ';')+1:])
	}
	for _, sid := range who {
		if !slices.Contains(allowed, sid) {
			t.Errorf("%s: %s, want nobody but %v in there", path, got, allowed)
			return
		}
	}
}

func me(t testing.TB) string {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return user.User.Sid.String()
}

func share(t testing.TB, path string) {
	t.Helper()
	Describe(t, path, "D:P(A;OICI;FA;;;WD)")
}

// Describe changes who owns the file or folder at path and who has access to it to
// what sddl says about that. What is in a folder stays as it is.
func Describe(t testing.TB, path, sddl string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	access, info := uint32(windows.READ_CONTROL), windows.SECURITY_INFORMATION(0)
	if strings.Contains(sddl, "O:") {
		access, info = access|windows.WRITE_OWNER, info|windows.OWNER_SECURITY_INFORMATION
	}
	if strings.Contains(sddl, "D:") {
		access, info = access|windows.WRITE_DAC, info|windows.DACL_SECURITY_INFORMATION
	}
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer windows.CloseHandle(h)
	if err := windows.SetKernelObjectSecurity(h, info, sd); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// restrict takes the right to delete also from what is in a folder: Windows asks
// the folder or the file, and one of them is enough.
func restrict(t testing.TB, path string, reading bool) func() {
	t.Helper()
	const (
		all       = windows.STANDARD_RIGHTS_REQUIRED | windows.SYNCHRONIZE | 0x1ff
		deleteAny = 0x40 // in the folder
	)
	var undos []func()
	set := func(path string, rights uint32) {
		t.Helper()
		before := descriptor(t, path)
		Describe(t, path, fmt.Sprintf("D:P(A;;%#x;;;WD)", rights))
		undos = append(undos, func() {
			if _, err := os.Lstat(path); err == nil { // it can be gone
				Describe(t, path, before[strings.Index(before, "D:"):])
			}
		})
	}
	if reading {
		set(path, all&^windows.FILE_READ_DATA)
	} else {
		entries, err := os.ReadDir(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			set(filepath.Join(path, e.Name()), all&^windows.DELETE)
		}
		set(path, all&^(windows.FILE_WRITE_DATA|windows.FILE_APPEND_DATA|deleteAny))
	}
	undo := func() {
		t.Helper()
		for _, f := range undos {
			f()
		}
		undos = nil
	}
	t.Cleanup(undo)
	return undo
}

func link(t testing.TB, target, path string) {
	t.Helper()
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() {
		if err := os.Symlink(target, path); err != nil {
			t.Skip(err)
		}
		return
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, out)
	}
}
