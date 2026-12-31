package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/liangbai2333/polynet/internal/filelock"
	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/problem"
)

// AddNetwork appends n to the networks in the configuration file at path
// and returns the new configuration. The file need not exist.
//
// The file is patched in place: comments, formatting and every other
// setting stay as they were. The result must pass validation; otherwise
// nothing is written and the error is the validation's *problem.Error, as
// it is when the current file is already invalid. A network with the same
// name gives network_exists.
//
// It can be called at any time, like the other functions that change the file:
// a change waits for those that others are making, also in other processes. The
// daemon makes nearly all of them; 'polynet install' calls AddOperator, and
// Backup.Restore when it goes back to the version before.
func AddNetwork(path string, n Network) (*Config, error) {
	return rewrite(path, func(root *hujson.Value, c *Config) error {
		for _, old := range c.Networks {
			if old.Name == n.Name {
				return problem.New(problem.NetworkExists, map[string]string{problem.ParamNetwork: n.Name})
			}
		}
		return appendNetwork(root, n)
	})
}

// RemoveNetwork removes the network with the given name from the
// configuration file at path and returns the new configuration. If no
// network has that name, it returns network_not_found. Comments next to
// the network go with it; the rest of the file stays as it was.
func RemoveNetwork(path, name string) (*Config, error) {
	return rewrite(path, func(root *hujson.Value, c *Config) error {
		for i, n := range c.Networks {
			if n.Name == name {
				return removeNetwork(root, i)
			}
		}
		return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
	})
}

// SetInbound sets whether the devices of the network with the given name may
// connect to this one, in the configuration file at path, and returns the new
// configuration. If no network has that name, it returns network_not_found.
// The rest of the file stays as it was, and so does all of it if there is
// nothing to change.
func SetInbound(path, name string, inbound bool) (*Config, error) {
	return setSwitch(path, name, "inbound", inbound, func(n Network) bool { return n.Inbound })
}

// SetPaused sets whether the network with the given name is paused, like
// SetInbound.
func SetPaused(path, name string, paused bool) (*Config, error) {
	return setSwitch(path, name, "paused", paused, func(n Network) bool { return n.Paused })
}

// setSwitch sets the setting key of the network with the given name, which is
// on or off. is returns what it is now.
func setSwitch(path, name, key string, on bool, is func(Network) bool) (*Config, error) {
	return rewrite(path, func(root *hujson.Value, c *Config) error {
		for i, n := range c.Networks {
			if n.Name != name {
				continue
			}
			if is(n) != on {
				setBool(root, i, key, on)
			}
			return nil
		}
		return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
	})
}

// AddOperator adds the user called name to the operators in the configuration
// file at path and returns the new configuration. The file need not exist. If
// name is one of them already, the file stays as it is. Otherwise, everything
// else in it does, as with AddNetwork.
func AddOperator(path, name string) (*Config, error) {
	return rewrite(path, func(root *hujson.Value, c *Config) error {
		if !slices.Contains(c.Operators, name) {
			addOperator(root, name)
		}
		return nil
	})
}

// rewrite reads and validates the file at path, lets edit change its
// syntax tree, validates the result and writes it. Nobody else changes the file
// between reading and writing: rewrite has the lock of its directory.
func rewrite(path string, edit func(root *hujson.Value, c *Config) error) (*Config, error) {
	unlock, err := lockDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer unlock()
	data, err := files.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	root, c, err := parse(data)
	if err != nil {
		return nil, err
	}
	if err := edit(&root, c); err != nil {
		return nil, err
	}
	out := root.Pack()
	if bytes.Equal(out, data) {
		return c, nil
	}
	c, err = Parse(out)
	if err != nil {
		return nil, err
	}
	if err := files.WriteFile(path, out); err != nil {
		return nil, err
	}
	return c, nil
}

// lockDir keeps others that call it for dir waiting until unlock is called, in
// this process and in others. It creates dir if it is missing. The lock is not on
// the configuration file because files.WriteFile replaces that. Only those who can read
// the directory can take it, which is root for the installed service.
func lockDir(dir string) (unlock func(), err error) {
	if err := files.MkdirAll(dir); err != nil {
		return nil, err
	}
	d, err := openLock(dir)
	if err != nil {
		return nil, err
	}
	if err := filelock.Lock(d); err != nil {
		d.Close()
		return nil, err
	}
	return func() {
		filelock.Unlock(d)
		d.Close()
	}, nil
}

