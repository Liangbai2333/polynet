package config

import (
	"bytes"
	"iter"
	"slices"

	"github.com/tailscale/hujson"
)

// group is the text between the brackets of an object or a list, taken apart
// so that entries can change, come and go. Taking it apart and putting it
// together again gives the same text. No operation loses a comment, and none
// touches an entry that it is not about: an entry that goes leaves its comments
// where they were, and one that moves takes them along.
//
// hujson.Value.Patch can do most of this too, but it drops comments.
type group struct {
	entries []entry
	open    hujson.Extra // behind the opening bracket, on the same line
	end     hujson.Extra // in front of the closing bracket
	comma   bool         // there is one behind the last entry

	// How a new entry is laid out.
	lines  bool   // like the others, on a line of its own that starts with indent
	indent string //
	gap    string // in front of it if it shares the line of another
	colon  string // behind the colon
	eol    string
}

// entry is a setting in an object or an element of a list.
type entry struct {
	lead  hujson.Extra // in front of it; starts with a line break if the entry starts a line
	name  hujson.Value // of a setting
	value hujson.Value
	rest  hujson.Extra // behind it and its comma, on the same line
}

func openObject(obj *hujson.Object, eol string) *group {
	g := &group{eol: eol}
	for _, m := range obj.Members {
		g.entries = append(g.entries, entry{lead: m.Name.BeforeExtra, name: m.Name, value: m.Value})
	}
	g.divide(obj.AfterExtra)
	return g
}

func openList(list *hujson.Array, eol string) *group {
	g := &group{eol: eol}
	for _, v := range list.Elements {
		lead := v.BeforeExtra
		v.BeforeExtra = nil
		g.entries = append(g.entries, entry{lead: lead, value: v})
	}
	g.divide(list.AfterExtra)
	return g
}

// object puts an object together again. The group is of no use afterwards.
func (g *group) object() *hujson.Object {
	obj := &hujson.Object{AfterExtra: g.join()}
	for _, e := range g.entries {
		e.name.BeforeExtra = e.lead
		obj.Members = append(obj.Members, hujson.ObjectMember{Name: e.name, Value: e.value})
	}
	return obj
}

// list is object for a list.
func (g *group) list() *hujson.Array {
	list := &hujson.Array{AfterExtra: g.join()}
	for _, e := range g.entries {
		e.value.BeforeExtra = e.lead
		list.Elements = append(list.Elements, e.value)
	}
	return list
}

// divide gives each entry what belongs to it of the text in front of the next
// one: the rest of its line. end is the text in front of the closing bracket.
func (g *group) divide(end hujson.Extra) {
	g.gap, g.colon = " ", " "
	rest := &g.open
	for i := range g.entries {
		e := &g.entries[i]
		if n := lineEnd(e.lead); n < len(e.lead) {
			*rest, e.lead = e.lead[:n], e.lead[n:]
			if !g.lines {
				g.indent, g.lines = lineIndent(e.lead)
			}
		}
		switch {
		case i == 0 && e.name.Value != nil && len(e.value.BeforeExtra) == 0:
			g.gap, g.colon = "", ""
		case i == 1 && len(e.lead) == 0:
			g.gap = ""
		case i == 1:
			g.gap = " "
		}
		rest = &e.rest
	}
	n := lineEnd(end)
	if n == len(end) {
		// With the bracket on the same line, a comment is about the last entry.
		n, _ = lastComment(end)
	}
	*rest, g.end = end[:n], end[n:]
	if n := len(g.entries); n > 0 {
		g.comma = g.entries[n-1].value.AfterExtra != nil
	}
}

// join undoes divide: it gives each entry's lead the rest of the line before,
// and returns the text in front of the closing bracket.
func (g *group) join() (end hujson.Extra) {
	if n := len(g.entries); n > 0 {
		// Without a comma, what is in front of it would bring one.
		last := &g.entries[n-1]
		switch {
		case g.comma && last.value.AfterExtra == nil:
			last.value.AfterExtra = hujson.Extra{}
		case !g.comma && last.value.AfterExtra != nil:
			last.rest = slices.Concat(last.value.AfterExtra, last.rest)
			last.value.AfterExtra = nil
		}
	}
	rest := g.open
	for i := range g.entries {
		e := &g.entries[i]
		e.lead, rest = g.connect(rest, e.lead, g.indent), e.rest
	}
	return g.connect(rest, g.end, "")
}

