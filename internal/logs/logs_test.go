package logs

import (
	"bufio"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

func open(t *testing.T, opts Options) *Log {
	t.Helper()
	if opts.Path == "" {
		opts.Path = filepath.Join(t.TempDir(), "polynet.log")
	}
	l, err := Open(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func messages(es []Entry) []string {
	s := make([]string, len(es))
	for i, e := range es {
		s[i] = e.Message
	}
	return s
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	path := filepath.Join(dir, "polynet.log")
	const maxSize = 1000
	l := open(t, Options{Path: path, MaxSize: maxSize, Backups: 2})
	const n = 200
	for i := range n {
		l.Logger().Info("record", "i", i, "pad", strings.Repeat("x", 40))
	}

	if _, err := os.Stat(path + ".3"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s.3 exists or cannot be checked (%v); only 2 backups should be kept", path, err)
	}
	// Oldest first: the records must be the last ones logged, in order,
	// with none missing.
	var all []string
	for _, name := range []string{path + ".2", path + ".1", path} {
		fi, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Size() > maxSize {
			t.Errorf("%s has %d bytes, more than %d", name, fi.Size(), maxSize)
		}
		filestest.Private(t, name)
		all = append(all, readLines(t, name)...)
	}
	if len(all) == 0 || len(all) >= n {
		t.Fatalf("files hold %d records, want some but not all of %d", len(all), n)
	}
	for k, line := range all {
		want := fmt.Sprintf(" i=%d ", n-len(all)+k)
		if !strings.Contains(line, " msg=record") || !strings.Contains(line, want) {
			t.Fatalf("record %d of the files is %q, want one with%q", k, line, want)
		}
	}
	filestest.Private(t, dir)
}

func TestReopenAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	l := open(t, Options{Path: path})
	l.Logger().Info("first")
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l.Logger().Info("after close") // kept in memory only
	l = open(t, Options{Path: path})
	l.Logger().Info("second")
	lines := readLines(t, path)
	if len(lines) != 2 || !strings.Contains(lines[0], "msg=first") || !strings.Contains(lines[1], "msg=second") {
		t.Errorf("file has %q, want the first and second record", lines)
	}
}

func TestReopenKeepsSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	l := open(t, Options{Path: path, MaxSize: 150})
	l.Logger().Info("first", "pad", strings.Repeat("x", 60))
	l.Close()
	l = open(t, Options{Path: path, MaxSize: 150})
	l.Logger().Info("second", "pad", strings.Repeat("x", 60))
	if lines := readLines(t, path+".1"); len(lines) != 1 || !strings.Contains(lines[0], "msg=first") {
		t.Errorf("%s.1 has %q, want the first record", path, lines)
	}
}

func TestRecent(t *testing.T) {
	l := open(t, Options{Recent: 5})
	if got := l.Recent(3); len(got) != 0 {
		t.Errorf("Recent(3) of an empty log = %v", got)
	}
	for i := range 8 {
		l.Logger().Info(strconv.Itoa(i))
	}
	for _, tt := range []struct {
		n    int
		want []string
	}{
		{3, []string{"5", "6", "7"}},
		{5, []string{"3", "4", "5", "6", "7"}},
		{100, []string{"3", "4", "5", "6", "7"}},
		{0, []string{}},
		{-1, []string{}},
	} {
		if got := messages(l.Recent(tt.n)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Recent(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

type secretValue string

func (secretValue) LogValue() slog.Value { return slog.StringValue("<redacted>") }

func TestEntry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	l := open(t, Options{Path: path})
	at := time.Date(2026, 12, 21, 10, 0, 0, 5, time.UTC)
	log := l.Logger().With("network", "home").WithGroup("g").With("a", 1)
	log.Warn("hello",
		"b", "two words",
		slog.Group("h", "c", true, slog.Group("", "inlined", 2.5)),
		slog.Group("empty"),
		slog.Time("at", at),
		slog.Duration("d", 1500*time.Millisecond),
		slog.Any("err", errors.New("boom")),
		slog.Any("secret", secretValue("hunter2")),
		slog.Attr{},
	)
	got := l.Recent(1)
	if len(got) != 1 {
		t.Fatalf("Recent(1) = %v", got)
	}
	e := got[0]
	if e.Message != "hello" || e.Level != slog.LevelWarn || time.Since(e.Time) > time.Minute {
		t.Errorf("entry = %+v", e)
	}
	want := map[string]string{
		"network":     "home",
		"g.a":         "1",
		"g.b":         "two words",
		"g.h.c":       "true",
		"g.h.inlined": "2.5",
		"g.at":        "2026-12-21T10:00:00.000000005Z",
		"g.d":         "1.5s",
		"g.err":       "boom",
		"g.secret":    "<redacted>",
	}
	if !reflect.DeepEqual(e.Attrs, want) {
		t.Errorf("Attrs = %v, want %v", e.Attrs, want)
	}
	file := strings.Join(readLines(t, path), "\n")
	if strings.Contains(file, "hunter2") || !strings.Contains(file, `network=home g.a=1 g.b="two words"`) {
		t.Errorf("file = %s", file)
	}
}

func TestLevel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "polynet.log")
	var level slog.LevelVar
	l := open(t, Options{Path: path, Level: &level})
	l.Logger().Debug("hidden")
	l.Logger().Info("shown")
	level.Set(slog.LevelDebug)
	l.Logger().Debug("detail")
	if got, want := messages(l.Recent(10)), []string{"shown", "detail"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Recent = %q, want %q", got, want)
	}
	if lines := readLines(t, path); len(lines) != 2 || strings.Contains(lines[0], "hidden") {
		t.Errorf("file = %q", lines)
	}

	d := open(t, Options{})
	d.Logger().Debug("hidden")
	if got := d.Recent(10); len(got) != 0 {
		t.Errorf("default level kept %q", messages(got))
	}
}

// receive reads n entries from next, failing the test if they do not come.
func receive(t *testing.T, next <-chan Entry, n int) []Entry {
	t.Helper()
	var es []Entry
	timeout := time.After(10 * time.Second)
	for len(es) < n {
		select {
		case e := <-next:
			es = append(es, e)
		case <-timeout:
			t.Fatalf("received %d entries, want %d", len(es), n)
		}
	}
	return es
}

func expectNothing(t *testing.T, next <-chan Entry) {
	t.Helper()
	select {
	case e := <-next:
		t.Errorf("received %+v, want nothing", e)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestFollow(t *testing.T) {
	l := open(t, Options{})
	for i := range 5 {
		l.Logger().Info(strconv.Itoa(i))
	}
	recent, next, cancel := l.Follow(2)
	if got, want := messages(recent), []string{"3", "4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("recent = %q, want %q", got, want)
	}
	expectNothing(t, next)
	l.Logger().Info("5")
	l.Logger().Info("6")
	if got, want := messages(receive(t, next, 2)), []string{"5", "6"}; !reflect.DeepEqual(got, want) {
		t.Errorf("next = %q, want %q", got, want)
	}
	cancel()
	cancel()
	l.Logger().Info("7")
	expectNothing(t, next)
	l.mu.Lock()
	followers := len(l.followers)
	l.mu.Unlock()
	if followers != 0 {
		t.Errorf("%d followers after cancel", followers)
	}

	_, next, _ = l.Follow(0)
	l.Close()
	l.Logger().Info("8")
	expectNothing(t, next)
}

// TestFollowWhileLogging starts following while several goroutines log:
// every record must appear exactly once, in recent or in next, in each
// goroutine's order.
func TestFollowWhileLogging(t *testing.T) {
	const writers, each = 4, 2000
	l := open(t, Options{Recent: writers * each, FollowBuffer: writers * each})
	var wg sync.WaitGroup
	started := make(chan struct{})
	for w := range writers {
		wg.Go(func() {
			for i := range each {
				if w == 0 && i == each/2 {
					close(started)
				}
				l.Logger().Info("m", "w", w, "i", i)
			}
		})
	}
	<-started
	recent, next, cancel := l.Follow(writers * each)
	defer cancel()
	wg.Wait()
	all := append(recent, receive(t, next, writers*each-len(recent))...)
	expectNothing(t, next)

	nextI := make([]int, writers)
	for _, e := range all {
		w, _ := strconv.Atoi(e.Attrs["w"])
		i, _ := strconv.Atoi(e.Attrs["i"])
		if i != nextI[w] {
			t.Fatalf("writer %d: got record %d, want %d (recent had %d entries)", w, i, nextI[w], len(recent))
		}
		nextI[w]++
	}
	if len(recent) == 0 || len(recent) == len(all) {
		t.Logf("following started at %d of %d records; the test is weaker", len(recent), len(all))
	}
}

// TestFollowSlowReader checks that a follower that does not read loses
// entries without holding up logging, and is told how many it lost.
func TestFollowSlowReader(t *testing.T) {
	const buffer, total = 10, 1000
	l := open(t, Options{FollowBuffer: buffer})
	_, next, cancel := l.Follow(0)
	defer cancel()

	done := make(chan struct{})
	go func() {
		for i := range total {
			l.Logger().Info(strconv.Itoa(i))
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("logging is blocked by a follower that does not read")
	}

	// The follower gets the first entries, in order, then the notice. An
	// entry logged before it has caught up is lost too, so that the notice
	// marks where the gap is.
	got := receive(t, next, 3)
	l.Logger().Info("late")
	for {
		e := receive(t, next, 1)[0]
		if e.Message == droppedMessage {
			if e.Level != slog.LevelWarn {
				t.Errorf("notice has level %v", e.Level)
			}
			dropped, err := strconv.Atoi(e.Attrs[droppedKey])
			if err != nil || len(got)+dropped != total+1 {
				t.Errorf("received %d, notice says %q dropped; want %d in all", len(got), e.Attrs[droppedKey], total+1)
			}
			break
		}
		if e.Message != strconv.Itoa(len(got)) {
			t.Fatalf("entry %d is %q", len(got), e.Message)
		}
		got = append(got, e)
	}
	if len(got) < buffer || len(got) > buffer+1 {
		t.Errorf("received %d entries before the notice, want %d (or one more, in flight)", len(got), buffer)
	}
	// Caught up: new entries arrive again.
	l.Logger().Info("again")
	if e := receive(t, next, 1)[0]; e.Message != "again" {
		t.Errorf("after the notice: %+v", e)
	}
	expectNothing(t, next)
}

func TestOpenError(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Options{Path: filepath.Join(file, "polynet.log")}); err == nil {
		t.Error("Open under a regular file succeeded")
	}
}
