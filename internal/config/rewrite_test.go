package config

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/problem"
)

var lab2 = Network{Name: "lab2", EasyTier: &EasyTier{
	NetworkName:   "lab2",
	NetworkSecret: "s3cret",
	Peers:         []string{"tcp://a.example.com:11010", "udp://b.example.com:11010"},
	IPv4:          "10.0.0.2/24",
	Hostname:      "mac",
}}

const lab2JSON = `{
      "name": "lab2",
      "easytier": {
        "networkName": "lab2",
        "networkSecret": "s3cret",
        "peers": ["tcp://a.example.com:11010", "udp://b.example.com:11010"],
        "ipv4": "10.0.0.2/24",
        "hostname": "mac"
      }
    }`

func readExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "example.hujson"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// checkFile checks the file's content, and that the configuration a
// rewrite returned is what loading the file gives.
func checkFile(t *testing.T, path, want string, got *Config) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != want {
		t.Errorf("file =\n%s\nwant\n%s", b, want)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, loaded) {
		t.Errorf("returned %+v, but the file has %+v", got, loaded)
	}
}

func TestAddNetworkKeepsFile(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	c, err := AddNetwork(path, lab2)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(orig, "    },\n  ],\n}", "    },\n    "+lab2JSON+",\n  ],\n}", 1)
	if want == orig {
		t.Fatal("test: example file has changed")
	}
	checkFile(t, path, want, c)
	if n := len(c.Networks); n != 3 || !reflect.DeepEqual(c.Networks[2], lab2) {
		t.Errorf("networks = %+v, want lab2 appended", c.Networks)
	}
}

func TestRemoveNetworkKeepsFile(t *testing.T) {
	orig := readExample(t)
	home := orig[strings.Index(orig, "    {\n      \"name\": \"home\""):strings.Index(orig, "    {\n      \"name\": \"lab\"")]
	path := writeTemp(t, orig)
	c, err := RemoveNetwork(path, "home")
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, strings.Replace(orig, home, "", 1), c)
}

func TestRemoveNetworkComments(t *testing.T) {
	const orig = `{
  "networks": [
    // Home tailnet.
    {"name": "home", "tailscale": {}},
    // Lab.
    {"name": "lab", "tailscale": {}}, // the lab
    // Trailing note.
  ],
}
`
	for _, tt := range []struct{ name, want string }{
		{"home", `{
  "networks": [
    // Lab.
    {"name": "lab", "tailscale": {}}, // the lab
    // Trailing note.
  ],
}
`},
		{"lab", `{
  "networks": [
    // Home tailnet.
    {"name": "home", "tailscale": {}},
    // Trailing note.
  ],
}
`},
	} {
		path := writeTemp(t, orig)
		c, err := RemoveNetwork(path, tt.name)
		if err != nil {
			t.Fatal(err)
		}
		checkFile(t, path, tt.want, c)
	}
}

func TestRemoveLastNetwork(t *testing.T) {
	path := writeTemp(t, "{\n  // My networks.\n  \"networks\": [\n    {\"name\": \"home\", \"tailscale\": {}}\n  ]\n}\n")
	c, err := RemoveNetwork(path, "home")
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, "{\n  // My networks.\n  \"networks\": []\n}\n", c)
}

const homeJSON = "{\n      \"name\": \"home\",\n      \"tailscale\": {}\n    }"

var home = Network{Name: "home", Tailscale: &Tailscale{}}

func TestSetInboundKeepsFile(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	want := strings.Replace(orig, `"inbound": true, `, `"inbound": false, `, 1)
	c, err := SetInbound(path, "home", false)
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, want, c)

	want = strings.Replace(want, "\"name\": \"lab\",\n", "\"name\": \"lab\",\n      \"inbound\": true,\n", 1)
	if c, err = SetInbound(path, "lab", true); err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, want, c)
	if c.Networks[0].Inbound || !c.Networks[1].Inbound {
		t.Errorf("networks = %+v, want only lab open", c.Networks)
	}

	// Nothing to change.
	before := stat(t, path)
	if c, err = SetInbound(path, "lab", true); err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, want, c)
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the file was written again: %v", err)
	}
}

