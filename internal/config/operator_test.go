package config

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/filelock"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/problem"
)

func TestAddOperatorNewFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	path := filepath.Join(dir, "config.json")
	c, err := AddOperator(path, "alice")
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, "{\n  \"operators\": [\"alice\"]\n}\n", c)
	filestest.Private(t, path)
	filestest.Private(t, dir)
}

func TestAddOperatorLayouts(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"empty file", "", "{\n  \"operators\": [\"alice\"]\n}\n"},
		{"only comments", "// Polynet\n", "// Polynet\n{\n  \"operators\": [\"alice\"]\n}\n"},
		{"empty object", "{}\n", "{\n  \"operators\": [\"alice\"]\n}\n"},
		{"empty object with a comment", "{\n  // Later.\n}\n", "{\n  \"operators\": [\"alice\"]\n  // Later.\n}\n"},
		{
			"no operators",
			"// Mine.\n{\n  // Not the default.\n  \"fakeipRange\": \"10.200.0.0/16\", // restart\n  \"networks\": [],\n}\n",
			"// Mine.\n{\n  \"operators\": [\"alice\"],\n  // Not the default.\n  \"fakeipRange\": \"10.200.0.0/16\", // restart\n  \"networks\": [],\n}\n",
		},
		{"no operators, one line", `{"networks": []}`, `{"operators": ["alice"], "networks": []}`},
		{"no operators, no spaces", `{"networks":[]}`, `{"operators":["alice"],"networks":[]}`},
		{"no operators, tabs", "{\n\t\"networks\": []\n}\n", "{\n\t\"operators\": [\"alice\"],\n\t\"networks\": []\n}\n"},
		{"null", "{\n  \"operators\": null, // nobody\n}\n", "{\n  \"operators\": [\"alice\"], // nobody\n}\n"},
		{"empty list", "{\n  \"operators\": [], // nobody\n}\n", "{\n  \"operators\": [\"alice\"], // nobody\n}\n"},
		{"empty list over lines", "{\n  \"operators\": [\n    // Nobody.\n  ]\n}\n", "{\n  \"operators\": [\n    \"alice\"\n    // Nobody.\n  ]\n}\n"},
		{"empty list over lines, tabs", "{\n\t\"operators\": [\n\t]\n}\n", "{\n\t\"operators\": [\n\t\t\"alice\"\n\t]\n}\n"},
		{"another", `{"operators": ["bob"], "networks": []}`, `{"operators": ["bob", "alice"], "networks": []}`},
		{"another with a comma", `{"networks": [], "operators": [ "bob", ],}`, `{"networks": [], "operators": [ "bob", "alice", ],}`},
		{"others, no spaces", `{"operators":["bob","carol"]}`, `{"operators":["bob","carol","alice"]}`},
		{"a comment on the same line", `{"operators": ["bob" /* Bob */]}`, `{"operators": ["bob", /* Bob */ "alice"]}`},
		{
			"others over lines",
			"{\n  \"operators\": [\n    \"bob\",  // Bob\n    \"carol\"  // Carol\n    // End.\n  ],\n  \"networks\": []\n}\n",
			"{\n  \"operators\": [\n    \"bob\",  // Bob\n    \"carol\",  // Carol\n    \"alice\"\n    // End.\n  ],\n  \"networks\": []\n}\n",
		},
		{
			"others over lines with a comma",
			"{\n  \"operators\": [\n    \"bob\",\n    \"carol\", // Carol\n  ],\n}\n",
			"{\n  \"operators\": [\n    \"bob\",\n    \"carol\", // Carol\n    \"alice\",\n  ],\n}\n",
		},
		// Those that have nothing to change.
		{"there already", "{\n  \"operators\": [\"bob\", \"alice\" /* me */, ] }", ""},
		{"there already, escaped", `{"operators": ["\u0061lice"]}`, ""},
		{"there already, over lines", "{\n  \"operators\": [\n    \"alice\", // me\n    \"bob\"\n  ]\n}\n", ""},
	} {
		for eolName, eol := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
			t.Run(tt.name+", "+eolName, func(t *testing.T) {
				if eol == "\r\n" && (tt.name == "empty file" || tt.name == "only comments") {
					t.Skip("the object around the settings is ours, and so are its line breaks")
				}
				src, want := strings.ReplaceAll(tt.src, "\n", eol), strings.ReplaceAll(tt.want, "\n", eol)
				path := writeTemp(t, src)
				config, err := Load(path)
				if err != nil {
					t.Fatal(err)
				}
				before := stat(t, path)
				if tt.want == "" {
					want = src
				} else {
					config.Operators = append(config.Operators, "alice")
				}
				c, err := AddOperator(path, "alice")
				if err != nil {
					t.Fatal(err)
				}
				checkFile(t, path, want, c)
				if !reflect.DeepEqual(c, config) {
					t.Errorf("the configuration is %+v, want %+v", c, config)
				}
				after, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if same := os.SameFile(before, after); same != (tt.want == "") {
					t.Errorf("the file was written: %t", !same)
				}
				// Again: it is there now.
				if c, err = AddOperator(path, "alice"); err != nil {
					t.Fatal(err)
				}
				checkFile(t, path, want, c)
			})
		}
	}
}

func TestAddOperatorExample(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	c, err := AddOperator(path, "bob")
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, strings.Replace(orig, `["alice"],`, `["alice", "bob"],`, 1), c)
}