// connect returns rest and the lead behind it, with a line break in between if
// a comment would swallow what follows.
func (g *group) connect(rest, lead hujson.Extra, indent string) hujson.Extra {
	if n, line := lastComment(rest); line && n == len(rest) && !breaks(lead) {
		return slices.Concat(rest, hujson.Extra(g.eol+indent), trimLeft(lead))
	}
	return slices.Concat(rest, lead)
}

// layOut says how entries are laid out in a group that has none yet: on their
// own lines if the closing bracket has one, or else if outer has a line break,
// the text in front of what the group belongs to. unit is one level of
// indentation.
func (g *group) layOut(outer hujson.Extra, unit string) {
	if !breaks(g.end) {
		if lineEnd(outer) == len(outer) {
			return
		}
		indent, _ := lineIndent(outer)
		g.end = hujson.Extra(g.eol + indent)
	}
	indent, _ := lineIndent(g.end)
	g.lines, g.indent = true, indent+unit
}

// index returns where the setting called name is, or -1.
func (g *group) index(name string) int {
	return slices.IndexFunc(g.entries, func(e entry) bool { return e.name.Value.(hujson.Literal).String() == name })
}

// setting returns a new setting.
func (g *group) setting(name string, value hujson.ValueTrimmed) entry {
	return entry{
		name:  hujson.Value{Value: hujson.String(name)},
		value: hujson.Value{BeforeExtra: hujson.Extra(g.colon), Value: value},
	}
}

// insert puts e in front of entry i, or at the end.
func (g *group) insert(i int, e entry) {
	next, last := g.end, i == len(g.entries)
	if !last {
		next = g.entries[i].lead
	}
	if !hasComment(e.lead) {
		switch {
		case g.lines && (breaks(next) || last && i > 0 && breaks(g.entries[i-1].lead)):
			e.lead = hujson.Extra(g.eol + g.indent)
		case i > 0:
			e.lead = hujson.Extra(g.gap)
		default:
			e.lead = nil
		}
	}
	if i == 0 && !last && !breaks(next) {
		// Both are on the line of the bracket. What is behind that comes first.
		first := &g.entries[0]
		text := trimLeft(next)
		if len(e.lead) == 0 {
			e.lead = next[:len(next)-len(text)]
		}
		first.lead = slices.Concat(hujson.Extra(g.gap), text)
	}
	g.entries = slices.Insert(g.entries, i, e)
}

// drop removes entry i, but not the comments around and inside it.
func (g *group) drop(i int) {
	e := g.entries[i]
	g.entries = slices.Delete(g.entries, i, i+1)
	next, last, indent := &g.end, i == len(g.entries), ""
	if !last {
		next, indent = &g.entries[i].lead, g.indent
	}

	inner := []hujson.Extra{e.name.AfterExtra, e.value.BeforeExtra}
	if list, ok := e.value.Value.(*hujson.Array); ok {
		for _, v := range list.Elements {
			inner = append(inner, v.BeforeExtra, v.AfterExtra)
		}
		inner = append(inner, list.AfterExtra)
	}
	inner = append(inner, e.value.AfterExtra)
	if !hasComment(e.lead) && !slices.ContainsFunc(inner, hasComment) && !hasComment(e.rest) {
		// The next entry takes the place, unless it has a line of its own.
		switch {
		case last && i == 0 && !hasComment(g.open) && !hasComment(g.end):
			g.open, g.end = nil, nil // "{}" rather than a bracket on each line
		case last, i > 0 && (breaks(*next) || !breaks(e.lead)), breaks(*next) && hasComment(*next):
		default:
			*next = slices.Concat(e.lead, trimLeft(*next))
		}
		return
	}

	kept := slices.Clone(e.lead)
	for _, text := range inner {
		if n, line := lastComment(text); line {
			kept = append(append(kept, trimLeft(text[:n])...), g.eol+g.indent...)
		} else if n > 0 {
			kept = append(append(kept, trimLeft(text[:n])...), ' ')
		}
	}
	if len(kept) > 0 {
		e.rest = trimLeft(e.rest)
	}
	kept = append(kept, e.rest...)
	if n, _ := lastComment(kept); breaks(*next) {
		*next = slices.Concat(kept[:n], *next)
	} else {
		*next = g.connect(kept, trimLeft(*next), indent)
	}
}

