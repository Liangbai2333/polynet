package config

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/liangbai2333/polynet/internal/problem"
)

// UpdateNetwork replaces the settings of the network called n.Name in the
// configuration file at path and returns the new configuration. If no network
// has that name, it returns network_not_found. n must be a network of the same
// kind; otherwise the error is an invalid_config about the network.
//
// n.Inbound and n.Paused do not count: SetInbound and SetPaused change those. An
// empty EasyTier secret means that the one in the file stays.
//
// Only what is different changes in the file, as by Network.Equal: a setting
// that still means the same stays as it is written. A new value takes the place
// of the old one, an optional setting that is empty now goes, and one that was
// not there is added behind the one that comes before it in Tailscale or
// EasyTier. All comments stay. As with AddNetwork, the result must pass
// validation, or nothing is written.
func UpdateNetwork(path string, n Network) (*Config, error) {
	return rewrite(path, func(root *hujson.Value, c *Config) error { return updateNetwork(root, c, n) })
}

// updateNetwork is UpdateNetwork for the file with the syntax tree root and the
// content c.
func updateNetwork(root *hujson.Value, c *Config, n Network) error {
	i := slices.IndexFunc(c.Networks, func(old Network) bool { return old.Name == n.Name })
	if i < 0 {
		return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: n.Name})
	}
	old := c.Networks[i]
	var ps problems
	switch {
	case (n.Tailscale == nil) == (n.EasyTier == nil):
		ps.add(index("networks", i), problem.ReasonKindCount)
	case (n.Tailscale == nil) != (old.Tailscale == nil):
		ps.add(index("networks", i), problem.ReasonOtherKind)
	case n.Tailscale != nil:
		updateSettings(root, i, "tailscale", *old.Tailscale, *n.Tailscale)
	default:
		now := *n.EasyTier
		if now.NetworkSecret == "" {
			now.NetworkSecret = old.EasyTier.NetworkSecret
		}
		updateSettings(root, i, "easytier", *old.EasyTier, now)
	}
	return ps.err()
}

// updateSettings changes the settings in the object kind of element i of the
// root object's "networks" from old to now.
func updateSettings[T interface{ spelledOut() T }](root *hujson.Value, i int, kind string, old, now T) {
	network := networkAt(root, i)
	member := &network.Members[memberIndex(network, kind)]
	eol := fileLineBreak(root)
	unit := levelUnit(network.AfterExtra, member.Name.BeforeExtra)
	g := openObject(member.Value.Value.(*hujson.Object), eol)

	was, is := reflect.ValueOf(old.spelledOut()), reflect.ValueOf(now.spelledOut())
	var gone []string
	behind := 0 // where a setting goes that is not there yet
	for f, v := range reflect.ValueOf(now).Fields() {
		key, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		at := g.index(key)
		if at >= 0 {
			behind = at + 1
		}
		if reflect.DeepEqual(was.FieldByIndex(f.Index).Interface(), is.FieldByIndex(f.Index).Interface()) {
			continue
		}
		if options == "omitempty" && (v.IsZero() || v.Kind() == reflect.Slice && v.Len() == 0) {
			gone = append(gone, key)
			continue
		}
		var value hujson.ValueTrimmed
		switch v := v.Interface().(type) {
		case string:
			value = hujson.String(v)
		case *bool:
			value = hujson.Bool(*v)
		case []string:
			list := new(hujson.Array)
			if at >= 0 && g.entries[at].value.Value.Kind() == '[' { // not null
				list = g.entries[at].value.Value.(*hujson.Array)
			}
			elements := openList(list, eol)
			if len(elements.entries) == 0 {
				elements.layOut(nil, unit)
			}
			elements.setStrings(v)
			value = elements.list()
		default:
			// Tailscale and EasyTier only have the types above;
			// TestUpdateEverySetting keeps it that way.
			panic(fmt.Sprintf("config: cannot write a %T", v))
		}
		if at >= 0 {
			g.entries[at].value.Value = value
			continue
		}
		if len(g.entries) == 0 {
			g.layOut(member.Name.BeforeExtra, unit)
		}
		g.insert(behind, g.setting(key, value))
		behind++
	}
	// Last, so that the new ones find the layout and the comments as they were.
	for _, key := range gone {
		if at := g.index(key); at >= 0 {
			g.drop(at)
		}
	}
	member.Value.Value = g.object()
}

// levelUnit guesses one level of indentation from what is in front of an
// object's closing bracket (outer) and in front of one of its settings (inner).
func levelUnit(outer, inner hujson.Extra) string {
	in, _ := lineIndent(inner)
	if out, ok := lineIndent(outer); ok && len(in) > len(out) && strings.HasPrefix(in, out) {
		return in[len(out):]
	}
	if strings.HasPrefix(in, "\t") {
		return "\t"
	}
	return "  "
}