// addOperator adds name at the end of the root object's "operators". If there
// is no such list, it becomes the first setting.
func addOperator(root *hujson.Value, name string) {
	obj := root.Value.(*hujson.Object)
	eol, unit := fileLineBreak(root), "  "
	if len(obj.Members) > 0 {
		unit = levelUnit(obj.AfterExtra, obj.Members[0].Name.BeforeExtra)
	}
	settings := openObject(obj, eol)
	at := settings.index("operators")
	if at < 0 {
		if len(settings.entries) == 0 {
			settings.layOut(hujson.Extra(eol), unit)
		}
		at = 0
		settings.insert(at, settings.setting("operators", new(hujson.Array)))
	}
	value := &settings.entries[at].value
	list, ok := value.Value.(*hujson.Array)
	if !ok { // null
		list = new(hujson.Array)
	}
	names := openList(list, eol)
	if len(names.entries) == 0 {
		names.layOut(nil, unit)
	}
	names.insert(len(names.entries), entry{value: hujson.Value{Value: hujson.String(name)}})
	value.Value = names.list()
	root.Value = settings.object()
}

// appendNetwork adds n at the end of the root object's "networks", creating
// the list if needed. The new text is indented like its surroundings.
func appendNetwork(root *hujson.Value, n Network) error {
	obj := root.Value.(*hujson.Object)
	i := memberIndex(obj, "networks")
	var list *hujson.Array
	if i >= 0 {
		list, _ = obj.Members[i].Value.Value.(*hujson.Array) // nil if null
	}

	if list != nil && len(list.Elements) > 0 {
		// Indent like the last element.
		last := &list.Elements[len(list.Elements)-1]
		indent, multiline := lineIndent(last.BeforeExtra)
		unit := indentUnit(obj.Members[i].Name.BeforeExtra, indent)
		value, err := networkJSON(n, indent, unit, multiline)
		if err != nil {
			return err
		}
		trailingComma := last.AfterExtra != nil
		if err := patch(root, "add", "/networks/-", value); err != nil {
			return err
		}
		added := &list.Elements[len(list.Elements)-1]
		if multiline {
			added.BeforeExtra = startLine(added.BeforeExtra, indent)
		} else {
			added.BeforeExtra = append(added.BeforeExtra, ' ')
		}
		if trailingComma {
			added.AfterExtra = hujson.Extra{}
		}
		return nil
	}

	if list != nil {
		// An empty list: put the network on its own line inside it.
		outer, _ := lineIndent(obj.Members[i].Name.BeforeExtra)
		indent := outer + defaultUnit(outer)
		value, err := networkJSON(n, indent, defaultUnit(outer), true)
		if err != nil {
			return err
		}
		if err := patch(root, "add", "/networks/-", value); err != nil {
			return err
		}
		added := &list.Elements[0]
		added.BeforeExtra = startLine(added.BeforeExtra, indent)
		list.AfterExtra = endLine(list.AfterExtra, outer)
		return nil
	}

	// No list, or null: add or replace the member with a new list.
	var outer string
	switch {
	case i >= 0:
		outer, _ = lineIndent(obj.Members[i].Name.BeforeExtra)
	case len(obj.Members) > 0:
		outer, _ = lineIndent(obj.Members[len(obj.Members)-1].Name.BeforeExtra)
	default:
		outer = "  "
	}
	unit := defaultUnit(outer)
	elem, err := networkJSON(n, outer+unit, unit, true)
	if err != nil {
		return err
	}
	value := "[\n" + outer + unit + elem + "\n" + outer + "]"
	trailingComma := len(obj.Members) > 0 && obj.Members[len(obj.Members)-1].Value.AfterExtra != nil
	if err := patch(root, "add", "/networks", value); err != nil {
		return err
	}
	if i < 0 {
		m := &obj.Members[len(obj.Members)-1]
		m.Name.BeforeExtra = startLine(m.Name.BeforeExtra, outer)
		m.Value.BeforeExtra = hujson.Extra(" ")
		if trailingComma {
			m.Value.AfterExtra = hujson.Extra{}
		}
		obj.AfterExtra = endLine(obj.AfterExtra, "")
	}
	return nil
}

// removeNetwork removes element i of the root object's "networks".
func removeNetwork(root *hujson.Value, i int) error {
	obj := root.Value.(*hujson.Object)
	list := obj.Members[memberIndex(obj, "networks")].Value.Value.(*hujson.Array)
	trailingComma := list.Elements[len(list.Elements)-1].AfterExtra != nil
	if err := patch(root, "remove", "/networks/"+strconv.Itoa(i), ""); err != nil {
		return err
	}
	switch {
	case len(list.Elements) == 0 && len(bytes.TrimSpace(list.AfterExtra)) == 0:
		list.AfterExtra = nil // "[]" rather than a bracket on each line
	case len(list.Elements) > 0 && trailingComma:
		if last := &list.Elements[len(list.Elements)-1]; last.AfterExtra == nil {
			last.AfterExtra = hujson.Extra{}
		}
	}
	return nil
}