// move moves the entry at from to before the one at to, which is an earlier
// one. Its comments go along.
func (g *group) move(from, to int) {
	e := g.entries[from]
	place := e.lead
	for start := range comments(place) {
		place = place[:start]
		break
	}
	g.entries[from] = entry{lead: place}
	g.drop(from)
	g.insert(to, e)
}

// setStrings makes want the elements of a list of strings. Those that stay keep
// their comments. An element that is new and has the place of one that goes
// takes that one's comments over: most likely, someone corrected it.
func (g *group) setStrings(want []string) {
	text := func(i int) string { return g.entries[i].value.Value.(hujson.Literal).String() }
	for i, s := range want {
		// find returns where s is now, of the elements that are not in place yet.
		find := func() int {
			for j := i; j < len(g.entries); j++ {
				if text(j) == s {
					return j
				}
			}
			return -1
		}
		for find() > i && !slices.Contains(want[i:], text(i)) {
			g.drop(i)
		}
		switch j := find(); {
		case j > i:
			g.move(j, i)
		case j == i:
		case i < len(g.entries) && !slices.Contains(want[i:], text(i)):
			g.entries[i].value.Value = hujson.String(s)
		default:
			g.insert(i, entry{value: hujson.Value{Value: hujson.String(s)}})
		}
	}
	for len(g.entries) > len(want) {
		g.drop(len(g.entries) - 1)
	}
}

// comments returns where each comment in e starts and ends. The line break
// behind a line comment does not belong to it, and may be missing in a part of
// a file.
func comments(e hujson.Extra) iter.Seq2[int, int] {
	return func(yield func(start, end int) bool) {
		for end := 0; ; {
			i := bytes.IndexByte(e[end:], '/')
			if i < 0 {
				return
			}
			start := end + i
			end = start + len("//")
			if e[start+1] == '*' {
				// Look behind the "/*", because "/*/" does not end the comment.
				end += bytes.Index(e[end:], []byte("*/")) + len("*/")
			} else if n := lineBreak(e[end:]); n >= 0 {
				end += n
			} else {
				end = len(e)
			}
			if !yield(start, end) {
				return
			}
		}
	}
}

// lineBreak returns where the first line break in b starts, or -1.
func lineBreak(b []byte) int {
	i := bytes.IndexByte(b, '\n')
	if i > 0 && b[i-1] == '\r' {
		i--
	}
	return i
}

func hasComment(e hujson.Extra) bool { return bytes.IndexByte(e, '/') >= 0 }

// lastComment returns where the last comment in e ends, or 0, and whether it
// is one that goes on until the line does.
func lastComment(e hujson.Extra) (end int, line bool) {
	for start, n := range comments(e) {
		end, line = n, e[start+1] == '/'
	}
	return end, line
}

// lineEnd returns where the first line break in e starts that is not inside a
// comment, or the length of e.
func lineEnd(e hujson.Extra) int {
	from := 0
	for start, end := range comments(e) {
		if i := lineBreak(e[from:start]); i >= 0 {
			return from + i
		}
		from = end
	}
	if i := lineBreak(e[from:]); i >= 0 {
		return from + i
	}
	return len(e)
}

// breaks reports whether e starts with a line break.
func breaks(e hujson.Extra) bool { return len(e) > 0 && lineEnd(e) == 0 }

// trimLeft returns e from its first comment on.
func trimLeft(e hujson.Extra) hujson.Extra { return bytes.TrimLeft(e, " \t\r\n") }