// TestSetPausedKeepsFile pauses both networks of the example and resumes one.
func TestSetPausedKeepsFile(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	set := func(name string, paused bool, want string) {
		t.Helper()
		c, err := SetPaused(path, name, paused)
		if err != nil {
			t.Fatal(err)
		}
		checkFile(t, path, want, c)
		if n := c.Networks[slices.IndexFunc(c.Networks, func(n Network) bool { return n.Name == name })]; n.Paused != paused {
			t.Errorf("%s: paused = %v, want %v", name, n.Paused, paused)
		}
	}
	// Resuming a network that has no such setting does not add it.
	before := stat(t, path)
	set("home", false, orig)
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) {
		t.Errorf("the file was written again: %v", err)
	}

	const name = `"name": "home",               // DNS suffix, as in <host>.home` + "\n"
	want := strings.Replace(orig, name, name+"      \"paused\": true,\n", 1)
	if want == orig {
		t.Fatal("test: example file has changed")
	}
	set("home", true, want)
	set("home", true, want)
	want = strings.Replace(want, "\"name\": \"lab\",\n", "\"name\": \"lab\",\n      \"paused\": true,\n", 1)
	set("lab", true, want)
	set("home", false, strings.Replace(want, `"paused": true`, `"paused": false`, 1))
}

// switches are the settings of a network that are on or off. The other tests
// have "inbound" for any of them, and rename says it for another one.
var switches = []struct {
	key string
	set func(path, name string, on bool) (*Config, error)
	of  func(n *Network) *bool
}{
	{"inbound", SetInbound, func(n *Network) *bool { return &n.Inbound }},
	{"paused", SetPaused, func(n *Network) *bool { return &n.Paused }},
}

func rename(text, key string) string { return strings.ReplaceAll(text, `"inbound"`, `"`+key+`"`) }

func TestSetSwitchLayouts(t *testing.T) {
	for _, tt := range []struct{ name, network, want string }{
		{"one line", `{"name": "a", "tailscale": {}}`, `{"name": "a", "inbound": true, "tailscale": {}}`},
		{"one line, name last", `{"tailscale": {}, "name": "a"}`, `{"tailscale": {}, "name": "a", "inbound": true}`},
		{"one line, trailing comma", `{"tailscale": {}, "name": "a",}`, `{"tailscale": {}, "name": "a", "inbound": true,}`},
		{"false before", `{"name": "a", "inbound": /* no */ false, "tailscale": {}}`, `{"name": "a", "inbound": /* no */ true, "tailscale": {}}`},
		{"null before", `{"name": "a", "inbound": null, "tailscale": {}}`, `{"name": "a", "inbound": true, "tailscale": {}}`},
		{
			"comments",
			"{\n\t// mine\n\t\"name\": \"a\", // home\n\t// settings\n\t\"tailscale\": {}\n}",
			"{\n\t// mine\n\t\"name\": \"a\", // home\n\t\"inbound\": true,\n\t// settings\n\t\"tailscale\": {}\n}",
		},
		{
			"comment over two lines",
			"{\n\t\"name\": \"a\", /* home\n\tand more */ // and more\n\t\"tailscale\": {}\n}",
			"{\n\t\"name\": \"a\", /* home\n\tand more */ // and more\n\t\"inbound\": true,\n\t\"tailscale\": {}\n}",
		},
		{
			"comment that starts with a slash",
			"{\n\t\"name\": \"a\", /*/24\n\tnetwork*/\n\t\"tailscale\": {}\n}",
			"{\n\t\"name\": \"a\", /*/24\n\tnetwork*/\n\t\"inbound\": true,\n\t\"tailscale\": {}\n}",
		},
		{
			"name last",
			"{\n\t\"tailscale\": {},\n\t\"name\": \"a\"\n}",
			"{\n\t\"tailscale\": {},\n\t\"name\": \"a\",\n\t\"inbound\": true\n}",
		},
		{
			"name last, trailing comma and comment",
			"{\n\t\"tailscale\": {},\n\t\"name\": \"a\", // home\n\t// end\n}",
			"{\n\t\"tailscale\": {},\n\t\"name\": \"a\", // home\n\t\"inbound\": true,\n\t// end\n}",
		},
		{
			"next setting on the same line",
			"{\n\t\"name\": \"a\", \"tailscale\": {}\n}",
			"{\n\t\"name\": \"a\", \"inbound\": true, \"tailscale\": {}\n}",
		},
		{"no spaces", `{"name":"a","tailscale":{}}`, `{"name":"a","inbound":true,"tailscale":{}}`},
		{
			"CRLF",
			"{\r\n\t\"name\": \"a\", // home\r\n\t\"tailscale\": {}\r\n}",
			"{\r\n\t\"name\": \"a\", // home\r\n\t\"inbound\": true,\r\n\t\"tailscale\": {}\r\n}",
		},
	} {
		for _, sw := range switches {
			t.Run(sw.key+", "+tt.name, func(t *testing.T) {
				before, after := "{\"networks\": [\n{\"name\": \"b\", \"tailscale\": {}},\n", "\n]}\n"
				if strings.Contains(tt.network, "\r\n") {
					before, after = strings.ReplaceAll(before, "\n", "\r\n"), strings.ReplaceAll(after, "\n", "\r\n")
				}
				path := writeTemp(t, before+rename(tt.network, sw.key)+after)
				c, err := sw.set(path, "a", true)
				if err != nil {
					t.Fatal(err)
				}
				want := rename(tt.want, sw.key)
				checkFile(t, path, before+want+after, c)
				a := Network{Name: "a", Tailscale: &Tailscale{}}
				*sw.of(&a) = true
				if !reflect.DeepEqual(c.Networks, []Network{{Name: "b", Tailscale: &Tailscale{}}, a}) {
					t.Errorf("networks = %+v, want only a with %s", c.Networks, sw.key)
				}
				// Off again: the setting stays, and nothing else changes.
				if c, err = sw.set(path, "a", false); err != nil {
					t.Fatal(err)
				}
				checkFile(t, path, before+strings.Replace(want, "true", "false", 1)+after, c)
			})
		}
	}
}

