package filelock

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// open opens the file anew: two locks on one open file are no conflict.
func open(t *testing.T, path string) *os.File {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	a, b := open(t, path), open(t, path)
	if err := TryLock(a); err != nil {
		t.Fatal(err)
	}
	if err := TryLock(b); err != ErrLocked {
		t.Fatalf("TryLock of a locked file = %v, want ErrLocked", err)
	}
	// The lock does not keep others from reading and writing.
	if _, err := b.WriteString("text"); err != nil {
		t.Errorf("writing while it is locked: %v", err)
	}
	if got, err := io.ReadAll(a); err != nil || string(got) != "text" {
		t.Errorf("reading while it is locked = %q, %v", got, err)
	}

	got := make(chan error, 1)
	go func() { got <- Lock(b) }()
	select {
	case err := <-got:
		t.Fatalf("Lock of a locked file = %v, want it to wait", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := Unlock(a); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Lock still waits after Unlock")
	}
	if err := TryLock(a); err != ErrLocked {
		t.Fatalf("TryLock after somebody else's Lock = %v, want ErrLocked", err)
	}
	b.Close()
	if err := TryLock(a); err != nil {
		t.Fatalf("TryLock after the other file was closed: %v", err)
	}
}
