// Package logs is the daemon's log (docs/architecture.md): slog records go
// to a file that is rotated by size, and the most recent ones also stay in
// memory, for `polynet logs`.
package logs

import (
	"io"
	"log/slog"
	"os"
	"sync"
	"time"
)

// Defaults for Options.
const (
	DefaultMaxSize      = 10 << 20 // bytes
	DefaultBackups      = 3
	DefaultRecent       = 1000
	DefaultFollowBuffer = 1000
)

// Options configure a Log. Zero values mean the defaults.
type Options struct {
	// Path is the log file. Rotated files sit next to it: Path.1 is the
	// newest, Path.<Backups> the oldest. New files have mode 0600; a
	// missing directory is created with mode 0700.
	Path string

	// MaxSize is the size in bytes at which the file is rotated. A record
	// is never split, so a file can exceed it by one record.
	MaxSize int64

	// Backups is how many rotated files are kept.
	Backups int

	// Recent is how many entries are kept in memory.
	Recent int

	// FollowBuffer is how many entries a follower may fall behind before
	// it loses entries.
	FollowBuffer int

	// Level is the lowest level logged; nil means slog.LevelInfo. Use a
	// *slog.LevelVar to change it while running.
	Level slog.Leveler
}

// Entry is one log record as kept in memory. It has the same fields as
// ipc.LogEntry, so it converts to one directly.
type Entry struct {
	Time    time.Time
	Level   slog.Level
	Message string
	// Attrs are the record's attributes, with group names joined by dots
	// and values formatted as strings. Entries share the map with the log:
	// callers must not modify it.
	Attrs map[string]string
}

// Log is the daemon's log. Its methods are safe for concurrent use.
type Log struct {
	opts   Options
	logger *slog.Logger

	mu        sync.Mutex
	file      *rotator
	ring      []Entry // the most recent entries; oldest at head once full
	head      int
	followers map[*follower]struct{}
	closed    bool
}

// Open opens or creates the log file and returns the log. Logging appends
// to an existing file.
func Open(opts Options) (*Log, error) {
	if opts.MaxSize <= 0 {
		opts.MaxSize = DefaultMaxSize
	}
	if opts.Backups <= 0 {
		opts.Backups = DefaultBackups
	}
	if opts.Recent <= 0 {
		opts.Recent = DefaultRecent
	}
	if opts.FollowBuffer <= 0 {
		opts.FollowBuffer = DefaultFollowBuffer
	}
	if opts.Level == nil {
		opts.Level = slog.LevelInfo
	}
	file, err := openRotator(opts.Path, opts.MaxSize, opts.Backups)
	if err != nil {
		return nil, err
	}
	l := &Log{
		opts:      opts,
		file:      file,
		ring:      make([]Entry, 0, opts.Recent),
		followers: make(map[*follower]struct{}),
	}
	l.logger = slog.New(&handler{
		log:  l,
		text: slog.NewTextHandler(fileWriter{l}, nil),
	})
	return l, nil
}

// Logger returns the logger that writes to l.
func (l *Log) Logger() *slog.Logger { return l.logger }

// Close stops the followers and closes the file. Logging after Close still
// keeps entries in memory but writes nothing to the file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	for f := range l.followers {
		f.stop()
	}
	clear(l.followers)
	return l.file.Close()
}

// Recent returns up to n of the most recent entries, oldest first.
func (l *Log) Recent(n int) []Entry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.recent(n)
}

// Follow returns up to n of the most recent entries, oldest first, and a
// channel that receives every entry logged after them, with no gap or
// overlap, until cancel is called. The channel is not closed.
//
// A follower that falls more than Options.FollowBuffer entries behind
// loses entries rather than slowing logging. It loses everything logged
// until it has read what it was given, and then receives one warning entry,
// "log entries dropped", whose "dropped" attribute says how many it lost.
func (l *Log) Follow(n int) (recent []Entry, next <-chan Entry, cancel func()) {
	f := newFollower(l.opts.FollowBuffer)
	l.mu.Lock()
	defer l.mu.Unlock()
	recent = l.recent(n)
	if l.closed {
		return recent, f.out, func() {}
	}
	l.followers[f] = struct{}{}
	go f.run()
	return recent, f.out, func() {
		l.mu.Lock()
		delete(l.followers, f)
		l.mu.Unlock()
		f.stop()
	}
}

// recent is Recent with l.mu held.
func (l *Log) recent(n int) []Entry {
	size := len(l.ring)
	n = min(max(n, 0), size)
	out := make([]Entry, n)
	for i := range n {
		out[i] = l.ring[(l.head+size-n+i)%size]
	}
	return out
}

// add keeps e in memory and passes it to the followers.
func (l *Log) add(e Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.ring) < cap(l.ring) {
		l.ring = append(l.ring, e)
	} else {
		l.ring[l.head] = e
		l.head = (l.head + 1) % len(l.ring)
	}
	for f := range l.followers {
		f.push(e)
	}
}

// fileWriter writes formatted records to the log file.
type fileWriter struct{ l *Log }

func (w fileWriter) Write(p []byte) (int, error) {
	w.l.mu.Lock()
	defer w.l.mu.Unlock()
	if w.l.closed {
		return 0, os.ErrClosed
	}
	return w.l.file.Write(p)
}

var _ io.Writer = fileWriter{}
