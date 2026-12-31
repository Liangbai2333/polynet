package logs

import (
	"context"
	"log/slog"
	"slices"
	"time"
)

// handler sends each record to the file, formatted by slog.TextHandler, and
// keeps it in memory as an Entry.
type handler struct {
	log  *Log
	text slog.Handler

	prefix string // the open groups, each followed by "."
	attrs  []kv   // from WithAttrs, flattened
}

type kv struct{ key, value string }

func (h *handler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.log.opts.Level.Level()
}

func (h *handler) Handle(ctx context.Context, r slog.Record) error {
	e := Entry{
		Time:    r.Time,
		Level:   r.Level,
		Message: r.Message,
		Attrs:   make(map[string]string, len(h.attrs)+r.NumAttrs()),
	}
	for _, a := range h.attrs {
		e.Attrs[a.key] = a.value
	}
	r.Attrs(func(a slog.Attr) bool {
		flatten(h.prefix, a, func(k, v string) { e.Attrs[k] = v })
		return true
	})
	h.log.add(e)
	return h.text.Handle(ctx, r)
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	h2 := *h
	h2.text = h.text.WithAttrs(attrs)
	h2.attrs = slices.Clip(h.attrs)
	for _, a := range attrs {
		flatten(h.prefix, a, func(k, v string) { h2.attrs = append(h2.attrs, kv{k, v}) })
	}
	return &h2
}

func (h *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	h2 := *h
	h2.text = h.text.WithGroup(name)
	h2.prefix = h.prefix + name + "."
	return &h2
}

// flatten calls add for a and, if a is a group, for its members, with keys
// joined by dots, following the rules of slog.Handler: values are resolved,
// empty attributes and empty groups are dropped, and groups without a key
// are inlined.
func flatten(prefix string, a slog.Attr, add func(key, value string)) {
	a.Value = a.Value.Resolve()
	if a.Equal(slog.Attr{}) {
		return
	}
	if a.Value.Kind() != slog.KindGroup {
		add(prefix+a.Key, valueString(a.Value))
		return
	}
	if a.Key != "" {
		prefix += a.Key + "."
	}
	for _, m := range a.Value.Group() {
		flatten(prefix, m, add)
	}
}

// valueString formats v for Entry.Attrs: a time in RFC 3339 with
// nanoseconds, anything else as fmt.Sprint does.
func valueString(v slog.Value) string {
	if v.Kind() == slog.KindTime {
		return v.Time().Format(time.RFC3339Nano)
	}
	return v.String()
}
