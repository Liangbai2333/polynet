package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/problem"
)

// exampleConfig is testdata/example.hujson.
var exampleConfig = &Config{
	Operators:   []string{"alice"},
	FakeipRange: "198.19.0.0/18",
	Networks: []Network{
		{Name: "home", Inbound: true, Tailscale: &Tailscale{AcceptRoutes: new(true)}},
		{Name: "lab", EasyTier: &EasyTier{
			NetworkName:   "lab",
			NetworkSecret: "…",
			Peers:         []string{"tcp://node.example.com:11010"},
			IPv4:          "10.144.144.5/24",
			AcceptRoutes:  new(true),
			PublicRoutes:  []string{"203.0.113.0/24"},
		}},
	},
}

func TestLoadExample(t *testing.T) {
	c, err := Load(filepath.Join("testdata", "example.hujson"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c, exampleConfig) {
		t.Errorf("Load = %+v, want %+v", c, exampleConfig)
	}
}

func TestLoadMissingFile(t *testing.T) {
	c, err := Load(filepath.Join(t.TempDir(), "none", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Networks) != 0 || len(c.Operators) != 0 {
		t.Errorf("Load = %+v, want an empty configuration", c)
	}
}

func TestLoadUnreadable(t *testing.T) {
	// A directory where the file should be: an error, not an empty
	// configuration or a problem.
	_, err := Load(t.TempDir())
	var pe *problem.Error
	if err == nil || errors.As(err, &pe) {
		t.Errorf("Load(directory) = %v, want a plain error", err)
	}
}

func TestParseNoValue(t *testing.T) {
	for _, src := range []string{"", " \n\t", "// nothing yet", "/* a */\n// b\n"} {
		c, err := Parse([]byte(src))
		if err != nil {
			t.Errorf("Parse(%q): %v", src, err)
			continue
		}
		if len(c.Networks) != 0 || len(c.Operators) != 0 {
			t.Errorf("Parse(%q) = %+v, want an empty configuration", src, c)
		}
	}
}

func TestAcceptRoutes(t *testing.T) {
	for setting, want := range map[string]bool{
		"":                      true,
		`"acceptRoutes": null`:  true,
		`"acceptRoutes": true`:  true,
		`"acceptRoutes": false`: false,
	} {
		c, err := Parse([]byte(`{"networks": [{"name": "home", "tailscale": {` + setting + `}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Networks[0].Tailscale.AcceptsRoutes(); got != want {
			t.Errorf("with {%s}: AcceptsRoutes() = %v, want %v", setting, got, want)
		}
	}
}

func TestParseNullIsAbsent(t *testing.T) {
	c, err := Parse([]byte(`{"operators": null, "networks": [{"name": "home", "tailscale": {"hostname": null}, "easytier": null}]}`))
	if err != nil {
		t.Fatal(err)
	}
	want := &Config{Networks: []Network{{Name: "home", Tailscale: &Tailscale{}}}}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("Parse = %+v, want %+v", c, want)
	}
}

func TestParseSyntax(t *testing.T) {
	for _, tt := range []struct {
		src, detail string
	}{
		{"{\n  \"networks\": [\n}", "line 3, column 1"},
		{`{"operators": ["alice"]`, "line 1, column 24"},
		{`{} {}`, "line 1, column 4"},
		{"/* never closed", "line 1, column 1"},
		{`{"networks": [], "networks": []}`, `line 1, column 18: duplicate name "networks"`},
		{`{"networks": [{"name": "a", "name": "b", "tailscale": {}}]}`, `duplicate name "networks[0].name"`},
	} {
		_, err := Parse([]byte(tt.src))
		ps := problemsOf(t, err)
		if len(ps) != 1 || ps[0].Params[problem.ParamReason] != problem.ReasonSyntax {
			t.Errorf("Parse(%q) = %v, want one syntax problem", tt.src, err)
			continue
		}
		p := ps[0]
		if p.Code != problem.InvalidConfig || p.Params[problem.ParamField] != "" {
			t.Errorf("Parse(%q) = %v, want invalid_config with an empty field", tt.src, p)
		}
		if !strings.Contains(p.Params[problem.ParamDetail], tt.detail) {
			t.Errorf("Parse(%q) detail = %q, want it to contain %q", tt.src, p.Params[problem.ParamDetail], tt.detail)
		}
	}
}

// The parser quotes bad literals and characters in its errors; none of a
// secret may reach the problem's detail.
func TestParseSyntaxHidesSecret(t *testing.T) {
	const secret = "hunter2"
	for _, src := range []string{
		`{"networks": [{"easytier": {"networkSecret": hunter2}}]}`,
		`{"networks": [{"easytier": {"networkSecret": "hunter2\q"}}]}`,
		"{\"networks\": [{\"easytier\": {\"networkSecret\": \"hunter2\n\"}}]}",
		"{\"networks\": [{\"easytier\": {\"networkSecret\": \"x\nhunter2\"}}]}",
		`{"networks": [{"easytier": {"networkSecret": "x"hunter2}}]}`,
		`{"networks": [{"easytier": {"networkSecret": 'hunter2'}}]}`,
	} {
		_, err := Parse([]byte(src))
		ps := problemsOf(t, err)
		if len(ps) != 1 || ps[0].Params[problem.ParamReason] != problem.ReasonSyntax {
			t.Errorf("Parse(%q) = %v, want one syntax problem", src, err)
			continue
		}
		for _, leak := range []string{secret, "'h'", "'x'", "'\\''"} {
			if strings.Contains(err.Error(), leak) {
				t.Errorf("Parse(%q) error %q contains %q", src, err, leak)
			}
		}
		if !strings.Contains(ps[0].Params[problem.ParamDetail], "line 1, column ") {
			t.Errorf("Parse(%q) detail = %q, want a position", src, ps[0].Params[problem.ParamDetail])
		}
	}
}

func TestParseStructure(t *testing.T) {
	for _, tt := range []struct {
		name string
		src  string
		want []string // "field reason"
	}{
		{"root not an object", `["home"]`, []string{" wrong_type"}},
		{"root null", `null`, []string{" wrong_type"}},
		{"unknown top-level", `{"network": []}`, []string{"network unknown_field"}},
		{"case matters", `{"Networks": []}`, []string{"Networks unknown_field"}},
		{
			"easytier setting under tailscale",
			`{"networks": [{"name": "home", "tailscale": {"networkSecret": "x"}}]}`,
			[]string{"networks[0].tailscale.networkSecret unknown_field"},
		},
		{
			"unknown in network",
			`{"networks": [{"name": "home", "tailscale": {}, "outbound": true}]}`,
			[]string{"networks[0].outbound unknown_field"},
		},
		{"operators not a list", `{"operators": "alice"}`, []string{"operators wrong_type"}},
		{"operator not a string", `{"operators": ["alice", 7]}`, []string{"operators[1] wrong_type"}},
		{"networks not a list", `{"networks": {}}`, []string{"networks wrong_type"}},
		{"network not an object", `{"networks": ["home"]}`, []string{"networks[0] wrong_type"}},
		{"name not a string", `{"networks": [{"name": 1, "tailscale": {}}]}`, []string{"networks[0].name wrong_type"}},
		{
			// Only the type error: not also kind_count for networks[0].
			"tailscale not an object",
			`{"networks": [{"name": "home", "tailscale": true}]}`,
			[]string{"networks[0].tailscale wrong_type"},
		},
		{
			"acceptRoutes not a boolean",
			`{"networks": [{"name": "home", "tailscale": {"acceptRoutes": "no"}}]}`,
			[]string{"networks[0].tailscale.acceptRoutes wrong_type"},
		},
		{
			// Only the type error: not also "missing" for peers.
			"peers not a list",
			`{"networks": [{"name": "lab", "easytier": {"networkName": "lab", "networkSecret": "s", "peers": "tcp://a.example:1", "ipv4": "10.0.0.1/24"}}]}`,
			[]string{"networks[0].easytier.peers wrong_type"},
		},
		{
			"peer not a string",
			`{"networks": [{"name": "lab", "easytier": {"networkName": "lab", "networkSecret": "s", "peers": ["tcp://a.example:1", false], "ipv4": "10.0.0.1/24"}}]}`,
			[]string{"networks[0].easytier.peers[1] wrong_type"},
		},
		{
			"all at once, with validation",
			`{
				"operators": ["-alice", "bob", {}],
				"color": "blue",
				"networks": [
					{"name": "home", "tailscale": {"hostname": "my mac"}},
					{"name": "lab", "easytier": {"networkName": "lab", "networkSecret": "s", "peers": ["tcp://a.example:1"], "ipv4": "10.144.144.5"}},
					{"name": "Lab", "tailscale": {"controlUrl": 443}, "easytier": {"networkName": "x", "networkSecret": "s", "peers": ["tcp://a.example:1"], "ipv4": "10.0.0.1/24", "secret": "s"}},
				],
			}`,
			[]string{
				"operators[2] wrong_type",
				"color unknown_field",
				"networks[2].tailscale.controlUrl wrong_type",
				"networks[2].easytier.secret unknown_field",
				"operators[0] invalid",
				"networks[0].tailscale.hostname invalid",
				"networks[1].easytier.ipv4 invalid",
				"networks[2].name invalid",
				"networks[2] kind_count",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.src))
			if got := fieldReasons(problemsOf(t, err)); !slices.Equal(got, tt.want) {
				t.Errorf("problems = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestCheckerKnowsConfigTypes makes sure checker.check handles every kind
// of Go type in Config, so its panic for other kinds is unreachable.
func TestCheckerKnowsConfigTypes(t *testing.T) {
	var walk func(t reflect.Type) []string
	walk = func(rt reflect.Type) []string {
		switch rt.Kind() {
		case reflect.String, reflect.Bool:
			return nil
		case reflect.Pointer, reflect.Slice:
			return walk(rt.Elem())
		case reflect.Struct:
			var bad []string
			for _, ft := range jsonFields(rt) {
				bad = append(bad, walk(ft)...)
			}
			return bad
		}
		return []string{rt.String()}
	}
	if bad := walk(reflect.TypeFor[Config]()); len(bad) > 0 {
		t.Errorf("checker cannot check %v", bad)
	}
}

func problemsOf(t *testing.T, err error) []problem.Problem {
	t.Helper()
	if err == nil {
		return nil
	}
	var pe *problem.Error
	if !errors.As(err, &pe) {
		t.Fatalf("error %v is not a *problem.Error", err)
	}
	for _, p := range pe.Problems {
		if p.Code != problem.InvalidConfig {
			t.Errorf("problem %v is not invalid_config", p)
		}
	}
	return pe.Problems
}

func fieldReasons(ps []problem.Problem) []string {
	var s []string
	for _, p := range ps {
		s = append(s, p.Params[problem.ParamField]+" "+p.Params[problem.ParamReason])
	}
	return s
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
