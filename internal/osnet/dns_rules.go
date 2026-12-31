package osnet

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// This file computes what dns_windows.go writes into the registry.

const (
	// maxRuleNames is how many names a rule may have. Windows does not document
	// a limit, but Tailscale found this one. Windows 11 (10.0.26300) took 120.
	maxRuleNames = 50

	// ownRules begins the IDs of our rules, which end with a number of four
	// digits. Whatever an earlier daemon left is found by it.
	ownRules = "{706F6C79-6E65-7400-8000-0000646E"
)

// rule is a rule of the Name Resolution Policy Table (NRPT), which says what
// DNS server Windows asks about what names.
type rule struct {
	version uint32
	names   []string // ".home" for home and all names in it, "nas.home" for that name only, "." for all names
	servers string   // their addresses, with ";" in between
	options uint32
}

func (r rule) equal(o rule) bool {
	return r.version == o.version && r.servers == o.servers && r.options == o.options && slices.Equal(r.names, o.names)
}

// ruleTable has the rules by their IDs, which are GUIDs in upper case.
type ruleTable map[string]rule

func ownRuleID(n int) string { return fmt.Sprintf("%s%04X}", ownRules, n) }

func isOwnRule(id string) bool { return strings.HasPrefix(id, ownRules) }

// own returns our rules.
func (t ruleTable) own() ruleTable {
	own := maps.Clone(t)
	maps.DeleteFunc(own, func(id string, _ rule) bool { return !isOwnRule(id) })
	return own
}

// others returns the domains that other programs have a rule for.
func (t ruleTable) others() domains {
	found := make(domains)
	for id, r := range t {
		if isOwnRule(id) {
			continue
		}
		for _, name := range r.names {
			if d, ok := strings.CutPrefix(name, "."); ok && d != "" {
				found[strings.ToLower(strings.TrimSuffix(d, "."))] = true
			}
		}
	}
	return found
}

// place returns our rules for the domains want. A domain that has a rule in t
// stays in it. So while one rule after another is written, none of these
// domains is without one.
func (t ruleTable) place(want domains, server string) ruleTable {
	rules := make(ruleTable)
	missing := maps.Clone(want)
	put := func(id, name string) {
		r := rules[id]
		r.names = append(r.names, name)
		rules[id] = r
	}
	own := t.own()
	for _, id := range slices.Sorted(maps.Keys(own)) {
		for _, name := range own[id].names {
			if d := strings.TrimPrefix(name, "."); missing[d] && len(rules[id].names) < maxRuleNames {
				put(id, name)
				delete(missing, d)
			}
		}
	}
	n := 0
	for _, d := range slices.Sorted(maps.Keys(missing)) {
		for len(rules[ownRuleID(n)].names) == maxRuleNames {
			n++
		}
		put(ownRuleID(n), "."+d)
	}
	for id, r := range rules {
		// Option 8 is for servers that are asked in plain DNS.
		r.version, r.servers, r.options = 1, server, 8
		rules[id] = r
	}
	return rules
}

// changes returns which of our rules to write and which to remove, so that t
// has those in want and no others of ours.
func (t ruleTable) changes(want ruleTable) (write, remove []string) {
	for id, r := range want {
		if old, ok := t[id]; !ok || !old.equal(r) {
			write = append(write, id)
		}
	}
	for id := range t.own() {
		if _, ok := want[id]; !ok {
			remove = append(remove, id)
		}
	}
	slices.Sort(write)
	slices.Sort(remove)
	return write, remove
}

func (t ruleTable) equal(o ruleTable) bool { return maps.EqualFunc(t, o, rule.equal) }

// maxSuffixes is how many suffixes of a search list Windows 11 uses, however
// long they are.
const maxSuffixes = 50

// suffixes returns the elements of a search list from the registry.
func suffixes(list string) []string {
	return strings.FieldsFunc(list, func(c rune) bool { return c == ',' || c == ' ' })
}

// ownSearchList reports whether we have written list: it begins with search.
func ownSearchList(list, search string) bool {
	s := suffixes(list)
	return len(s) > 0 && search != "" && strings.EqualFold(s[0], search)
}

// searchList returns the list that begins with search and goes on with the
// suffixes in then, as many as Windows uses.
func searchList(search string, then []string) string {
	list, n := search, 1
	seen := map[string]bool{strings.ToLower(search): true}
	for _, s := range then {
		s = strings.Trim(s, ".")
		if s == "" || seen[strings.ToLower(s)] {
			continue
		}
		if n == maxSuffixes {
			break
		}
		seen[strings.ToLower(s)] = true
		list += "," + s
		n++
	}
	return list
}

// searchSettings is what makes up the search list that Windows uses without
// one from us.
type searchSettings struct {
	user     string     // the list in the network settings, "" for none
	primary  string     // this computer's own domain
	forest   string     // the root of its Active Directory forest, "" if it is in none
	adapters [][]string // the suffixes of each connected interface, the preferred one first
}

// list returns that search list.
func (s searchSettings) list() []string {
	if user := suffixes(s.user); len(user) > 0 {
		return user
	}
	var list []string
	if s.primary != "" {
		list = append(list, s.primary)
		// Windows also looks in the domains above it, down to the forest's
		// ("devolution").
		if s.forest != "" && strings.HasSuffix(strings.ToLower(s.primary), "."+strings.ToLower(s.forest)) {
			for d := s.primary; len(d) > len(s.forest); {
				_, d, _ = strings.Cut(d, ".")
				list = append(list, d)
			}
		}
	}
	return append(list, slices.Concat(s.adapters...)...)
}
