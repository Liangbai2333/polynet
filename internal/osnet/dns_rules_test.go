package osnet

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

const testServer4 = "127.53.0.1"

// ruleFor is a rule as we write it.
func ruleFor(names ...string) rule {
	return rule{version: 1, names: names, servers: testServer4, options: 8}
}

func set(names ...string) domains {
	d := make(domains)
	for _, n := range names {
		d[n] = true
	}
	return d
}

func numbered(from, to int) domains {
	d := make(domains)
	for i := from; i < to; i++ {
		d[fmt.Sprintf("d%04d.example", i)] = true
	}
	return d
}

// covered returns the domains that have one of our rules. It fails the test if
// one has two, or if a rule is not as Windows wants it.
func covered(t *testing.T, rules ruleTable) domains {
	t.Helper()
	found := make(domains)
	for id, r := range rules.own() {
		if len(id) != 38 || len(r.names) < 1 || len(r.names) > 50 || r.version != 1 || r.servers != testServer4 || r.options != 8 {
			t.Fatalf("rule %s: %+v", id, r)
		}
		for _, n := range r.names {
			d, ok := strings.CutPrefix(n, ".")
			if !ok || found[d] {
				t.Fatalf("rule %s has %q, again: %v", id, n, found[d])
			}
			found[d] = true
		}
	}
	return found
}

func TestPlaceRules(t *testing.T) {
	const theirs = "{99999999-0000-0000-0000-000000000001}"
	first, second := ownRuleID(0), ownRuleID(1)
	for _, tt := range []struct {
		name          string
		now           ruleTable
		want          domains
		rules         ruleTable
		write, remove []string
	}{
		{name: "nothing", rules: ruleTable{}},
		{
			name: "the first ones", want: set("home", "a.example"),
			rules: ruleTable{first: ruleFor(".a.example", ".home")}, write: []string{first},
		},
		{
			name: "no change", now: ruleTable{first: ruleFor(".home", ".a.example")}, want: set("home", "a.example"),
			rules: ruleTable{first: ruleFor(".home", ".a.example")},
		},
		{
			name: "one more", now: ruleTable{first: ruleFor(".home")}, want: set("home", "a.example"),
			rules: ruleTable{first: ruleFor(".home", ".a.example")}, write: []string{first},
		},
		{
			name: "one less", now: ruleTable{first: ruleFor(".home", ".a.example")}, want: set("a.example"),
			rules: ruleTable{first: ruleFor(".a.example")}, write: []string{first},
		},
		{
			name: "none any more", now: ruleTable{first: ruleFor(".home"), second: ruleFor(".a.example")},
			rules: ruleTable{}, remove: []string{first, second},
		},
		{
			name: "a rule becomes empty", now: ruleTable{first: ruleFor(".home"), second: ruleFor(".a.example")}, want: set("a.example"),
			rules: ruleTable{second: ruleFor(".a.example")}, remove: []string{first},
		},
		{
			name: "somebody changed ours", now: ruleTable{first: {version: 1, names: []string{".home"}, servers: "192.0.2.1", options: 8}}, want: set("home"),
			rules: ruleTable{first: ruleFor(".home")}, write: []string{first},
		},
		{
			name: "half a rule", now: ruleTable{first: {version: 1}}, want: set("home"),
			rules: ruleTable{first: ruleFor(".home")}, write: []string{first},
		},
		{
			name: "a domain in two of ours", now: ruleTable{first: ruleFor(".home"), second: ruleFor(".home", ".a.example")}, want: set("home", "a.example"),
			rules: ruleTable{first: ruleFor(".home"), second: ruleFor(".a.example")}, write: []string{second},
		},
		{
			name: "somebody else's rules stay", now: ruleTable{theirs: ruleFor(".corp"), first: ruleFor(".home")},
			rules: ruleTable{}, remove: []string{first},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rules := tt.now.place(tt.want, testServer4)
			if !rules.equal(tt.rules) {
				t.Errorf("rules %+v, want %+v", rules, tt.rules)
			}
			if write, remove := tt.now.changes(rules); !slices.Equal(write, tt.write) || !slices.Equal(remove, tt.remove) {
				t.Errorf("write %q, remove %q, want %q and %q", write, remove, tt.write, tt.remove)
			}
		})
	}
}

// TestPlaceManyRules checks that rules are split, and that a domain that stays
// has a rule at every moment while they are written.
func TestPlaceManyRules(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	now := ruleTable{"{99999999-0000-0000-0000-000000000001}": ruleFor(".corp")}
	all := slices.Sorted(maps.Keys(numbered(0, 400)))
	old := make(domains)
	for step, n := range []int{50, 51, 1, 120, 120, 400, 399, 20, 0, 101} {
		want := make(domains)
		for _, i := range r.Perm(len(all))[:n] {
			want[all[i]] = true
		}
		rules := now.place(want, testServer4)
		if got := covered(t, rules); !maps.Equal(got, want) {
			t.Fatalf("step %d: %d domains have rules, want %d", step, len(got), len(want))
		}
		if step == 0 && len(rules) != 1 || step == 5 && len(rules) != 8 {
			t.Errorf("step %d: %d rules for %d domains", step, len(rules), n)
		}
		write, remove := now.changes(rules)
		check := func() {
			have := make(domains)
			for id, r := range now {
				if isOwnRule(id) {
					for _, name := range r.names {
						have[name[1:]] = true
					}
				}
			}
			for d := range want {
				if old[d] && !have[d] {
					t.Fatalf("step %d: %s has no rule for a moment", step, d)
				}
			}
		}
		for _, id := range write {
			now[id] = rules[id]
			check()
		}
		for _, id := range remove {
			delete(now, id)
			check()
		}
		if len(now) != len(rules)+1 {
			t.Fatalf("step %d: %d rules, want ours and one more", step, len(now))
		}
		old = want
	}
}

