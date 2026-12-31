package easytier

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
)

// recorder is a slog.Handler that keeps records.
type recorder struct {
	mu      sync.Mutex
	level   slog.Level
	records []slog.Record
}

func (r *recorder) Enabled(_ context.Context, l slog.Level) bool { return l >= r.level }
func (r *recorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	return nil
}
func (r *recorder) WithAttrs([]slog.Attr) slog.Handler { return r }
func (r *recorder) WithGroup(string) slog.Handler      { return r }

type logged struct {
	level  slog.Level
	msg    string
	target string
}

func (r *recorder) take() []logged {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []logged
	for _, rec := range r.records {
		l := logged{level: rec.Level, msg: rec.Message}
		rec.Attrs(func(a slog.Attr) bool {
			if a.Key == "target" {
				l.target = a.Value.String()
			}
			return true
		})
		out = append(out, l)
	}
	r.records = nil
	return out
}

func TestLogWriter(t *testing.T) {
	rec := &recorder{level: LevelTrace - 4}
	w := newLogWriter(slog.New(rec), newRedactor())
	// The core writes a record in pieces; a message can span lines.
	for _, piece := range []string{
		"[INFO] easytier_core::peers::peer_manager",
		" message=add tunnel as server done\n",
		"[WARN] a::b message=x\n[ERROR] a::c error=signaling failed\n",
		"\nCaused by:\n    no listener\n",
		"[DEBUG] a::d message=d\n[TRACE] a::e message=e\n[BOGUS] not a level\n",
		"[INFO] a::f message=unfinished",
	} {
		if _, err := w.Write([]byte(piece)); err != nil {
			t.Fatal(err)
		}
	}
	want := []logged{
		{slog.LevelDebug, "add tunnel as server done", "easytier_core::peers::peer_manager"},
		{slog.LevelWarn, "x", "a::b"},
		{slog.LevelError, "error=signaling failed", "a::c"},
		{slog.LevelError, "Caused by:", "a::c"},
		{slog.LevelError, "no listener", "a::c"},
		{LevelTrace, "d", "a::d"},
		{LevelTrace - 4, "e", "a::e"},
		{LevelTrace - 4, "[BOGUS] not a level", "a::e"},
	}
	got := rec.take()
	if len(got) != len(want) {
		t.Fatalf("got %d records %v, want %v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("record %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	// The unfinished line comes out when it ends.
	w.Write([]byte("\n"))
	if got := rec.take(); len(got) != 1 || got[0].msg != "unfinished" {
		t.Errorf("after the newline: %v", got)
	}
	// A line that never ends is cut.
	w.Write([]byte("[INFO] a::g message=" + strings.Repeat("x", maxLogLine)))
	if got := rec.take(); len(got) != 1 || got[0].target != "a::g" {
		t.Errorf("long line: %d records", len(got))
	}
}

// Some records come with every packet. A few of each kind are enough.
func TestLogWriterLimits(t *testing.T) {
	rec := &recorder{level: slog.LevelDebug}
	w := newLogWriter(slog.New(rec), newRedactor())
	now := time.Now()
	w.now = func() time.Time { return now }
	// write writes n records of a kind, each with a second line, and returns
	// how many lines of them are logged, and how many with a note.
	write := func(n int, format string) (lines, notes int) {
		t.Helper()
		for i := range n {
			fmt.Fprintf(w, format+"\nsecond line\n", i)
		}
		for _, r := range rec.records {
			r.Attrs(func(a slog.Attr) bool {
				if a.Key == "note" {
					notes++
				}
				return true
			})
		}
		return len(rec.take()), notes
	}
	check := func(what string, n int, format string, wantLines, wantNotes int) {
		t.Helper()
		if lines, notes := write(n, format); lines != wantLines || notes != wantNotes {
			t.Errorf("%s: %d lines and %d notes, want %d and %d", what, lines, notes, wantLines, wantNotes)
		}
	}
	const kind = "[WARN] a::b message=tunnel %d is slow"
	check("less than the limit", maxAlike-1, kind, 2*(maxAlike-1), 0)
	check("over the limit", 500, kind, 2, 1)
	check("another level", 1, "[ERROR] a::b message=tunnel %d is closed", 2, 0)
	check("another text", 1, "[WARN] a::b message=tunnel closed: %d", 2, 0)
	check("another place", 1, "[WARN] a::c message=tunnel %d is slow", 2, 0)
	check("a value after =", 500, "[WARN] a::b error=x%d", 2*maxAlike, 1)
	now = now.Add(likeWindow - 1)
	check("within the minute", 5, kind, 0, 0)
	now = now.Add(1)
	check("after a minute", 5, kind, 10, 0)

	// What is not logged at all does not count.
	check("below the level", 500, "[DEBUG] a::d message=x%d", 0, 0)
	rec.level = LevelTrace
	check("the same, enabled", 5, "[DEBUG] a::d message=x%d", 10, 0)

	// Whoever finds new kinds all the time does not get more memory.
	for i := range 3 * maxKinds {
		fmt.Fprintf(w, "[WARN] a::b message=%s\n", strings.Map(func(r rune) rune { return r + 'a' - '0' }, strconv.Itoa(i)))
	}
	if len(w.alike) > maxKinds {
		t.Errorf("counts %d kinds", len(w.alike))
	}
}

// The core warns about each packet that it does not send.
func TestLogWriterUnsent(t *testing.T) {
	rec := &recorder{level: slog.LevelDebug}
	w := newLogWriter(slog.New(rec), newRedactor())
	fmt.Fprint(w, "[WARN] a::b message=no peer id for ip 10.144.144.9 in route table\n"+
		"[ERROR] a::b message=host packet ingress failed error=BufferFull\n    more\n"+
		"[WARN] a::b message=send_msg has error: closed\n"+
		"[DEBUG] a::b message=send_msg has error: closed\n"+
		"[WARN] a::b message=recv: send_msg has error\n")
	want := []logged{
		{slog.LevelDebug, "no peer id for ip", "a::b"},
		{slog.LevelDebug, "host packet ingress failed error=BufferFull", "a::b"},
		{slog.LevelDebug, "more", "a::b"},
		{slog.LevelDebug, "send_msg has error: closed", "a::b"},
		{slog.LevelWarn, "recv: send_msg has error", "a::b"},
	}
	if got := rec.take(); !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestLogWriterRedacts(t *testing.T) {
	rec := &recorder{level: LevelTrace}
	r := newRedactor()
	remove := r.add(testSecret)
	w := newLogWriter(slog.New(rec), r)
	w.Write([]byte(`[DEBUG] x message=my_info: NetworkIdentity { network_name: "n", network_secret: Some("` + testSecret + `"), network_secret_digest: Some([31, 140, 209]) }` + "\n"))
	w.Write([]byte(`[INFO] y message=handshake response: HandshakeRequest { network_name: "n", network_secret_digest: [31, 140, 209, 228] }` + "\n"))
	got := rec.take()
	want := []string{
		`my_info: NetworkIdentity { network_name: "n", network_secret: Some(<redacted>), network_secret_digest: Some(<redacted>) }`,
		`handshake response: HandshakeRequest { network_name: "n", network_secret_digest: <redacted> }`,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i].msg != want[i] {
			t.Errorf("got  %s\nwant %s", got[i].msg, want[i])
		}
	}
	remove()
	remove()
	if s := r.redact("plain " + testSecret); s != "plain "+testSecret {
		t.Errorf("after remove: %q", s)
	}
}

// The core's warnings about hole punching have the public addresses of other
// devices in them. Its info logs do too, but those are debug logs here.
func TestLogWriterHidesAddrs(t *testing.T) {
	rec := &recorder{level: slog.LevelDebug}
	w := newLogWriter(slog.New(rec), newRedactor())
	w.Write([]byte(`[WARN] x message=udp hole punching listener got peer connection socket=UdpPunchSocket { requested_remote_addr: 203.0.113.7:40000, .. }
[ERROR] x message=failed to resolve direct listener listener=Url { url: "udp://[2001:db8::7]:11010" } error=no answer from V4(203.0.113.7:40000).
Caused by: fe80::7%en0 or 203.0.113.7 gone after 12:34:56 in peers::peer of version 2.4.5
[INFO] x message=reconnected to udp://203.0.113.7:40000
`))
	want := []logged{
		{slog.LevelWarn, `udp hole punching listener got peer connection socket=UdpPunchSocket { requested_remote_addr: <address>, .. }`, "x"},
		{slog.LevelError, `failed to resolve direct listener listener=Url { url: "udp://[<address>]:11010" } error=no answer from V4(<address>).`, "x"},
		{slog.LevelError, `Caused by: <address> or <address> gone after 12:34:56 in peers::peer of version 2.4.5`, "x"},
		{slog.LevelDebug, `reconnected to udp://203.0.113.7:40000`, "x"},
	}
	got := rec.take()
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got  %+v\nwant %+v", got[i], want[i])
		}
	}
}