// TestSetSwitchComments puts comments and line breaks everywhere in a
// network's settings, and checks that switching changes nothing but the
// switch, and does change that.
func TestSetSwitchComments(t *testing.T) {
	// Each ~ is a place for up to three of extras.
	layouts := []string{
		`{~"name"~:~"a"~,~"tailscale"~:~{~}~}`,
		`{~"name"~:~"a"~,~"tailscale"~:~{~}~,~}`,
		`{~"tailscale"~:~{~}~,~"name"~:~"a"~}`,
		`{~"tailscale"~:~{~}~,~"name"~:~"a"~,~}`,
		`{~"inbound"~:~false~,~"name"~:~"a"~,~"tailscale"~:~{~}~}`,
		`{~"name"~:~"a"~,~"inbound"~:~null~,~"tailscale"~:~{~}~}`,
	}
	extras := []string{
		" ", "\n", "\n\t", "\r\n  ",
		"/**/", "/***/", "/*/*/", "/*/24 network*/", "/*/24\n\tnetwork*/", "/* // */", "/* // *//*\n*/", "/*\n// */ ",
		"// home\n", "// /*\n\t", " // */\n", "//\n//*/\n", "/*/\n*/ // \"inbound\": true,\n\t",
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range 3000 {
		var network strings.Builder
		for part := range strings.SplitSeq(layouts[i%len(layouts)], "~") {
			network.WriteString(part)
			for range rnd.IntN(4) {
				network.WriteString(extras[rnd.IntN(len(extras))])
			}
		}
		sw := switches[i/len(layouts)%len(switches)]
		text := rename(`{"networks": [{"name": "b", "tailscale": {}},`+network.String()+`]}`, sw.key)
		for _, on := range []bool{true, false} {
			root, want, err := parse([]byte(text))
			if err != nil {
				t.Fatalf("%v in\n%s", err, text)
			}
			*sw.of(&want.Networks[1]) = on
			setBool(&root, 1, sw.key, on)
			after := string(root.Pack())
			if got, err := Parse([]byte(after)); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("setting %s to %v in\n%s\ngives\n%s\nwhich is %+v, %v", sw.key, on, text, after, got, err)
			}
			text = after
		}
	}
}

func TestSetSwitchNotFound(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	for _, sw := range switches {
		for _, on := range []bool{true, false} {
			_, err := sw.set(path, "lab2", on)
			checkProblem(t, err, problem.NetworkNotFound, map[string]string{problem.ParamNetwork: "lab2"})
			checkUnchanged(t, path, orig)
		}
	}
}

func TestAddNetworkNewFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	path := filepath.Join(dir, "config.json")
	c, err := AddNetwork(path, home)
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, path, "{\n  \"networks\": [\n    "+homeJSON+"\n  ]\n}\n", c)
	filestest.Private(t, path)
	filestest.Private(t, dir)
}

