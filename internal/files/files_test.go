package files

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func check(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s = %q, %v; want %q", path, got, err, want)
	}
}

// public returns a folder in which everybody can do everything, like with what is
// made in it on Windows.
func public(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	filestest.Share(t, dir)
	return dir
}

func TestPrivateDir(t *testing.T) {
	above := filepath.Join(public(t), "above")
	dir := filepath.Join(above, "dir")
	if err := PrivateDir(dir, true); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, above)
	filestest.Private(t, dir)
	path := filepath.Join(dir, "file")
	write(t, path, "text")
	filestest.Private(t, path)

	filestest.Share(t, dir)
	if err := PrivateDir(dir, true); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, dir)
	check(t, path, "text")

	if err := PrivateDir(path, true); err == nil {
		t.Error("a file became a private folder")
	}
}

func TestMkdirAll(t *testing.T) {
	above := filepath.Join(public(t), "above")
	dir := filepath.Join(above, "dir")
	for range 2 {
		if err := MkdirAll(dir); err != nil {
			t.Fatal(err)
		}
		filestest.Private(t, above)
		filestest.Private(t, dir)
	}
	path := filepath.Join(dir, "file")
	write(t, path, "text")
	if err := MkdirAll(path); err == nil {
		t.Error("no error for a file")
	}

	// Several at the same time.
	for i := range 20 {
		dir := filepath.Join(above, strconv.Itoa(i), "dir")
		var all sync.WaitGroup
		for range 8 {
			all.Go(func() {
				if err := MkdirAll(dir); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
	}
}

// TestReplaceWhileRead replaces a file again and again while others read it.
// Nobody gets an error, and nobody sees half a file or none.
func TestReplaceWhileRead(t *testing.T) {
	dir := t.TempDir()
	path, next := filepath.Join(dir, "file"), filepath.Join(dir, "next")
	content := func(i int) []byte { return bytes.Repeat([]byte{byte('a' + i%26)}, 10_000+i%26) }
	write(t, path, string(content(0)))
	done := make(chan struct{})
	var readers sync.WaitGroup
	for range 3 {
		readers.Go(func() {
			for reads := 0; ; reads++ {
				select {
				case <-done:
					t.Logf("%d reads", reads)
					return
				default:
				}
				got, err := ReadFile(path)
				if err != nil {
					t.Error(err)
					return
				}
				if len(got) == 0 || !bytes.Equal(got, content(int(got[0]-'a'))) {
					t.Errorf("read %d bytes that nobody wrote", len(got))
					return
				}
			}
		})
	}
	writes := 0
	for end := time.Now().Add(time.Second); time.Now().Before(end) && !t.Failed(); writes++ {
		write(t, next, string(content(writes)))
		if err := Replace(next, path); err != nil {
			t.Error(err)
		}
	}
	close(done)
	readers.Wait()
	t.Logf("%d writes", writes)
}

func TestOpenAppend(t *testing.T) {
	dir := t.TempDir()
	path, moved := filepath.Join(dir, "file"), filepath.Join(dir, "moved")
	for _, text := range []string{"a", "b"} {
		f, err := OpenAppend(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(text); err != nil {
			t.Error(err)
		}
		f.Close()
	}
	filestest.Private(t, path)
	check(t, path, "ab")

	f, err := OpenAppend(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := Rename(path, moved); err != nil {
		t.Error(err)
	}
	if _, err := f.WriteString("c"); err != nil {
		t.Error(err)
	}
	check(t, moved, "abc")
	if err := os.Remove(moved); err != nil {
		t.Error(err)
	}

	other := filepath.Join(dir, "other")
	write(t, other, "text")
	if err := os.Symlink("other", path); err != nil {
		t.Skip(err) // Windows does not let everybody
	}
	if f, err := OpenAppend(path); err == nil {
		f.WriteString("more")
		f.Close()
	}
	check(t, other, "text")
}

func TestRenameMissing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "file")
	write(t, path, "text")
	for name, f := range map[string]func(from, to string) error{"Rename": Rename, "Replace": Replace} {
		start := time.Now()
		missing := filepath.Join(dir, "missing")
		if err := f(missing, path); !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "rename "+missing+" "+path+": ") {
			t.Errorf("%s: %v, want that the file does not exist", name, err)
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("%s took %v, want no second try", name, d)
		}
	}
	check(t, path, "text")
	for _, path := range []string{filepath.Join(dir, "missing"), filepath.Join(dir, "no", "folder")} {
		if _, err := ReadFile(path); !errors.Is(err, fs.ErrNotExist) || !strings.HasPrefix(err.Error(), "open ") {
			t.Errorf("ReadFile: %v, want that the file does not exist", err)
		}
	}
	if _, err := ReadFile(dir); err == nil || !strings.HasPrefix(err.Error(), "read "+dir+": ") {
		t.Errorf("ReadFile of a folder: %v", err)
	}
}
