package files

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/privilege"
)

func refused(t *testing.T, err error, why, path string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), why) || !strings.HasPrefix(err.Error(), path+" ") {
		t.Errorf("%v; want %s %s", err, path, why)
	}
}

func mkdir(t *testing.T, elem ...string) string {
	t.Helper()
	dir := filepath.Join(elem...)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

const (
	notOurs = "belongs to another user"
	isLink  = "is a link"
)

// TestPrivateDirOwner refuses a folder of the account that runs the test, who is
// not an administrator to the installed service even if they are one, but takes it
// in dev mode.
func TestPrivateDirOwner(t *testing.T) {
	dir := mkdir(t, t.TempDir(), "dir")
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	filestest.Describe(t, dir, "O:"+user.User.Sid.String())
	before := filestest.Descriptor(t, dir)
	refused(t, PrivateDir(dir, false), notOurs, dir)
	if after := filestest.Descriptor(t, dir); after != before {
		t.Errorf("a folder that is not ours changed from %s to %s", before, after)
	}
	if err := PrivateDir(dir, true); err != nil {
		t.Error(err)
	}
	filestest.Private(t, dir)

	// Somebody can also let us do no more than see that there is a folder.
	filestest.Describe(t, dir, fmt.Sprintf("D:P(A;;%#x;;;WD)", windows.SYNCHRONIZE|windows.FILE_READ_ATTRIBUTES))
	defer filestest.Share(t, dir) // for TempDir
	refused(t, PrivateDir(dir, false), notOurs, dir)
}

func TestPrivateDirLink(t *testing.T) {
	above := t.TempDir()
	target := mkdir(t, above, "target")
	path := filepath.Join(target, "file")
	write(t, path, "text")
	filestest.Share(t, target)
	filestest.Share(t, path)
	folder, file := filestest.Descriptor(t, target), filestest.Descriptor(t, path)

	link := filepath.Join(above, "link")
	filestest.Link(t, target, link)
	refused(t, PrivateDir(link, true), isLink, link)

	// In a folder that others can write to.
	dir := mkdir(t, above, "dir")
	filestest.Share(t, dir)
	link = filepath.Join(dir, "link")
	filestest.Link(t, target, link)
	for range 2 { // the second time, the folder is closed to others already
		refused(t, PrivateDir(dir, true), isLink, link)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	sub := mkdir(t, dir, "sub")
	link = filepath.Join(sub, "link")
	if err := os.Link(path, link); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		refused(t, PrivateDir(dir, true), isLink, link)
	}
	if got := filestest.Descriptor(t, target); got != folder {
		t.Errorf("what a link leads to changed from %s to %s", folder, got)
	}
	if got := filestest.Descriptor(t, path); got != file {
		t.Errorf("what a link leads to changed from %s to %s", file, got)
	}
	check(t, path, "text")

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := PrivateDir(dir, true); err != nil {
		t.Error(err)
	}
	filestest.Private(t, dir)

	// Now only we can have made a link in it.
	link = filepath.Join(sub, "link")
	filestest.Link(t, target, link)
	if err := PrivateDir(dir, true); err != nil {
		t.Error(err)
	}
	if got := filestest.Descriptor(t, target); got != folder {
		t.Errorf("what a link leads to changed from %s to %s", folder, got)
	}
}

// TestPrivateDirForeign has something of another account in the folder of an
// administrator. Only administrators can give a folder to their group.
func TestPrivateDirForeign(t *testing.T) {
	if !privilege.Full() {
		t.Skip("needs an administrator")
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	mine := "O:" + user.User.Sid.String()
	dir := mkdir(t, t.TempDir(), "dir")
	sub := mkdir(t, dir, "sub")
	path := filepath.Join(sub, "file")
	write(t, path, "text")
	for _, p := range []string{dir, sub, path} {
		filestest.Share(t, p)
		filestest.Describe(t, p, "O:BA")
	}
	for _, p := range []string{path, sub} {
		filestest.Describe(t, p, mine)
		for range 2 {
			refused(t, PrivateDir(dir, false), notOurs, p)
		}
		filestest.Describe(t, p, "O:BA")
	}
	if err := PrivateDir(dir, false); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, sub, path} {
		filestest.Private(t, p)
	}

	// Something that an administrator moves into the closed folder becomes ours.
	filestest.Share(t, path)
	filestest.Describe(t, path, mine)
	if err := PrivateDir(dir, false); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, path)
	if got := filestest.Descriptor(t, path); !strings.HasPrefix(got, "O:BA") {
		t.Errorf("%s: %s; want it to belong to the administrators", path, got)
	}
}

// TestPrivateDirContents: what is in the folder is private too, and nothing in it
// changes when there is nothing to do.
func TestPrivateDirContents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir")
	if err := PrivateDir(dir, true); err != nil {
		t.Fatal(err)
	}
	sub := mkdir(t, dir, "sub")
	path := filepath.Join(sub, "file")
	write(t, path, "text")
	all := []string{dir, sub, path}
	var before []string
	for _, p := range all {
		filestest.Private(t, p)
		before = append(before, filestest.Descriptor(t, p))
	}
	for _, shared := range append([]string{""}, all...) {
		if shared != "" {
			filestest.Share(t, shared)
		}
		if err := PrivateDir(dir, true); err != nil {
			t.Fatal(err)
		}
		for i, p := range all {
			filestest.Private(t, p)
			if got := filestest.Descriptor(t, p); shared == "" && got != before[i] {
				t.Errorf("%s changed from %s to %s", p, before[i], got)
			}
		}
		next := filepath.Join(sub, "next")
		write(t, next, "text")
		filestest.Private(t, next)
		os.Remove(next)
	}
}

// TestRenameOpen renames while somebody has one of the two files open: like
// ReadFile, or like most other programs.
func TestRenameOpen(t *testing.T) {
	for _, from := range []bool{true, false} {
		dir := t.TempDir()
		a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
		path := b
		if from {
			path = a
		}
		write(t, a, "new")
		write(t, b, "old")
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		f, err := root.Open(filepath.Base(path))
		if err != nil {
			t.Fatal(err)
		}
		if err := Rename(a, b); err != nil {
			t.Error(err)
		}
		check(t, b, "new")
		f.Close()

		write(t, a, "newer")
		if f, err = os.Open(path); err != nil {
			t.Fatal(err)
		}
		if err := Rename(a, b); !inUse(err) {
			t.Errorf("Rename: %v, want that the file is in use", err)
		}
		start := time.Now()
		if err := Replace(a, b); !inUse(err) || time.Since(start) < replaceTimeout {
			t.Errorf("Replace: %v after %v, want that the file is in use after %v", err, time.Since(start), replaceTimeout)
		}
		check(t, b, "new")
		time.AfterFunc(100*time.Millisecond, func() { f.Close() })
		if err := Replace(a, b); err != nil {
			t.Error(err)
		}
		check(t, b, "newer")
		if _, err := os.Stat(a); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the file with the old name: %v", err)
		}
	}
}