func TestAddNetworkLayouts(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"empty file", "", "{\n  \"networks\": [\n    " + homeJSON + "\n  ]\n}\n"},
		{"only comments", "// Polynet\n", "// Polynet\n{\n  \"networks\": [\n    " + homeJSON + "\n  ]\n}\n"},
		{"empty object", "{}\n", "{\n  \"networks\": [\n    " + homeJSON + "\n  ]\n}\n"},
		{
			"no networks",
			"{\n  \"operators\": [\"alice\"], // ops\n}\n",
			"{\n  \"operators\": [\"alice\"], // ops\n  \"networks\": [\n    " + homeJSON + "\n  ],\n}\n",
		},
		{
			"null networks",
			"{\n  \"networks\": null\n}\n",
			"{\n  \"networks\": [\n    " + homeJSON + "\n  ]\n}\n",
		},
		{
			"empty list",
			"{\n  \"networks\": [], // none yet\n}\n",
			"{\n  \"networks\": [\n    " + homeJSON + "\n  ], // none yet\n}\n",
		},
		{
			"tabs",
			"{\n\t\"networks\": [\n\t\t{\"name\": \"lab\", \"tailscale\": {}} // lab\n\t]\n}\n",
			"{\n\t\"networks\": [\n\t\t{\"name\": \"lab\", \"tailscale\": {}}, // lab\n\t\t{\n\t\t\t\"name\": \"home\",\n\t\t\t\"tailscale\": {}\n\t\t}\n\t]\n}\n",
		},
		{
			"one line",
			`{"networks": [{"name": "lab", "tailscale": {}}]}`,
			`{"networks": [{"name": "lab", "tailscale": {}}, {"name":"home","tailscale":{}}]}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeTemp(t, tt.src)
			c, err := AddNetwork(path, home)
			if err != nil {
				t.Fatal(err)
			}
			checkFile(t, path, tt.want, c)
		})
	}
}

// A fake IP range written by hand, and the comments around it, stay through
// adding and removing networks, also when the list of networks is new.
func TestRewriteKeepsFakeipRange(t *testing.T) {
	const setting = "  // Not the default: the router uses it.\n  \"fakeipRange\": \"10.200.0.0/16\", // needs a restart\n"
	for _, tt := range []struct{ name, src string }{
		{"before networks", "{\n" + setting + "  \"networks\": [\n    {\"name\": \"lab\", \"tailscale\": {}},\n  ],\n}\n"},
		{"after networks", "{\n  \"networks\": [\n    {\"name\": \"lab\", \"tailscale\": {}},\n  ],\n" + setting + "}\n"},
		{"no networks", "{\n" + setting + "}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeTemp(t, tt.src)
			check := func(c *Config, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(b), setting) || c.FakeipRange != "10.200.0.0/16" {
					t.Errorf("fakeipRange %q, file =\n%s", c.FakeipRange, b)
				}
			}
			check(AddNetwork(path, home))
			check(RemoveNetwork(path, "home"))
		})
	}
}

func TestAddNetworkExists(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	_, err := AddNetwork(path, Network{Name: "lab", Tailscale: &Tailscale{}})
	checkProblem(t, err, problem.NetworkExists, map[string]string{problem.ParamNetwork: "lab"})
	checkUnchanged(t, path, orig)
}

func TestAddNetworkInvalid(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	bad := Network{Name: "com", EasyTier: &EasyTier{NetworkName: "x", NetworkSecret: "s", IPv4: "10.0.0.1"}}
	_, err := AddNetwork(path, bad)
	got := fieldReasons(problemsOf(t, err))
	want := []string{"networks[2].name reserved_name", "networks[2].easytier.peers missing", "networks[2].easytier.ipv4 invalid"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
	checkUnchanged(t, path, orig)
}

func TestRewriteInvalidFile(t *testing.T) {
	const orig = "{\n  \"networks\": [{\"name\": \"home\", \"tailscale\": {}}],\n  \"colour\": \"blue\"\n}\n"
	path := writeTemp(t, orig)
	_, err := AddNetwork(path, lab2)
	if got := fieldReasons(problemsOf(t, err)); !reflect.DeepEqual(got, []string{"colour unknown_field"}) {
		t.Errorf("AddNetwork problems %q, want colour unknown_field", got)
	}
	_, err = RemoveNetwork(path, "home")
	if got := fieldReasons(problemsOf(t, err)); !reflect.DeepEqual(got, []string{"colour unknown_field"}) {
		t.Errorf("RemoveNetwork problems %q, want colour unknown_field", got)
	}
	_, err = UpdateNetwork(path, Network{Name: "home", Tailscale: &Tailscale{Hostname: "mac"}})
	if got := fieldReasons(problemsOf(t, err)); !reflect.DeepEqual(got, []string{"colour unknown_field"}) {
		t.Errorf("UpdateNetwork problems %q, want colour unknown_field", got)
	}
	for _, sw := range switches {
		_, err = sw.set(path, "home", true)
		if got := fieldReasons(problemsOf(t, err)); !reflect.DeepEqual(got, []string{"colour unknown_field"}) {
			t.Errorf("setting %s: problems %q, want colour unknown_field", sw.key, got)
		}
	}
	checkUnchanged(t, path, orig)
}

func TestRemoveNetworkNotFound(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	_, err := RemoveNetwork(path, "lab2")
	checkProblem(t, err, problem.NetworkNotFound, map[string]string{problem.ParamNetwork: "lab2"})
	checkUnchanged(t, path, orig)

	missing := filepath.Join(t.TempDir(), "config.json")
	_, err = RemoveNetwork(missing, "lab2")
	checkProblem(t, err, problem.NetworkNotFound, map[string]string{problem.ParamNetwork: "lab2"})
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("RemoveNetwork created the file: %v", err)
	}
}

func TestRewriteFailureKeepsFile(t *testing.T) {
	for name, restrict := range map[string]func(testing.TB, string) func(){
		"the directory cannot change":  filestest.ReadOnly,
		"the directory cannot be read": filestest.Unreadable, // so it cannot be synced
	} {
		t.Run(name, func(t *testing.T) {
			orig := readExample(t)
			path := writeTemp(t, orig)
			dir := filepath.Dir(path)
			allow := restrict(t, dir)

			if _, err := AddNetwork(path, lab2); err == nil {
				t.Error("AddNetwork succeeded")
			}
			checkUnchanged(t, path, orig)
			if _, err := RemoveNetwork(path, "home"); err == nil {
				t.Error("RemoveNetwork succeeded")
			}
			checkUnchanged(t, path, orig)
			if _, err := UpdateNetwork(path, Network{Name: "home", Tailscale: &Tailscale{Hostname: "mac"}}); err == nil {
				t.Error("UpdateNetwork succeeded")
			}
			checkUnchanged(t, path, orig)
			if _, err := SetInbound(path, "home", false); err == nil {
				t.Error("SetInbound succeeded")
			}
			checkUnchanged(t, path, orig)
			if _, err := SetPaused(path, "home", true); err == nil {
				t.Error("SetPaused succeeded")
			}
			checkUnchanged(t, path, orig)

			allow()
			checkNames(t, dir, filepath.Base(path))
		})
	}
}

func TestWriteFileCleansUp(t *testing.T) {
	// The rename fails because a non-empty directory is in the way; the
	// temporary file must not stay behind.
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := files.WriteFile(path, []byte("{}")); err == nil {
		t.Fatal("WriteFile over a directory succeeded")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory has %d entries, want only config.json", len(entries))
	}
}

func TestRewriteMode(t *testing.T) {
	path := writeTemp(t, readExample(t))
	filestest.Share(t, path)
	if _, err := AddNetwork(path, lab2); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, path)
	filestest.Share(t, path)
	if _, err := RemoveNetwork(path, "lab2"); err != nil {
		t.Fatal(err)
	}
	filestest.Private(t, path)
}

func checkUnchanged(t *testing.T, path, orig string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != orig {
		t.Errorf("file changed to\n%s", b)
	}
}

func checkProblem(t *testing.T, err error, code problem.Code, params map[string]string) {
	t.Helper()
	var pe *problem.Error
	if !errors.As(err, &pe) {
		t.Fatalf("error %v is not a *problem.Error", err)
	}
	want := []problem.Problem{{Code: code, Params: params}}
	if !reflect.DeepEqual(pe.Problems, want) {
		t.Errorf("problems %v, want %v", pe.Problems, want)
	}
}
