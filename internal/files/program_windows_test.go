package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// account returns an entry of an access list with everything for the account that
// runs this test.
func account(t *testing.T) string {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return "(A;OICI;FA;;;" + user.User.Sid.String() + ")"
}

// TestShared makes a folder and a file that everybody can read.
func TestShared(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	if err := MkdirShared(dir, true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "file")
	f, err := CreateShared(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("content"); err != nil {
		t.Error(err)
	}
	for path, flags := range map[string]string{dir: "OICI", path: ""} {
		got := filestest.Descriptor(t, path)
		if list := got[strings.Index(got, "D:"):]; !strings.HasPrefix(list, "D:P(A;"+flags+";FA;;;") || strings.Count(list, "(") != 2 || !strings.HasSuffix(list, "(A;"+flags+";0x1200a9;;;BU)") {
			t.Errorf("%s: %s", path, got)
		}
		if err := CheckShared(path, true); err != nil {
			t.Error(err)
		}
	}
	// Only for the administrators' group and the system, and this is neither.
	if err := CheckShared(dir, false); err == nil {
		t.Error("a folder of this account counts as the administrators'")
	}
	// Nor if it only belongs to this account, which can change who has access.
	filestest.Describe(t, dir, "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;BU)")
	if err := CheckShared(dir, false); err == nil || !strings.Contains(err.Error(), "belongs to a user") {
		t.Errorf("a folder that belongs to this account: %v", err)
	}
	filestest.Describe(t, dir, "D:P"+account(t))
	f.Close()

	if err := MkdirShared(dir, true); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a folder that is there: %v", err)
	}
	if _, err := CreateShared(path, true); !errors.Is(err, fs.ErrExist) {
		t.Errorf("a file that is there: %v", err)
	}
	if err := MkdirShared(filepath.Join(dir, "none", "x"), true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a folder in none: %v", err)
	}
	if err := CheckShared(filepath.Join(dir, "none"), true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("checking none: %v", err)
	}
}

// TestCheckShared has folders that others can change in one way or another, and
// folders above that they can.
func TestCheckShared(t *testing.T) {
	mine := account(t)
	for _, tt := range []struct {
		name, list    string
		shared, above bool // whether it is all right
	}{
		{"private", "", true, true},
		{"reading", "(A;OICI;0x1200a9;;;BU)", true, true},
		{"reading later", "(A;OICIIO;GRGX;;;BU)", true, true},
		{"Program Files", "(A;OICIIO;FA;;;CO)(A;OICI;FA;;;S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464)(A;OICI;0x1200a9;;;AC)", true, true},
		{"the root of a disk", "(A;;0x4;;;AU)(A;OICIIO;SDGXGWGR;;;AU)(A;OICI;0x1200a9;;;BU)", false, true},
		{"new files", "(A;;0x1200ab;;;BU)", false, true},
		{"new files that are theirs", "(A;OICIIO;FA;;;BU)", false, true},
		{"what the owner may", "(A;;WD;;;BU)", false, false},
		{"taking it", "(A;;WO;;;BU)", false, false},
		{"renaming it", "(A;;SD;;;BU)", false, false},
		{"deleting in it", "(A;;0x40;;;BU)", false, false},
		{"everything", "(A;;GA;;;WD)", false, false},
		{"denied to some", "(D;;FA;;;BG)", true, true},
	} {
		dir := filepath.Join(t.TempDir(), "x")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		filestest.Describe(t, dir, "D:P"+mine+tt.list)
		if err := CheckShared(dir, true); (err == nil) != tt.shared {
			t.Errorf("%s: %v, want it to be all right: %t", tt.name, err, tt.shared)
		}
		if err := CheckAbove(dir, true); (err == nil) != tt.above {
			t.Errorf("%s, above: %v, want it to be all right: %t", tt.name, err, tt.above)
		}
	}

	dir := t.TempDir()
	filestest.Describe(t, dir, "D:P"+mine)
	link := filepath.Join(t.TempDir(), "link")
	filestest.Link(t, dir, link)
	for name, check := range map[string]func(string, bool) error{"CheckShared": CheckShared, "CheckAbove": CheckAbove} {
		if err := check(link, true); err == nil || !strings.Contains(err.Error(), "is a link") {
			t.Errorf("%s: a link: %v", name, err)
		}
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckAbove(file, true); err == nil {
		t.Error("a file is no folder above")
	}
}

// TestCheckProgramFiles checks the real folders, which only Windows changes.
func TestCheckProgramFiles(t *testing.T) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, filepath.VolumeName(dir) + `\`} {
		if err := CheckAbove(path, false); err != nil {
			t.Error(err)
		}
	}
	if err := CheckShared(dir, false); err != nil {
		t.Error(err)
	}
}

// TestOccupy has a file for one at a time.
func TestOccupy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	for _, there := range []bool{false, true} {
		if there { // from before the power was lost
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		f, err := Occupy(path, true)
		if err != nil {
			t.Fatal(err)
		}
		if !there {
			filestest.Private(t, path)
		}
		if _, err := Occupy(path, true); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
			t.Errorf("a second one: %v", err)
		}
		if _, err := os.Open(path); err == nil {
			t.Error("somebody else can open it")
		}
		f.Close()
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("it is still there: %v", err)
		}
	}
	if _, err := Occupy(filepath.Join(path, "x"), true); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("in no folder: %v", err)
	}
}

// TestRemoveAllOpen deletes a folder while a virus scanner looks at a file in it.
func TestRemoveAllOpen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x")
	path := filepath.Join(dir, "file")
	if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(path, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path) // so that nobody can delete it
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(dir); err == nil {
		t.Fatal("Windows deletes a file that is open, so this test is no test")
	}
	done := make(chan error)
	go func() { done <- RemoveAll(dir) }()
	windows.SleepEx(200, false)
	f.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("it is still there: %v", err)
	}
}
