package logs

import (
	"errors"
	"io/fs"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/liangbai2333/polynet/internal/files"
)

// ReadFile returns up to n of the most recent entries in the log file at path
// and in the files rotated from it, oldest first. It is for reading the log
// without the daemon that writes it. Lines that are not whole records are
// skipped. Times have the milliseconds that the file has.
//
// The error is fs.ErrNotExist if there is no log file.
func ReadFile(path string, n int) ([]Entry, error) {
	var out []Entry   // newest first
	var missing error // of the file itself
	found := false
	r := rotator{path: path}
	for i := 0; i <= DefaultBackups && len(out) < n; i++ {
		name := path
		if i > 0 {
			name = r.backup(i)
		}
		data, err := files.ReadFile(name)
		// The file itself is missing for a moment while it is rotated.
		if errors.Is(err, fs.ErrNotExist) {
			if i == 0 {
				missing = err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		found = true
		for rest := string(data); rest != "" && len(out) < n; {
			rest = strings.TrimSuffix(rest, "\n")
			start := strings.LastIndexByte(rest, '\n') + 1
			if e, ok := parseEntry(rest[start:]); ok {
				out = append(out, e)
			}
			rest = rest[:start]
		}
	}
	if !found {
		return nil, missing
	}
	slices.Reverse(out)
	return out, nil
}

// parseEntry parses a line that slog.TextHandler wrote: the time, the level
// and the message, followed by the attributes.
func parseEntry(line string) (e Entry, ok bool) {
	e.Attrs = map[string]string{}
	i := 0
	for ; line != ""; i++ {
		var key, value string
		if key, line, ok = token(line, "="); !ok {
			return e, false
		}
		if value, line, ok = token(line, " "); !ok {
			return e, false
		}
		var err error
		switch {
		case i == 0 && key == slog.TimeKey:
			e.Time, err = time.Parse(time.RFC3339Nano, value)
		case i == 1 && key == slog.LevelKey:
			err = e.Level.UnmarshalText([]byte(value))
		case i == 2 && key == slog.MessageKey:
			e.Message = value
		case i > 2:
			e.Attrs[key] = value
		default:
			return e, false
		}
		if err != nil {
			return e, false
		}
	}
	return e, i > 2
}

// token reads a key or a value from the start of s, quoted as a Go string if
// it needs to be, and then the separator after it, which the last value of a
// line does not have.
func token(s, sep string) (value, rest string, ok bool) {
	if strings.HasPrefix(s, `"`) {
		quoted, err := strconv.QuotedPrefix(s)
		if err != nil {
			return "", "", false
		}
		if value, err = strconv.Unquote(quoted); err != nil {
			return "", "", false
		}
		s = s[len(quoted):]
	} else {
		stop := " "
		if sep == "=" {
			stop = " =" // a space there means that this is not a record
		}
		end := strings.IndexAny(s, stop)
		if end < 0 {
			end = len(s)
		}
		if end == 0 {
			return "", "", false // an empty string is always quoted
		}
		value, s = s[:end], s[end:]
	}
	if rest, ok = strings.CutPrefix(s, sep); ok {
		return value, rest, true
	}
	return value, "", sep == " " && s == ""
}