// setBool sets the setting key of element i of the root object's "networks".
// If it is not there, it goes behind "name", and a comment at the end of that
// line stays there.
func setBool(root *hujson.Value, i int, key string, value bool) {
	network := networkAt(root, i)
	if j := memberIndex(network, key); j >= 0 {
		network.Members[j].Value.Value = hujson.Bool(value)
		return
	}
	g := openObject(network, fileLineBreak(root))
	g.insert(g.index("name")+1, g.setting(key, hujson.Bool(value)))
	*network = *g.object()
}

// networkAt returns element i of the root object's "networks".
func networkAt(root *hujson.Value, i int) *hujson.Object {
	obj := root.Value.(*hujson.Object)
	list := obj.Members[memberIndex(obj, "networks")].Value.Value.(*hujson.Array)
	return list.Elements[i].Value.(*hujson.Object)
}

// fileLineBreak returns how lines end in the file: as the first one does.
func fileLineBreak(root *hujson.Value) string {
	text := root.Pack() // no line breaks in strings
	if i := lineBreak(text); i >= 0 && text[i] == '\r' {
		return "\r\n"
	}
	return "\n"
}

// patch applies one RFC 6902 operation to root. value is HuJSON text, or
// empty for "remove".
func patch(root *hujson.Value, op, path, value string) error {
	p := `[{"op": "` + op + `", "path": ` + strconv.Quote(path)
	if value != "" {
		p += `, "value": ` + value
	}
	return root.Patch([]byte(p + `}]`))
}

// networkJSON returns n as JSON. If multiline, objects are spread over
// lines, the lines after the first start with indent and nesting adds unit;
// lists of strings stay on one line, like "peers" in the documentation.
// Otherwise it is all on one line.
func networkJSON(n Network, indent, unit string, multiline bool) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if multiline {
		enc.SetIndent(indent, unit)
	}
	if err := enc.Encode(n); err != nil {
		return "", err
	}
	v, err := hujson.Parse(b.Bytes())
	if err != nil {
		return "", err
	}
	v.AfterExtra = nil
	for x := range v.All() {
		arr, ok := x.Value.(*hujson.Array)
		if !ok || !onlyLiterals(arr) {
			continue
		}
		for i := range arr.Elements {
			arr.Elements[i].BeforeExtra = nil
			if i > 0 {
				arr.Elements[i].BeforeExtra = hujson.Extra(" ")
			}
		}
		arr.AfterExtra = nil
	}
	return v.String(), nil
}

func onlyLiterals(arr *hujson.Array) bool {
	for _, e := range arr.Elements {
		if _, ok := e.Value.(hujson.Literal); !ok {
			return false
		}
	}
	return true
}

func memberIndex(obj *hujson.Object, name string) int {
	for i, m := range obj.Members {
		if m.Name.Value.(hujson.Literal).String() == name {
			return i
		}
	}
	return -1
}

// lineIndent returns the spaces and tabs that start the last line of e, and
// whether e has a line break at all.
func lineIndent(e hujson.Extra) (indent string, ok bool) {
	i := bytes.LastIndexByte(e, '\n')
	if i < 0 {
		return "", false
	}
	rest := e[i+1:]
	return string(rest[:len(rest)-len(bytes.TrimLeft(rest, " \t"))]), true
}

// indentUnit guesses one level of indentation from the indentation of a
// list's name (outerExtra) and of its elements (inner).
func indentUnit(outerExtra hujson.Extra, inner string) string {
	outer, ok := lineIndent(outerExtra)
	if ok && len(inner) > len(outer) && strings.HasPrefix(inner, outer) {
		return inner[len(outer):]
	}
	return defaultUnit(inner)
}

// defaultUnit guesses one level of indentation from the indentation of a
// top-level setting: the same, since the root object is not indented, or
// two spaces.
func defaultUnit(outer string) string {
	if outer == "" {
		return "  "
	}
	return outer
}

// startLine makes e end with a line break and indent, so that what follows
// starts a new line. Comments in e stay.
func startLine(e hujson.Extra, indent string) hujson.Extra {
	e = bytes.TrimRight(e, " \t")
	if !bytes.HasSuffix(e, []byte("\n")) {
		e = append(e, '\n')
	}
	return append(e, indent...)
}

// endLine puts what follows e, a closing bracket, on its own line with
// indent, unless it already is on its own line.
func endLine(e hujson.Extra, indent string) hujson.Extra {
	if bytes.IndexByte(e, '\n') >= 0 {
		return e
	}
	return startLine(e, indent)
}
