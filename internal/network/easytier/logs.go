package easytier

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	corehost "github.com/easytier/easytier/easytier-go"
)

// LevelTrace is the slog level below debug. The EasyTier core's debug logs
// get it, and its trace logs LevelTrace-4.
const LevelTrace = slog.LevelDebug - 4

// levels maps the EasyTier core's log levels to slog levels, most detailed
// first. Below warnings they are one step lower than their names: the
// core's info logs are frequent (hole punching attempts, STUN lookups, what
// other nodes report, this device's public address), so they are debug logs
// in Polynet's log, and its debug logs are trace logs.
var levels = []struct {
	name  string
	slog  slog.Level
	guest corehost.LogLevel
}{
	{"TRACE", LevelTrace - 4, corehost.LogLevelTrace},
	{"DEBUG", LevelTrace, corehost.LogLevelDebug},
	{"INFO", slog.LevelDebug, corehost.LogLevelInfo},
	{"WARN", slog.LevelWarn, corehost.LogLevelWarn},
	{"ERROR", slog.LevelError, corehost.LogLevelError},
}

// guestLevel is the EasyTier log level whose logs are the most detailed that
// logger has enabled. The Host sets it once, when it is created.
func guestLevel(logger *slog.Logger) corehost.LogLevel {
	if logger == nil {
		return corehost.LogLevelOff
	}
	ctx := context.Background()
	for _, l := range levels {
		if logger.Enabled(ctx, l.slog) {
			return l.guest
		}
	}
	return corehost.LogLevelOff
}

// maxLogLine bounds a log line that never ends.
const maxLogLine = 64 << 10

const (
	// maxAlike is how many records of a kind are logged per likeWindow. The
	// core logs some things for every packet, like those it cannot send
	// because the connection is slow: 90,000 warnings per second.
	maxAlike   = 20
	likeWindow = time.Minute

	// maxKinds bounds how many kinds of records are counted. There are far
	// fewer, unless other nodes get their own text to the start of one.
	maxKinds = 1000
)

// unsent is how the messages start that the core logs for single packets from
// this device. SendPacket returns no error for these packets. They are only
// logged at debug level: with a slow connection they are normal.
var unsent = []string{noPeerForIP, "host packet ingress failed", "send_msg has error"}

// noPeerForIP is followed by the address.
const noPeerForIP = "no peer id for ip"

// kind is what log records have in common that are counted together.
type kind struct {
	level  slog.Level
	target string // where they come from
	start  string // of the message, up to the first value in it
}

// logWriter turns the EasyTier core's log output into slog records. The core
// writes lines like
//
//	[INFO] easytier_core::peers::peer_manager message=add tunnel as server done
//
// in several pieces. A message can span lines; the lines that do not start
// with a level continue the previous record and get its level.
type logWriter struct {
	logger *slog.Logger
	redact *redactor
	now    func() time.Time

	mu     sync.Mutex
	buf    []byte
	level  slog.Level
	target string
	skip   bool // the rest of the record

	alike map[kind]int // records since since
	since time.Time
}

func newLogWriter(logger *slog.Logger, r *redactor) *logWriter {
	return &logWriter{logger: logger, redact: r, now: time.Now, level: slog.LevelDebug, alike: make(map[kind]int)}
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	start := 0
	for {
		i := bytes.IndexByte(w.buf[start:], '\n')
		if i < 0 {
			break
		}
		w.line(string(w.buf[start : start+i]))
		start += i + 1
	}
	w.buf = w.buf[:copy(w.buf, w.buf[start:])]
	if len(w.buf) > maxLogLine {
		w.line(string(w.buf))
		w.buf = w.buf[:0]
	}
	return len(p), nil
}

func (w *logWriter) line(s string) {
	s = strings.TrimRight(s, "\r")
	if strings.TrimSpace(s) == "" {
		return
	}
	msg := strings.TrimSpace(s)
	last := false
	if level, rest, ok := parseLogLevel(s); ok {
		target, m, _ := strings.Cut(rest, " ")
		w.level, w.target = level, target
		msg = strings.TrimPrefix(m, "message=")
		if slices.ContainsFunc(unsent, func(u string) bool { return strings.HasPrefix(msg, u) }) {
			w.level = min(level, slog.LevelDebug)
		}
		if strings.HasPrefix(msg, noPeerForIP) {
			msg = noPeerForIP
		}
		w.skip = !w.logger.Enabled(context.Background(), w.level)
		if !w.skip {
			n := w.count(msg)
			w.skip, last = n > maxAlike, n == maxAlike
		}
	}
	if w.skip {
		return
	}
	attrs := []any{"target", w.target}
	if last {
		attrs = append(attrs, "note", "more like this are left out for up to "+likeWindow.String())
	}
	msg = w.redact.redact(msg)
	if w.level >= slog.LevelInfo {
		msg = hideAddrs(msg)
	}
	w.logger.Log(context.Background(), w.level, msg, attrs...)
}

