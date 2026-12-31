package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"regexp"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Load reads and validates the configuration file at path. A missing file
// is an empty configuration, as before the first network is added.
//
// A file that is not valid HuJSON or fails validation gives a
// *problem.Error with every problem found; see Parse. Other errors, like
// a file that cannot be read, are returned as they are.
func Load(path string) (*Config, error) {
	data, err := files.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse parses and validates a configuration file's content. Content
// without a value, only whitespace and comments, is an empty configuration.
//
// On failure it returns a *problem.Error with one invalid_config problem
// per bad setting: unknown settings, values of the wrong JSON type, and the
// validation rules (Config.Validate). A null value is the same as leaving
// the setting out. Syntax errors, including a name that appears twice in
// one object, have reason "syntax" and a detail saying where.
func Parse(data []byte) (*Config, error) {
	_, c, err := parse(data)
	return c, err
}

// parse is Parse, also returning the syntax tree for rewriting. Content
// without a value gives the tree of an empty object, keeping the comments.
func parse(data []byte) (hujson.Value, *Config, error) {
	root, err := parseTree(data)
	if err != nil {
		var ps problems
		ps.addSyntax(syntaxDetail(err))
		return root, nil, ps.err()
	}

	ck := checker{src: data}
	if root.Value.Kind() != '{' {
		ck.wrongType("")
		return root, nil, ck.ps.err()
	}
	ck.check(&root, reflect.TypeFor[Config](), "")

	std := root.Clone()
	std.Standardize()
	c := new(Config)
	// The checker reported any type errors with their paths; Unmarshal
	// skips such values and fills in the rest, so validation below still
	// finds the other problems. Without type errors it cannot fail; if it does
	// anyway, its error may quote the file, secrets included.
	if err := json.Unmarshal(std.Pack(), c); err != nil && len(ck.ps) == 0 {
		return root, nil, fmt.Errorf("config: decoding checked file: unexpected %T", err)
	}

	ps := ck.ps
	var vs problems
	c.validate(&vs)
	for _, p := range vs {
		if !ck.related(p.Params[problem.ParamField]) {
			ps = append(ps, p)
		}
	}
	if err := ps.err(); err != nil {
		return root, nil, err
	}
	return root, c, nil
}

// parseTree parses HuJSON. Content without a value gives an empty object
// that keeps the content as its leading comments.
func parseTree(data []byte) (hujson.Value, error) {
	root, err := hujson.Parse(data)
	if err == nil {
		return root, nil
	}
	trimmed := bytes.TrimRight(data, " \t\r\n")
	padded := []byte("{}")
	if len(trimmed) > 0 {
		padded = append(trimmed[:len(trimmed):len(trimmed)], "\n{}"...)
	}
	// If data is only whitespace and comments, appending a value makes it
	// parse, and the value starts right after data.
	v, err2 := hujson.Parse(padded)
	if err2 != nil || v.StartOffset != len(padded)-len("{}") {
		return root, err
	}
	v.AfterExtra = hujson.Extra("\n")
	return v, nil
}

var (
	// hujson quotes the offending literal or character in its errors. They
	// may be part of a network secret, so syntaxDetail removes them.
	literalInError   = regexp.MustCompile(`(?s)invalid literal: .*`)
	characterInError = regexp.MustCompile(`invalid character '(?:[^'\\]|\\'|\\[^']*)'`)
)

// syntaxDetail returns the parser's description of err, with line and
// column, minus any text quoted from the file.
func syntaxDetail(err error) string {
	s := strings.TrimPrefix(err.Error(), "hujson: ")
	s = literalInError.ReplaceAllLiteralString(s, "invalid literal")
	return characterInError.ReplaceAllLiteralString(s, "invalid character")
}

// checker walks the syntax tree against the Go types of Config, so that
// unknown settings and values of the wrong JSON type are reported with
// their paths. encoding/json reports neither with a path.
type checker struct {
	src       []byte
	ps        problems
	wrongPath []string
}

// check checks v, the setting at path, against the type t.
func (ck *checker) check(v *hujson.Value, t reflect.Type, path string) {
	kind := v.Value.Kind()
	if kind == 'n' {
		return // null is the same as leaving the setting out
	}
	switch t.Kind() {
	case reflect.Pointer:
		ck.check(v, t.Elem(), path)
	case reflect.String:
		if kind != '"' {
			ck.wrongType(path)
		}
	case reflect.Bool:
		if kind != 't' && kind != 'f' {
			ck.wrongType(path)
		}
	case reflect.Slice:
		arr, ok := v.Value.(*hujson.Array)
		if !ok {
			ck.wrongType(path)
			return
		}
		for i := range arr.Elements {
			ck.check(&arr.Elements[i], t.Elem(), index(path, i))
		}
	case reflect.Struct:
		obj, ok := v.Value.(*hujson.Object)
		if !ok {
			ck.wrongType(path)
			return
		}
		fields := jsonFields(t)
		seen := make(map[string]bool, len(obj.Members))
		for i := range obj.Members {
			m := &obj.Members[i]
			name := m.Name.Value.(hujson.Literal).String()
			if seen[name] {
				line, col := ck.position(m.Name.StartOffset)
				ck.ps.addSyntax(fmt.Sprintf("line %d, column %d: duplicate name %q", line, col, member(path, name)))
				continue
			}
			seen[name] = true
			ft, ok := fields[name]
			if !ok {
				ck.ps.add(member(path, name), problem.ReasonUnknownField)
				continue
			}
			ck.check(&m.Value, ft, member(path, name))
		}
	default:
		// Config only has the kinds above; TestCheckerKnowsConfigTypes
		// keeps it that way.
		panic("config: no check for " + t.String())
	}
}

func (ck *checker) wrongType(path string) {
	ck.ps.add(path, problem.ReasonWrongType)
	ck.wrongPath = append(ck.wrongPath, path)
}

// related reports whether the setting at path is or is inside a setting
// with a value of the wrong type. Validation problems there follow from the
// type error, which is already reported: a "peers" that is not a list is
// not also missing. (A "tailscale" that is not an object does not make its
// network lack a kind either: encoding/json still sets the pointer.)
func (ck *checker) related(path string) bool {
	for _, w := range ck.wrongPath {
		if isUnder(path, w) {
			return true
		}
	}
	return false
}

// position returns the 1-based line and column of offset in the source.
func (ck *checker) position(offset int) (line, col int) {
	before := ck.src[:offset]
	line = 1 + bytes.Count(before, []byte("\n"))
	col = 1 + offset - (bytes.LastIndexByte(before, '\n') + 1)
	return line, col
}

// jsonFields maps the JSON names of struct type t's fields to their types.
func jsonFields(t reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, t.NumField())
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.IsExported() && name != "" && name != "-" {
			fields[name] = f.Type
		}
	}
	return fields
}