func TestOthersRules(t *testing.T) {
	const a, b = "{11111111-0000-0000-0000-000000000001}", "{5ABE529B-675B-4486-8459-25A634DACC23}"
	rules := ruleTable{
		ownRuleID(3): ruleFor(".home"),
		a:            {names: []string{".Tail0000.TS.net", ".corp.example.", ".", "nas.home", "lab", ""}, servers: "192.0.2.1"},
		b:            {names: []string{".10.in-addr.arpa"}},
	}
	if got, want := rules.others(), set("tail0000.ts.net", "corp.example", "10.in-addr.arpa"); !maps.Equal(got, want) {
		t.Errorf("others = %v, want %v", got, want)
	}
	if own := rules.own(); len(own) != 1 || !own[ownRuleID(3)].equal(ruleFor(".home")) {
		t.Errorf("own = %v", own)
	}
	if len(rules) != 3 {
		t.Errorf("own changed the table: %v", rules)
	}
	for _, id := range []string{a, b, "", "{706F6C79-6E65-7400-8000-000000000001}"} {
		if isOwnRule(id) {
			t.Errorf("%s counts as ours", id)
		}
	}
}

func TestSearchList(t *testing.T) {
	many := make([]string, 80)
	for i := range many {
		many[i] = fmt.Sprintf("s%d.example", i)
	}
	long := strings.Repeat(strings.Repeat("x", 60)+".", 4) + "example"
	for _, tt := range []struct {
		name string
		then []string
		want string
	}{
		{"nothing else", nil, "search.example"},
		{"empty ones", []string{"", ".", ""}, "search.example"},
		{"in order", []string{"b.example", "a.example"}, "search.example,b.example,a.example"},
		{"twice", []string{"lan", "a.example", "LAN", "lan."}, "search.example,lan,a.example"},
		{"ours too", []string{"lan", "Search.Example", "corp"}, "search.example,lan,corp"},
		{"long", []string{long, "a" + long, "b" + long, "c" + long, "d" + long}, "search.example," + long + ",a" + long + ",b" + long + ",c" + long + ",d" + long},
		{"too many", many, "search.example," + strings.Join(many[:49], ",")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := searchList(testSearch, tt.then)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if !ownSearchList(got, testSearch) {
				t.Errorf("%q does not count as ours", got)
			}
		})
	}
	for _, list := range []string{"", ",", "lan", "lan,search.example", "x.search.example,lan", "search.example.lan"} {
		if ownSearchList(list, testSearch) {
			t.Errorf("%q counts as ours", list)
		}
	}
	for _, list := range []string{"search.example", "Search.example, lan", " search.example lan"} {
		if !ownSearchList(list, testSearch) {
			t.Errorf("%q does not count as ours", list)
		}
		if ownSearchList(list, "") {
			t.Errorf("%q counts as ours without a search domain", list)
		}
	}
}

// TestSearchSettings checks what Windows would look for without our list.
func TestSearchSettings(t *testing.T) {
	adapters := [][]string{{"vpn.example", ""}, {"lan", "b.example", "c.example"}, {""}}
	for _, tt := range []struct {
		name string
		searchSettings
		want []string
	}{
		{"nothing", searchSettings{}, nil},
		{"only interfaces without one", searchSettings{adapters: [][]string{{""}, {}}}, []string{""}},
		{"interfaces", searchSettings{adapters: adapters}, []string{"vpn.example", "", "lan", "b.example", "c.example", ""}},
		{"the user's own list", searchSettings{user: "x.example, y.example", primary: "corp.example", adapters: adapters}, []string{"x.example", "y.example"}},
		{"an empty list of the user", searchSettings{user: " ,", adapters: [][]string{{"lan"}}}, []string{"lan"}},
		{"a primary domain", searchSettings{primary: "corp.example", adapters: [][]string{{"lan"}}}, []string{"corp.example", "lan"}},
		{"in a forest", searchSettings{primary: "a.b.Corp.example", forest: "corp.example", adapters: [][]string{{"lan"}}}, []string{"a.b.Corp.example", "b.Corp.example", "Corp.example", "lan"}},
		{"the forest's own domain", searchSettings{primary: "corp.example", forest: "corp.example"}, []string{"corp.example"}},
		{"another forest", searchSettings{primary: "a.xcorp.example", forest: "corp.example"}, []string{"a.xcorp.example"}},
	} {
		if got := tt.list(); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