var addrRE = regexp.MustCompile(`[\w.:%]+`)

// hideAddrs replaces the IP addresses in s, with their ports. Some of the
// core's warnings and errors, mostly about hole punching, have the public
// addresses of other devices in them. They are only for the debug logs.
func hideAddrs(s string) string {
	return addrRE.ReplaceAllStringFunc(s, func(word string) string {
		addr := word
		if _, err := netip.ParseAddr(addr); err != nil {
			addr = strings.Trim(addr, ".:") // in a sentence
		}
		_, err := netip.ParseAddr(addr)
		if err != nil {
			_, err = netip.ParseAddrPort(addr)
		}
		if err != nil {
			return word
		}
		return strings.Replace(word, addr, "<address>", 1)
	})
}

// count counts the record that starts with msg and returns how many of its
// kind there have been in this window.
func (w *logWriter) count(msg string) int {
	if now := w.now(); now.Sub(w.since) >= likeWindow || len(w.alike) >= maxKinds {
		clear(w.alike)
		w.since = now
	}
	if i := strings.IndexAny(msg, "=:0123456789"); i >= 0 {
		msg = msg[:i]
	}
	k := kind{w.level, w.target, msg}
	w.alike[k]++
	return w.alike[k]
}

// parseLogLevel splits "[LEVEL] rest".
func parseLogLevel(s string) (slog.Level, string, bool) {
	name, rest, ok := strings.Cut(strings.TrimPrefix(s, "["), "] ")
	if !ok || !strings.HasPrefix(s, "[") {
		return 0, "", false
	}
	for _, l := range levels {
		if l.name == name {
			return l.slog, rest, true
		}
	}
	return 0, "", false
}

// redactor removes network secrets from the text that easytier-go produces:
// logs, events and errors. At debug level the EasyTier core logs its
// NetworkIdentity, secret included, and at info level the secret's digest,
// which is enough to pass the handshake.
type redactor struct {
	mu      sync.RWMutex
	secrets map[string]int // every printed form of each secret, with a count of the networks using it
	sorted  []string       // the keys of secrets, longest first
}

const redacted = "<redacted>"

var (
	// network_secret: Some("…") in Rust debug output.
	secretDebugRE = regexp.MustCompile(`network_secret: Some\("(?:[^"\\]|\\.)*"\)`)
	// network_secret = "…" in TOML.
	secretTOMLRE = regexp.MustCompile(`network_secret\s*=\s*"(?:[^"\\]|\\.)*"`)
	// network_secret_digest: [1, 2, …] or Some([1, 2, …]).
	digestRE = regexp.MustCompile(`(network_secret_digest: (?:Some\()?)\[[0-9, ]*\]`)
)

func newRedactor() *redactor {
	return &redactor{secrets: make(map[string]int)}
}

// add starts redacting secret until the returned function is called.
func (r *redactor) add(secret string) (remove func()) {
	forms := secretForms(secret)
	r.mu.Lock()
	for _, f := range forms {
		r.secrets[f]++
	}
	r.sortLocked()
	r.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			r.mu.Lock()
			for _, f := range forms {
				if r.secrets[f]--; r.secrets[f] <= 0 {
					delete(r.secrets, f)
				}
			}
			r.sortLocked()
			r.mu.Unlock()
		})
	}
}

func (r *redactor) redact(s string) string {
	s = secretDebugRE.ReplaceAllLiteralString(s, "network_secret: Some("+redacted+")")
	s = secretTOMLRE.ReplaceAllLiteralString(s, "network_secret = "+redacted)
	s = digestRE.ReplaceAllString(s, "${1}"+redacted)
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, f := range r.sorted {
		s = strings.ReplaceAll(s, f, redacted)
	}
	return s
}

// sortLocked rebuilds sorted, so that a form containing another is replaced
// first.
func (r *redactor) sortLocked() {
	r.sorted = slices.SortedFunc(maps.Keys(r.secrets), func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	})
}

// secretForms returns secret as written raw, escaped by Rust's Debug and
// escaped as a JSON or TOML string.
func secretForms(secret string) []string {
	if secret == "" {
		return nil
	}
	forms := []string{secret}
	add := func(f string) {
		for _, g := range forms {
			if g == f {
				return
			}
		}
		forms = append(forms, f)
	}
	add(rustDebugEscape(secret))
	if b, err := json.Marshal(secret); err == nil {
		add(string(b[1 : len(b)-1]))
	}
	return forms
}

// rustDebugEscape approximates how Rust's Debug escapes a string's contents.
func rustDebugEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == 0:
			b.WriteString(`\0`)
		case unicode.IsControl(r):
			fmt.Fprintf(&b, `\u{%x}`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