// TestAddOperatorRandom adds operators to random files, with comments and line
// breaks everywhere. All of the file is still there afterwards, in the same
// order.
func TestAddOperatorRandom(t *testing.T) {
	r := &texts{Rand: rand.New(rand.NewPCG(8, 5))}
	for range 1500 {
		r.comments, r.wild = 0, r.IntN(8)
		var members []string
		if r.IntN(4) > 0 {
			members = append(members, r.member("operators", r.pick("null", r.strings(r.some(3, "bob", "carol", "dave")))))
		}
		if r.IntN(2) > 0 {
			members = append(members, r.member("fakeipRange", `"10.200.0.0/16"`))
		}
		if r.IntN(2) > 0 {
			members = append(members, r.member("networks", r.enclose("[]", []string{`{"name": "home", "tailscale": {}}`})))
		}
		text := r.space() + r.enclose("{}", members) + r.space()
		for _, name := range []string{"alice", "bob", "erin"} {
			root, want, err := parse([]byte(text))
			if err != nil {
				t.Fatalf("%v in\n%s", err, text)
			}
			wantComments := commentsIn(&root)
			if !slices.Contains(want.Operators, name) {
				want.Operators = append(want.Operators, name)
				addOperator(&root, name)
			}
			after := string(root.Pack())
			rootAfter, got, err := parse([]byte(after))
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("adding %s to\n%s\ngives\n%s\nwhich is %+v, want %+v, %v", name, text, after, got, want, err)
			}
			if got := commentsIn(&rootAfter); !slices.Equal(got, wantComments) {
				t.Fatalf("adding %s to\n%s\ngives\n%s\nwith the comments\n%q, had\n%q", name, text, after, got, wantComments)
			}
			rest := []byte(after)
			for i := range len(text) {
				at := slices.Index(rest, text[i])
				// null is replaced.
				if at < 0 && !strings.Contains(text, "null") {
					t.Fatalf("adding %s to\n%s\ngives\n%s\nwithout %q", name, text, after, text[i:])
				}
				rest = rest[at+1:]
			}
			text = after
		}
	}
}

func TestAddOperatorErrors(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	for name, reason := range map[string]string{"": problem.ReasonMissing, "a/b": problem.ReasonInvalid, "-x": problem.ReasonInvalid} {
		_, err := AddOperator(path, name)
		checkProblem(t, err, problem.InvalidConfig, map[string]string{problem.ParamField: "operators[1]", problem.ParamReason: reason})
		checkUnchanged(t, path, orig)
	}

	const invalid = "{\n  \"colour\": \"blue\"\n}\n"
	path = writeTemp(t, invalid)
	_, err := AddOperator(path, "alice")
	if got := fieldReasons(problemsOf(t, err)); !slices.Equal(got, []string{"colour unknown_field"}) {
		t.Errorf("problems %q", got)
	}
	checkUnchanged(t, path, invalid)

	// A directory that is something else.
	_, err = AddOperator(filepath.Join(path, "config.json"), "alice")
	if _, ok := errors.AsType[*fs.PathError](err); !ok {
		t.Errorf("error %v", err)
	}
}

// TestConcurrentChanges has every function that changes the file run at the
// same time as the others. Each opens the directory itself, like another
// process would.
func TestConcurrentChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Polynet", "config.json") // not there yet
	const n = 12
	var all sync.WaitGroup
	do := func(_ *Config, err error) {
		if err != nil {
			t.Error(err)
		}
	}
	for i := range n {
		all.Go(func() { do(AddOperator(path, fmt.Sprintf("user%d", i))) })
		all.Go(func() {
			net := Network{Name: fmt.Sprintf("net%d", i), Tailscale: &Tailscale{}}
			do(AddNetwork(path, net))
			do(SetInbound(path, net.Name, true))
			do(SetPaused(path, net.Name, true))
			net.Tailscale.Hostname = "mac"
			do(UpdateNetwork(path, net))
			if i%3 == 0 {
				do(RemoveNetwork(path, net.Name))
			}
		})
	}
	all.Wait()
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if !slices.Contains(c.Operators, fmt.Sprintf("user%d", i)) {
			t.Errorf("user%d is lost", i)
		}
		want := Network{Name: fmt.Sprintf("net%d", i), Inbound: true, Paused: true, Tailscale: &Tailscale{Hostname: "mac"}}
		if there := slices.ContainsFunc(c.Networks, func(n Network) bool { return reflect.DeepEqual(n, want) }); there == (i%3 == 0) {
			t.Errorf("%s as it should be: %t", want.Name, there)
		}
	}
	if len(c.Operators) != n || len(c.Networks) != n-n/3 {
		t.Errorf("%d operators and %d networks", len(c.Operators), len(c.Networks))
	}
	checkNames(t, filepath.Dir(path), filepath.Base(path))
}

// TestRewriteWaits checks that a change waits for the lock of the directory
// before it reads the file, and lets go of it at the end, also after an error.
func TestRewriteWaits(t *testing.T) {
	path := writeTemp(t, "{}")
	d, err := openLock(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := filelock.Lock(d); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		_, err := AddOperator(path, "alice")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("AddOperator did not wait: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	writeOver(t, path, `{"operators": ["bob"]}`)
	if err := filelock.Unlock(d); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	free := func() {
		t.Helper()
		if err := filelock.TryLock(d); err != nil {
			t.Fatalf("the directory is still locked: %v", err)
		}
		filelock.Unlock(d)
	}
	free()
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(c.Operators, []string{"bob", "alice"}) {
		t.Errorf("operators %q", c.Operators)
	}
	if _, err := AddOperator(path, "not/a name"); err == nil {
		t.Error("no error")
	}
	free()
}