func TestRedactor(t *testing.T) {
	r := newRedactor()
	odd := "a\"b\\c\nd\x01é"
	removeOdd := r.add(odd)
	removeA := r.add("shared-secret")
	removeB := r.add("shared-secret")
	tests := []struct{ in, want string }{
		{"raw " + odd + " end", "raw <redacted> end"},
		{`debug "a\"b\\c\nd\u{1}é" end`, `debug "<redacted>" end`},
		{`json "a\"b\\c\nd\u0001é" end`, `json "<redacted>" end`},
		{`network_secret = "anything \" here"`, `network_secret = <redacted>`},
		{`network_secret: Some("not registered")`, `network_secret: Some(<redacted>)`},
		{"x shared-secret y", "x <redacted> y"},
	}
	for _, tt := range tests {
		if got := r.redact(tt.in); got != tt.want {
			t.Errorf("redact(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	removeOdd()
	removeA()
	if got := r.redact("shared-secret"); got != redacted {
		t.Errorf("one user left, got %q", got)
	}
	removeB()
	if got := r.redact("shared-secret"); got != "shared-secret" {
		t.Errorf("no users left, got %q", got)
	}
}

func TestGuestLevel(t *testing.T) {
	tests := []struct {
		level slog.Level
		want  corehost.LogLevel
	}{
		{LevelTrace - 4, corehost.LogLevelTrace},
		{LevelTrace, corehost.LogLevelDebug},
		{slog.LevelDebug, corehost.LogLevelInfo},
		{slog.LevelInfo, corehost.LogLevelWarn},
		{slog.LevelWarn, corehost.LogLevelWarn},
		{slog.LevelError, corehost.LogLevelError},
		{slog.LevelError + 1, corehost.LogLevelOff},
	}
	for _, tt := range tests {
		if got := guestLevel(slog.New(&recorder{level: tt.level})); got != tt.want {
			t.Errorf("guestLevel(%v) = %v, want %v", tt.level, got, tt.want)
		}
	}
	if got := guestLevel(nil); got != corehost.LogLevelOff {
		t.Errorf("guestLevel(nil) = %v", got)
	}
}
