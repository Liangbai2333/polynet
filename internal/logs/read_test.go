package logs

import (
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// TestReadFile reads back what the log wrote: the same entries as it keeps in
// memory, with the file's milliseconds.
func TestReadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	l := open(t, Options{Path: path, Level: slog.LevelDebug - 4})
	log := l.Logger()
	log.Info("plain")
	log.Warn("two words", "key", "value", "n", 7, "empty", "", "quote", `say "hi"`, "equals", "a=b")
	log.Error("", "lines", "a\nb", "control", "\x1b[31m", "unicode", "中文", "spaced", "中 文", "backslash", `a\b`, "invalid", "\xff")
	log.Log(t.Context(), slog.LevelDebug-4, "trace", "d", 1500*time.Millisecond, "err", errors.New("boom: it failed"))
	log.With("a key", 1).WithGroup("g").Debug(`msg="x" level=ERROR`, "h i", true, "msg", "another", "time", "later",
		"addr", netip.MustParseAddr("192.0.2.1"), "list", []string{"x", "y"})

	got, err := ReadFile(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	want := l.Recent(100)
	if len(got) != len(want) {
		t.Fatalf("read %d entries, want %d", len(got), len(want))
	}
	for i, e := range got {
		w := want[i]
		if !e.Time.Equal(w.Time.Truncate(time.Millisecond)) || e.Level != w.Level || e.Message != w.Message || !maps.Equal(e.Attrs, w.Attrs) {
			t.Errorf("entry %d:\n%+v\nwant\n%+v", i, e, w)
		}
	}
}

// TestReadFileRotated checks that the most recent entries come from the file
// and the ones rotated from it, in order.
func TestReadFileRotated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	l := open(t, Options{Path: path, MaxSize: 1000})
	const total = 200
	for i := range total {
		l.Logger().Info(strconv.Itoa(i))
	}
	last := func(es []Entry, err error, atLeast int) []Entry {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if len(es) < atLeast {
			t.Fatalf("read %d entries, want at least %d", len(es), atLeast)
		}
		for i, e := range es {
			if want := strconv.Itoa(total - len(es) + i); e.Message != want {
				t.Fatalf("entry %d of %d is %q, want %q", i, len(es), e.Message, want)
			}
		}
		return es
	}
	current := len(readLines(t, path))
	for _, n := range []int{1, current, current + 1, 3 * current} {
		es, err := ReadFile(path, n)
		if got := last(es, err, 1); len(got) != n {
			t.Errorf("ReadFile(%d) read %d entries", n, len(got))
		}
	}
	// All of them: every file has been read.
	var lines int
	for _, name := range []string{path, path + ".1", path + ".2", path + ".3"} {
		lines += len(readLines(t, name))
	}
	all, err := ReadFile(path, total)
	last(all, err, lines)

	// While the file is rotated, it is missing for a moment.
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	es, err := ReadFile(path, total)
	if err != nil || len(es) != lines-current {
		t.Errorf("without the file: read %d entries, %v; want %d", len(es), err, lines-current)
	}
}

// TestReadWhileRotated reads the log again and again while it is written and
// rotated. That keeps no file from being renamed, or it would grow and older
// entries would be lost.
func TestReadWhileRotated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	const maxSize = 2000
	l := open(t, Options{Path: path, MaxSize: maxSize})
	done := make(chan struct{})
	var readers sync.WaitGroup
	for range 3 {
		readers.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				if _, err := ReadFile(path, 1000); err != nil && !errors.Is(err, fs.ErrNotExist) {
					t.Error(err)
					return
				}
			}
		})
	}
	for i := range 2000 {
		l.Logger().Info(strconv.Itoa(i))
		if info, err := os.Stat(path); err != nil || info.Size() > maxSize {
			t.Errorf("after entry %d: %v, %v; want at most %d bytes", i, info, err, maxSize)
			break
		}
	}
	close(done)
	readers.Wait()
	es, err := ReadFile(path, 1000)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range es {
		if want := strconv.Itoa(2000 - len(es) + i); e.Message != want {
			t.Fatalf("entry %d of %d is %q, want %q", i, len(es), e.Message, want)
		}
	}
}

func TestReadFileNotRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	const at = "time=2026-12-25T10:00:00.000Z "
	lines := []string{
		at + "level=INFO msg=first",
		"",
		"some other text",
		"text=with msg=pairs level=INFO",
		at + "level=LOUD msg=x",
		"time=yesterday level=INFO msg=x",
		at + `level=INFO msg="not closed`,
		at + "level=INFO msg=x key=",
		at + `level=INFO msg="x"y=1`,
		at + "level=INFO msg=x bare",
		"level=INFO " + at + "msg=x",
		at,
		at + "level=INFO",
		at + "level=INFO msg=last k=v",
		at + `level=INFO msg="cut off`, // no newline: the daemon died
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	es, err := ReadFile(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(messages(es), ","); got != "first,last" {
		t.Errorf("read %q, want only the first and last record", got)
	}
}

func TestReadFileErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadFile(filepath.Join(dir, "polynet.log"), 1); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no file: %v", err)
	}
	path := filepath.Join(dir, "locked.log")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	filestest.Unreadable(t, path)
	if _, err := ReadFile(path, 1); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("unreadable file: %v", err)
	}
}
