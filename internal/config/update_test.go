package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/tailscale/hujson"

	"github.com/liangbai2333/polynet/internal/problem"
)

// network returns the network called name.
func (c *Config) network(name string) Network {
	return c.Networks[slices.IndexFunc(c.Networks, func(n Network) bool { return n.Name == name })]
}

func TestEqual(t *testing.T) {
	const tailscale, easytier = `"tailscale": {%s}`, `"easytier": {"networkName": "n", "networkSecret": "s", "peers": ["tcp://a.test:1"], "ipv4": "10.0.0.1/24"%s}`
	for _, tt := range []struct {
		kind, a, b string
		want       bool
	}{
		{tailscale, ``, `"controlUrl": "", "hostname": "", "acceptRoutes": true`, true},
		{tailscale, ``, `"controlUrl": null, "hostname": null, "acceptRoutes": null`, true},
		{tailscale, ``, `"controlUrl": "https://controlplane.tailscale.com"`, true},
		{tailscale, `"controlUrl": "https://login.tailscale.com/"`, `"controlUrl": "https://controlplane.tailscale.com"`, true},
		{tailscale, `"acceptRoutes": false`, `"acceptRoutes": false`, true},
		{tailscale, ``, `"acceptRoutes": false`, false},
		{tailscale, ``, `"hostname": "mac"`, false},
		{tailscale, ``, `"controlUrl": "https://hs.test"`, false},
		{tailscale, `"controlUrl": "https://hs.test/"`, `"controlUrl": "https://hs.test"`, false},
		{easytier, ``, `, "hostname": "", "acceptRoutes": true, "publicRoutes": []`, true},
		{easytier, ``, `, "publicRoutes": null`, true},
		{easytier, ``, `, "publicRoutes": ["203.0.113.0/24"]`, false},
		{easytier, ``, `, "acceptRoutes": false`, false},
	} {
		var nets []Network
		for _, settings := range []string{tt.a, tt.b} {
			c, err := Parse([]byte(`{"networks": [{"name": "home", ` + fmt.Sprintf(tt.kind, settings) + `}]}`))
			if err != nil {
				t.Fatal(err)
			}
			nets = append(nets, c.Networks[0])
		}
		before, err := json.Marshal(nets)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := nets[0].Equal(nets[1]), nets[1].Equal(nets[0]); a != tt.want || b != tt.want {
			t.Errorf("{%s} and {%s}: equal %v and %v, want %v", tt.a, tt.b, a, b, tt.want)
		}
		if got, err := json.Marshal(nets); err != nil || !bytes.Equal(got, before) {
			t.Errorf("Equal changed %s to %s, %v", before, got, err)
		}
	}
	ts, et := Network{Name: "home", Tailscale: &Tailscale{}}, Network{Name: "home", EasyTier: &EasyTier{}}
	for what, other := range map[string]Network{
		"another kind": et, "no kind": {Name: "home"}, "another name": {Name: "corp", Tailscale: &Tailscale{}},
		"inbound": {Name: "home", Inbound: true, Tailscale: &Tailscale{}}, "paused": {Name: "home", Paused: true, Tailscale: &Tailscale{}},
	} {
		if ts.Equal(other) || other.Equal(ts) {
			t.Errorf("%s: equal", what)
		}
	}
}

func TestControlServer(t *testing.T) {
	for url, want := range map[string]string{
		"":                                           "",
		"https://controlplane.tailscale.com":         "",
		"https://controlplane.tailscale.com/":        "",
		"https://login.tailscale.com":                "",
		"https://Login.Tailscale.com":                "",
		"https://hs.test":                            "https://hs.test",
		"https://hs.test/":                           "https://hs.test",
		"HTTPS://HS.test//":                          "https://hs.test",
		"http://hs.test":                             "http://hs.test",
		"https://hs.test:8443/":                      "https://hs.test:8443",
		"https://hs.test/Path/":                      "https://hs.test/Path",
		"https://tailscale.com.hs.test":              "https://tailscale.com.hs.test",
		"https://controlplane.tailscale.com.hs.test": "https://controlplane.tailscale.com.hs.test",
	} {
		if got := (&Tailscale{ControlURL: url}).ControlServer(); got != want {
			t.Errorf("%q: control server %q, want %q", url, got, want)
		}
	}
}

// layout is a case of TestUpdateLayouts: in the network called home, change
// turns the settings from the text before into after.
type layout struct {
	name          string
	before, after string
	change        func(n *Network)
}

func tailnet(controlURL, hostname string, acceptRoutes *bool) func(*Network) {
	return func(n *Network) {
		*n.Tailscale = Tailscale{ControlURL: controlURL, Hostname: hostname, AcceptRoutes: acceptRoutes}
	}
}

func peers(hosts ...string) func(*Network) {
	return func(n *Network) {
		n.EasyTier.Peers = nil
		for _, h := range hosts {
			n.EasyTier.Peers = append(n.EasyTier.Peers, "tcp://"+h+".test:1")
		}
	}
}

// lab is an EasyTier network with the text more behind its first settings.
func lab(more string) string {
	return "{\n    \"name\": \"home\",\n    \"easytier\": {\n      \"networkName\": \"n\", \"networkSecret\": \"s\",\n      " + more + "\n    }\n  }"
}

func labPeers(peers string) string {
	return lab(`"peers": ` + peers + ", // nodes\n      \"ipv4\": \"10.0.0.1/24\"")
}

// commented has a comment at each usual place, and lines of its own.
const commented = `{
    // my net
    "name": "home", // home
    "tailscale": { // Headscale
      // server
      "controlUrl": "https://a.test", // office
      "hostname": "mac", /* me */ // myself

      // subnets
      "acceptRoutes": false // none
      // end
    } // behind
  }`

var layouts = []layout{
	// Each setting: it changes, goes and comes.
	{
		"change all", commented,
		strings.NewReplacer("a.test", "b.test", "mac", "box", "false", "true").Replace(commented),
		tailnet("https://b.test", "box", new(true)),
	},
	{"change nothing", commented, commented, tailnet("https://a.test", "mac", new(false))},
	{
		"the first goes", commented,
		strings.Replace(commented, "      \"controlUrl\": \"https://a.test\", // office\n", "      // office\n", 1),
		tailnet("", "mac", new(false)),
	},
	{
		"one in the middle goes", commented,
		strings.Replace(commented, "      \"hostname\": \"mac\", /* me */ // myself\n", "      /* me */ // myself\n", 1),
		tailnet("https://a.test", "", new(false)),
	},
	{
		"the last goes", commented,
		strings.NewReplacer("\"mac\",", "\"mac\"", "\"acceptRoutes\": false // none", "// none").Replace(commented),
		tailnet("https://a.test", "mac", nil),
	},
	{
		"all go", commented,
		`{
    // my net
    "name": "home", // home
    "tailscale": { // Headscale
      // server
      // office
      /* me */ // myself

      // subnets
      // none
      // end
    } // behind
  }`,
		tailnet("", "", nil),
	},
	{
		"all go, without comments",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"controlUrl\": \"https://a.test\",\n      \"hostname\": \"mac\",\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {}\n  }",
		tailnet("", "", nil),
	},
	{
		"all come",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {}\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"controlUrl\": \"https://a.test\",\n      \"hostname\": \"mac\",\n      \"acceptRoutes\": false\n    }\n  }",
		tailnet("https://a.test", "mac", new(false)),
	},
	{
		"all come, with tabs and comments",
		"{\n\t\t\"tailscale\": { /* default */ }, // settings\n\t\t\"name\": \"home\",\n\t}",
		"{\n\t\t\"tailscale\": { /* default */\n\t\t\t\"hostname\": \"mac\",\n\t\t\t\"acceptRoutes\": false\n\t\t}, // settings\n\t\t\"name\": \"home\",\n\t}",
		tailnet("", "mac", new(false)),
	},
	{
		"one comes before a comment",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      // nothing yet\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": \"mac\"\n      // nothing yet\n    }\n  }",
		tailnet("", "mac", nil),
	},
	{
		"the first comes",
		"{\n    \"name\": \"home\",\n    \"tailscale\": { // default\n      // me\n      \"hostname\": \"mac\"\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": { // default\n      \"controlUrl\": \"https://a.test\",\n      // me\n      \"hostname\": \"mac\"\n    }\n  }",
		tailnet("https://a.test", "mac", nil),
	},
	{
		"one comes in the middle",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"controlUrl\": \"https://a.test\", // office\n      // subnets\n      \"acceptRoutes\": false,\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"controlUrl\": \"https://a.test\", // office\n      \"hostname\": \"mac\",\n      // subnets\n      \"acceptRoutes\": false,\n    }\n  }",
		tailnet("https://a.test", "mac", new(false)),
	},
	{
		"the last comes, without a comma",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": \"mac\" // me\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": \"mac\", // me\n      \"acceptRoutes\": false\n    }\n  }",
		tailnet("", "mac", new(false)),
	},
	{
		"the last comes, with a comma",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": \"mac\", // me\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": \"mac\", // me\n      \"acceptRoutes\": false,\n    }\n  }",
		tailnet("", "mac", new(false)),
	},
	{
		"one comes and one goes",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": \"mac\" // me\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"controlUrl\": \"https://a.test\"\n      // me\n    }\n  }",
		tailnet("https://a.test", "", nil),
	},

	// On one line.
	{
		"one line, all come",
		`{"name": "home", "tailscale": {}}`,
		`{"name": "home", "tailscale": {"controlUrl": "https://a.test", "hostname": "mac", "acceptRoutes": false}}`,
		tailnet("https://a.test", "mac", new(false)),
	},
	{
		"one line, first and last go",
		`{"name": "home", "tailscale": {"controlUrl": "https://a.test", "hostname": "mac", "acceptRoutes": false}}`,
		`{"name": "home", "tailscale": {"hostname": "mac"}}`,
		tailnet("", "mac", nil),
	},
	{
		"one line, one goes in the middle",
		`{"name": "home", "tailscale": { "controlUrl": "https://a.test", "hostname": "mac", "acceptRoutes": false, }}`,
		`{"name": "home", "tailscale": { "controlUrl": "https://a.test", "acceptRoutes": false, }}`,
		tailnet("https://a.test", "", new(false)),
	},
	{
		"no spaces",
		`{"name":"home","tailscale":{"hostname":"mac"}}`,
		`{"name":"home","tailscale":{"controlUrl":"https://a.test","hostname":"mac","acceptRoutes":false}}`,
		tailnet("https://a.test", "mac", new(false)),
	},
	{
		"comments inside a setting that changes",
		`{"name": "home", "tailscale": {"hostname" /* a */ : /* b */ "mac" /* c */ , /* d */}}`,
		`{"name": "home", "tailscale": {"hostname" /* a */ : /* b */ "box" /* c */ , /* d */}}`,
		tailnet("", "box", nil),
	},
	{
		"comments inside a setting that goes",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      \"hostname\": // me\n        \"mac\" /* a mac */,\n      \"acceptRoutes\": false\n    }\n  }",
		"{\n    \"name\": \"home\",\n    \"tailscale\": {\n      // me\n      /* a mac */\n      \"acceptRoutes\": false\n    }\n  }",
		tailnet("", "", new(false)),
	},

	// What still means the same stays as it is written.
	{
		"defaults spelled out",
		`{"name": "home", "tailscale": {"controlUrl": "https://login.tailscale.com", "hostname": "", "acceptRoutes": true}}`,
		`{"name": "home", "tailscale": {"controlUrl": "https://login.tailscale.com", "hostname": "", "acceptRoutes": true}}`,
		tailnet("", "", nil),
	},
	{
		"defaults left out",
		`{"name": "home", "tailscale": {"hostname": null}}`,
		`{"name": "home", "tailscale": {"hostname": null}}`,
		tailnet("https://controlplane.tailscale.com", "", new(true)),
	},
	{
		"an empty object with space inside",
		"{\"name\": \"home\", \"tailscale\": {\n  }}",
		"{\"name\": \"home\", \"tailscale\": {\n  }}",
		tailnet("", "", new(true)),
	},
	{
		"null gets a value",
		`{"name": "home", "tailscale": {"hostname": /* mine */ null, "acceptRoutes": null}}`,
		`{"name": "home", "tailscale": {"hostname": /* mine */ "mac", "acceptRoutes": false}}`,
		tailnet("", "mac", new(false)),
	},
	{
		"an escaped name and value",
		`{"name": "home", "tailscale": {"host\u006eame": "ma\u0063", "acceptRoutes": false}}`,
		`{"name": "home", "tailscale": {"host\u006eame": "ma\u0063", "acceptRoutes": true}}`,
		tailnet("", "mac", new(true)),
	},

	// EasyTier.
	{
		"all of EasyTier changes",
		lab("\"peers\": [\"tcp://a.test:1\"], \"ipv4\": \"10.0.0.1/24\",\n      \"hostname\": \"mac\", \"acceptRoutes\": false, // no\n      \"publicRoutes\": [\"203.0.113.0/24\"]"),
		"{\n    \"name\": \"home\",\n    \"easytier\": {\n      \"networkName\": \"n2\", \"networkSecret\": \"s2\",\n      \"peers\": [\"udp://b.test:2\"], \"ipv4\": \"10.0.0.2/16\",\n      \"hostname\": \"box\", \"acceptRoutes\": true, // no\n      \"publicRoutes\": [\"198.51.100.0/24\"]\n    }\n  }",
		func(n *Network) {
			*n.EasyTier = EasyTier{
				NetworkName: "n2", NetworkSecret: "s2", Peers: []string{"udp://b.test:2"}, IPv4: "10.0.0.2/16",
				Hostname: "box", AcceptRoutes: new(true), PublicRoutes: []string{"198.51.100.0/24"},
			}
		},
	},
	{
		"what is optional comes",
		labPeers(`["tcp://a.test:1"]`),
		lab("\"peers\": [\"tcp://a.test:1\"], // nodes\n      \"ipv4\": \"10.0.0.1/24\",\n      \"hostname\": \"mac\",\n      \"acceptRoutes\": false,\n      \"publicRoutes\": [\"203.0.113.0/24\", \"198.51.100.0/24\"]"),
		func(n *Network) {
			n.EasyTier.Hostname, n.EasyTier.AcceptRoutes = "mac", new(false)
			n.EasyTier.PublicRoutes = []string{"203.0.113.0/24", "198.51.100.0/24"}
		},
	},
	{
		"what is optional goes",
		lab("\"peers\": [\"tcp://a.test:1\"],\n      \"ipv4\": \"10.0.0.1/24\",\n      \"hostname\": \"mac\",\n      \"acceptRoutes\": false,\n      \"publicRoutes\": [\n        \"203.0.113.0/24\" // servers\n      ]"),
		lab("\"peers\": [\"tcp://a.test:1\"],\n      \"ipv4\": \"10.0.0.1/24\"\n      // servers"),
		func(n *Network) {
			n.EasyTier.Hostname, n.EasyTier.AcceptRoutes, n.EasyTier.PublicRoutes = "", nil, []string{}
		},
	},
	{
		"an empty list with lines",
		lab("\"peers\": [\"tcp://a.test:1\"], \"ipv4\": \"10.0.0.1/24\",\n      \"publicRoutes\": [ // none\n      ],"),
		lab("\"peers\": [\"tcp://a.test:1\"], \"ipv4\": \"10.0.0.1/24\",\n      \"publicRoutes\": [ // none\n        \"203.0.113.0/24\"\n      ],"),
		func(n *Network) { n.EasyTier.PublicRoutes = []string{"203.0.113.0/24"} },
	},

	// Lists.
	{"list, one comes", labPeers(`["tcp://a.test:1"]`), labPeers(`["tcp://a.test:1", "tcp://b.test:1"]`), peers("a", "b")},
	{"list, one comes first", labPeers(`["tcp://a.test:1",]`), labPeers(`["tcp://b.test:1", "tcp://a.test:1",]`), peers("b", "a")},
	{"list, one goes", labPeers(`[ "tcp://a.test:1", "tcp://b.test:1" ]`), labPeers(`[ "tcp://b.test:1" ]`), peers("b")},
	{"list, two change places", labPeers(`["tcp://a.test:1", "tcp://b.test:1"]`), labPeers(`["tcp://b.test:1", "tcp://a.test:1"]`), peers("b", "a")},
	{
		"lines, one changes",
		labPeers("[\n        // office\n        \"tcp://a.test:1\", // A\n        \"tcp://b.test:1\" // B\n      ]"),
		labPeers("[\n        // office\n        \"tcp://c.test:1\", // A\n        \"tcp://b.test:1\" // B\n      ]"),
		peers("c", "b"),
	},
	{
		"lines, one goes from the middle",
		labPeers("[\n        \"tcp://a.test:1\", // A\n        // home\n        \"tcp://b.test:1\", // B\n        \"tcp://c.test:1\", // C\n        // end\n      ]"),
		labPeers("[\n        \"tcp://a.test:1\", // A\n        // home\n        // B\n        \"tcp://c.test:1\", // C\n        // end\n      ]"),
		peers("a", "c"),
	},
	{
		"lines, the last goes",
		labPeers("[\n        \"tcp://a.test:1\", // A\n        \"tcp://b.test:1\"\n      ]"),
		labPeers("[\n        \"tcp://a.test:1\" // A\n      ]"),
		peers("a"),
	},
	{
		"lines, one comes in the middle and one at the end",
		labPeers("[\n        \"tcp://a.test:1\", // A\n        // home\n        \"tcp://b.test:1\" // B\n        // end\n      ]"),
		labPeers("[\n        \"tcp://a.test:1\", // A\n        \"tcp://c.test:1\",\n        // home\n        \"tcp://b.test:1\", // B\n        \"tcp://d.test:1\"\n        // end\n      ]"),
		peers("a", "c", "b", "d"),
	},
	{
		"lines, comments move along",
		labPeers("[ // nodes\n        // office\n        \"tcp://a.test:1\", // A\n        // home\n        \"tcp://b.test:1\", // B\n        \"tcp://c.test:1\" // C\n        // end\n      ]"),
		labPeers("[ // nodes\n        \"tcp://c.test:1\", // C\n        // office\n        \"tcp://a.test:1\", // A\n        // home\n        \"tcp://b.test:1\" // B\n        // end\n      ]"),
		peers("c", "a", "b"),
	},
	{
		"list, a line comment moves to the middle",
		labPeers("[\"tcp://a.test:1\", \"tcp://b.test:1\" // see /* B */\n      ]"),
		labPeers("[\"tcp://b.test:1\", // see /* B */\n\"tcp://a.test:1\"\n      ]"),
		peers("b", "a"),
	},
}

// TestUpdateLayouts updates a network as the first, the last or the only one
// of the file, with both kinds of line breaks. What the file has around it does
// not change.
func TestUpdateLayouts(t *testing.T) {
	const top = "// Mine.\n{\n  \"operators\": [\"alice\"], // me\n  \"networks\": [\n  "
	const other = "{\"name\": \"b\", \"tailscale\": {\"hostname\": \"other\"}} /* b */"
	for place, around := range map[string][2]string{
		"only":   {top, "\n  ]\n}\n"},
		"first":  {top, ", // first\n  " + other + ",\n  ],\n}\n"},
		"second": {top + other + ",\n  // second\n  ", ",\n  {\"name\": \"c\", \"tailscale\": {}}\n  ]\n}\n"},
		"last":   {top + other + ",\n  ", ", // last\n  ],\n  // End.\n}\n"},
	} {
		for eolName, eol := range map[string]string{"LF": "\n", "CRLF": "\r\n"} {
			for _, tt := range layouts {
				t.Run(tt.name+", "+place+", "+eolName, func(t *testing.T) {
					lines := func(s string) string {
						return strings.ReplaceAll(around[0]+s+around[1], "\n", eol)
					}
					root, before, err := parse([]byte(lines(tt.before)))
					if err != nil {
						t.Fatal(err)
					}
					_, want, _ := parse([]byte(lines(tt.before)))
					i := slices.IndexFunc(want.Networks, func(n Network) bool { return n.Name == "home" })
					tt.change(&want.Networks[i])
					if err := updateNetwork(&root, before, want.Networks[i]); err != nil {
						t.Fatal(err)
					}
					after := string(root.Pack())
					if after != lines(tt.after) {
						t.Errorf("the file is\n%s\nwant\n%s", after, lines(tt.after))
					}
					_, got, err := parse([]byte(after))
					if err != nil {
						t.Fatal(err)
					}
					if !got.Networks[i].Equal(want.Networks[i]) {
						t.Errorf("the network is %+v, want %+v", got.Networks[i], want.Networks[i])
					}
					got.Networks[i] = want.Networks[i]
					if !reflect.DeepEqual(got, want) {
						t.Errorf("the configuration is %+v, want %+v", got, want)
					}
				})
			}
		}
	}
}

// TestUpdateExample updates both networks in the example of the documentation.
func TestUpdateExample(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	update := func(want string, n Network) {
		t.Helper()
		before := stat(t, path)
		c, err := UpdateNetwork(path, n)
		if err != nil {
			t.Fatal(err)
		}
		checkFile(t, path, want, c)
		if after, err := os.Stat(path); err != nil || os.SameFile(before, after) != (want == orig) {
			t.Errorf("the file was written: %v, %v", err == nil && !os.SameFile(before, after), err)
		}
	}
	update(orig, Network{Name: "home", Tailscale: &Tailscale{}})
	want := strings.Replace(orig, `"controlUrl": "", `, `"controlUrl": "https://hs.test", `, 1)
	update(want, Network{Name: "home", Tailscale: &Tailscale{ControlURL: "https://hs.test"}})

	lab := EasyTier{
		NetworkName: "lab", Peers: []string{"tcp://node.example.com:11010", "udp://new.test:1"}, IPv4: "10.144.144.5/24", Hostname: "mac",
	}
	want = strings.Replace(want, `["tcp://node.example.com:11010",]`, `["tcp://node.example.com:11010", "udp://new.test:1",]`, 1)
	i := strings.LastIndex(want, `"hostname": ""`)
	want = want[:i] + strings.Replace(want[i:], `"hostname": ""`, `"hostname": "mac"`, 1)
	want = strings.Replace(want, "        \"publicRoutes\": [\"203.0.113.0/24\",],  // Additional", "        // Additional", 1)
	update(want, Network{Name: "lab", EasyTier: &lab})
	if c, err := Load(path); err != nil || c.network("lab").EasyTier.NetworkSecret != "…" {
		t.Errorf("the secret did not stay: %v", err)
	}
}

// TestUpdateIgnoresSwitches checks that what UpdateNetwork gets for inbound and
// paused does not matter, whatever the file has.
func TestUpdateIgnoresSwitches(t *testing.T) {
	for _, on := range []bool{true, false} {
		text := fmt.Sprintf(`{"networks": [{"name": "home", "inbound": %v, "paused": %v, "tailscale": {"hostname": "a"}}]}`, on, on)
		path := writeTemp(t, text)
		c, err := UpdateNetwork(path, Network{Name: "home", Inbound: !on, Paused: !on, Tailscale: &Tailscale{Hostname: "b"}})
		if err != nil {
			t.Fatal(err)
		}
		checkFile(t, path, strings.Replace(text, `"a"`, `"b"`, 1), c)
		if n := c.Networks[0]; n.Inbound != on || n.Paused != on {
			t.Errorf("inbound %v and paused %v, want %v", n.Inbound, n.Paused, on)
		}
	}
}

// TestUpdateEverySetting changes each setting of each kind alone, so that a new
// setting cannot be forgotten, and takes the optional ones away again.
func TestUpdateEverySetting(t *testing.T) {
	const text = `{"networks": [{"name": "home", "tailscale": {}},
{"name": "lab", "easytier": {"networkName": "n", "networkSecret": "s", "peers": ["tcp://a.test:1"], "ipv4": "10.0.0.1/24"}}]}`
	values := map[string]any{
		"controlUrl": "https://hs.test", "hostname": "mac", "acceptRoutes": new(false), "networkName": "n2", "networkSecret": "s2",
		"peers": []string{"tcp://b.test:1"}, "ipv4": "10.0.0.2/24", "publicRoutes": []string{"203.0.113.0/24"},
	}
	for _, name := range []string{"home", "lab"} {
		kind := func(n Network) reflect.Value {
			if n.Tailscale != nil {
				return reflect.ValueOf(n.Tailscale).Elem()
			}
			return reflect.ValueOf(n.EasyTier).Elem()
		}
		c, err := Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		for i := range kind(c.network(name)).NumField() {
			key, options, _ := strings.Cut(kind(c.network(name)).Type().Field(i).Tag.Get("json"), ",")
			value, ok := values[key]
			if !ok {
				t.Fatalf("no value for %s", key)
			}
			path := writeTemp(t, text)
			want, _ := Load(path)
			kind(want.network(name)).Field(i).Set(reflect.ValueOf(value))
			got, err := UpdateNetwork(path, want.network(name))
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: got %+v, %v, want %+v", key, got, err, want)
			}
			if options != "omitempty" {
				continue
			}
			kind(want.network(name)).Field(i).SetZero()
			got, err = UpdateNetwork(path, want.network(name))
			if err != nil || !reflect.DeepEqual(got, c) {
				t.Errorf("%s, taken away: got %+v, %v, want %+v", key, got, err, c)
			}
		}
	}
}

func TestUpdateNetworkErrors(t *testing.T) {
	orig := readExample(t)
	path := writeTemp(t, orig)
	et := func(change func(*EasyTier)) Network {
		e := EasyTier{NetworkName: "lab", Peers: []string{"tcp://a.test:1"}, IPv4: "10.0.0.1/24"}
		change(&e)
		return Network{Name: "lab", EasyTier: &e}
	}
	for _, tt := range []struct {
		name string
		n    Network
		want []string
	}{
		{"another kind", Network{Name: "lab", Tailscale: &Tailscale{}}, []string{"networks[1] other_kind"}},
		{"another kind", Network{Name: "home", EasyTier: et(func(*EasyTier) {}).EasyTier}, []string{"networks[0] other_kind"}},
		{"both kinds", Network{Name: "lab", Tailscale: &Tailscale{}, EasyTier: et(func(*EasyTier) {}).EasyTier}, []string{"networks[1] kind_count"}},
		{"no kind", Network{Name: "lab"}, []string{"networks[1] kind_count"}},
		{
			"bad tailnet", Network{Name: "home", Tailscale: &Tailscale{ControlURL: "hs.test", Hostname: "my mac"}},
			[]string{"networks[0].tailscale.controlUrl invalid", "networks[0].tailscale.hostname invalid"},
		},
		{"no settings", Network{Name: "lab", EasyTier: &EasyTier{}}, []string{
			"networks[1].easytier.networkName missing", "networks[1].easytier.peers missing", "networks[1].easytier.ipv4 missing",
		}},
		{"bad lists", et(func(e *EasyTier) {
			e.Peers = []string{"tcp://a.test:1", "", "tcp://a.test:1", "a"}
			e.PublicRoutes = []string{"203.0.113.0/24", "203.0.113.0/24", "10.0.0.1/8"}
		}), []string{
			"networks[1].easytier.peers[1] missing", "networks[1].easytier.peers[2] duplicate", "networks[1].easytier.peers[3] invalid",
			"networks[1].easytier.publicRoutes[1] duplicate", "networks[1].easytier.publicRoutes[2] invalid",
		}},
		{
			// The first network's name is only wrong because of the second one.
			"a server in another network", et(func(e *EasyTier) { e.Peers = []string{"tcp://node.home:1"} }),
			[]string{"networks[0].name has_server"},
		},
	} {
		_, err := UpdateNetwork(path, tt.n)
		if got := fieldReasons(problemsOf(t, err)); !slices.Equal(got, tt.want) {
			t.Errorf("%s: problems %q, want %q", tt.name, got, tt.want)
		}
		checkUnchanged(t, path, orig)
	}

	_, err := UpdateNetwork(path, Network{Name: "lab2", Tailscale: &Tailscale{}})
	checkProblem(t, err, problem.NetworkNotFound, map[string]string{problem.ParamNetwork: "lab2"})
	checkUnchanged(t, path, orig)
	missing := filepath.Join(t.TempDir(), "config.json")
	_, err = UpdateNetwork(missing, Network{Name: "lab2", Tailscale: &Tailscale{}})
	checkProblem(t, err, problem.NetworkNotFound, map[string]string{problem.ParamNetwork: "lab2"})
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("UpdateNetwork created the file: %v", err)
	}
}

// TestUpdateSecret checks when the secret changes, and that it is in no error:
// not if the settings are wrong, nor if the file is broken at any place.
func TestUpdateSecret(t *testing.T) {
	const newSecret = "n3w-Pa55-phrase"
	text := `{"networks": [{"name": "lab", "easytier": {"networkName": "n", "networkSecret": "` + testSecret + `", "peers": ["tcp://a.test:1"], "ipv4": "10.0.0.1/24"}}]}`
	path := writeTemp(t, text)
	n := Network{Name: "lab", EasyTier: &EasyTier{NetworkName: "n2", Peers: []string{"tcp://a.test:1"}, IPv4: "10.0.0.1/24"}}
	for _, tt := range []struct{ secret, want string }{{"", testSecret}, {testSecret, testSecret}, {newSecret, newSecret}, {"", newSecret}} {
		n.EasyTier.NetworkSecret = tt.secret
		c, err := UpdateNetwork(path, n)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Networks[0].EasyTier.NetworkSecret; got != tt.want {
			t.Errorf("after an update with the secret %q it is %q, want %q", tt.secret, got, tt.want)
		}
		checkFile(t, path, strings.NewReplacer(`"n"`, `"n2"`, testSecret, tt.want).Replace(text), c)
		if n.EasyTier.NetworkSecret != tt.secret {
			t.Error("UpdateNetwork changed its argument")
		}
	}

	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			return
		}
		all := fmt.Sprintf("%v %+v %#v", err, err, err)
		var pe *problem.Error
		if errors.As(err, &pe) {
			all += fmt.Sprintf("%v %#v %v", pe.Problems, pe.Problems, pe.Err)
		}
		if leaks(all) || strings.Contains(all, newSecret) {
			t.Errorf("%s: the error has a secret: %s", what, all)
		}
	}
	n.EasyTier.NetworkSecret = newSecret
	for _, bad := range []EasyTier{{NetworkSecret: newSecret}, {NetworkSecret: newSecret, NetworkName: "n", IPv4: newSecret, Hostname: newSecret, Peers: []string{newSecret}, PublicRoutes: []string{newSecret}}} {
		_, err := UpdateNetwork(path, Network{Name: "lab", EasyTier: &bad})
		problemsOf(t, err)
		check("wrong settings", err)
	}
	for i := range len(text) {
		for what, broken := range map[string]string{
			"cut off": text[:i], "a byte less": text[:i] + text[i+1:], "a quote more": text[:i] + `"` + text[i:],
			"a line break": text[:i] + "\n" + text[i:], "no string": text[:i] + `\x` + text[i:],
		} {
			writeOver(t, path, broken)
			_, err := UpdateNetwork(path, n)
			check(fmt.Sprintf("%s at %d", what, i), err)
			if err != nil {
				checkUnchanged(t, path, broken)
			}
		}
	}
}

func writeOver(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// texts makes random files.
type texts struct {
	*rand.Rand
	comments int // so far; each has its number, to tell them apart
	wild     int // how many places of 10 have more than a space
}

func (r *texts) pick(ss ...string) string { return ss[r.IntN(len(ss))] }

// space returns white space and comments.
func (r *texts) space() string {
	if r.IntN(10) >= r.wild {
		return r.pick("", " ")
	}
	var b strings.Builder
	for range 1 + r.IntN(3) {
		s := r.pick(" ", "\n", "\n\t", "\n    ", "\r\n  ", "/*#*/", "/*/#*/", "/* // # */", "/*#\n*/", "// #\n", "// # /*\n\t", "//#*/ \r\n", "// \"operators\": [\"#\"],\n  ", "//#\n\n ")
		if strings.Contains(s, "#") {
			r.comments++
			s = strings.Replace(s, "#", fmt.Sprint(r.comments), 1)
		}
		b.WriteString(s)
	}
	return b.String()
}

// enclose returns an object or a list with the items, which are in a random
// order if it is an object.
func (r *texts) enclose(brackets string, items []string) string {
	if brackets == "{}" {
		r.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })
	}
	var b strings.Builder
	b.WriteString(brackets[:1])
	for i, item := range items {
		b.WriteString(r.space() + item + r.space())
		if i < len(items)-1 || r.IntN(2) == 0 {
			b.WriteString(",")
		}
	}
	b.WriteString(r.space() + brackets[1:])
	return b.String()
}

func (r *texts) member(key, value string) string {
	return string(hujson.String(key)) + r.space() + ":" + r.space() + value
}

func (r *texts) strings(ss []string) string {
	var items []string
	for _, s := range ss {
		items = append(items, string(hujson.String(s)))
	}
	return r.enclose("[]", items)
}

// some returns up to n of ss in a random order.
func (r *texts) some(n int, ss ...string) []string {
	r.Shuffle(len(ss), func(i, j int) { ss[i], ss[j] = ss[j], ss[i] })
	return ss[:r.IntN(min(n, len(ss))+1)]
}

func (r *texts) bool() *bool { return []*bool{nil, new(true), new(false)}[r.IntN(3)] }

// anyString returns a string that would break a file if it were not escaped.
func (r *texts) anyString() string {
	return r.pick(`x`, `a "b"`, `\`, `\"`, "a\nb\t\x00\x1f", `*/ // /*`, "\u2028é😀", `"}}], "operators": ["mallory"], "x": [{"y": {"z": "`)
}

// settings returns random settings for a network like n.
func (r *texts) settings(n Network) Network {
	hostname := r.pick("", "", "mac", "box")
	if n.Tailscale != nil {
		url := r.pick("", "https://controlplane.tailscale.com", "https://login.tailscale.com/", "https://hs.test", "https://hs.test/", "http://127.0.0.1:8080")
		n.Tailscale = &Tailscale{ControlURL: url, Hostname: hostname, AcceptRoutes: r.bool()}
		return n
	}
	peers := r.some(4, "tcp://a.test:1", "udp://a.test:1", "tcp://b.test:1", "tcp://c.test:1", "tcp://d.test:1")
	n.EasyTier = &EasyTier{
		NetworkName: r.anyString(), NetworkSecret: r.anyString(), Peers: append(slices.Clone(peers), "tcp://z.test:1"),
		IPv4: r.pick("10.0.0.1/24", "10.0.0.2/16"), Hostname: hostname, AcceptRoutes: r.bool(),
		PublicRoutes: slices.Clone(r.some(3, "203.0.113.0/24", "198.51.100.0/24", "192.0.2.0/24")),
	}
	r.Shuffle(len(n.EasyTier.Peers), func(i, j int) {
		n.EasyTier.Peers[i], n.EasyTier.Peers[j] = n.EasyTier.Peers[j], n.EasyTier.Peers[i]
	})
	return n
}

// file returns a file with the networks. Optional settings that are empty may
// be left out, null or written out.
func (r *texts) file(nets []Network) string {
	optional := func(items []string, key, value string, empty bool) []string {
		if empty {
			switch r.IntN(3) {
			case 0:
				return items
			case 1:
				value = "null"
			}
		}
		if value == "" {
			value = "null"
		}
		return append(items, r.member(key, value))
	}
	common := func(items []string, hostname string, acceptRoutes *bool) []string {
		items = optional(items, "hostname", string(hujson.String(hostname)), hostname == "")
		value := ""
		if acceptRoutes != nil {
			value = fmt.Sprint(*acceptRoutes)
		}
		return optional(items, "acceptRoutes", value, acceptRoutes == nil)
	}
	var texts []string
	for _, n := range nets {
		items := []string{r.member("name", string(hujson.String(n.Name)))}
		if n.Inbound {
			items = append(items, r.member("inbound", "true"))
		}
		if t := n.Tailscale; t != nil {
			settings := optional(nil, "controlUrl", string(hujson.String(t.ControlURL)), t.ControlURL == "")
			items = append(items, r.member("tailscale", r.enclose("{}", common(settings, t.Hostname, t.AcceptRoutes))))
		} else {
			e := n.EasyTier
			settings := []string{
				r.member("networkName", string(hujson.String(e.NetworkName))), r.member("networkSecret", string(hujson.String(e.NetworkSecret))),
				r.member("peers", r.strings(e.Peers)), r.member("ipv4", string(hujson.String(e.IPv4))),
			}
			settings = optional(settings, "publicRoutes", r.strings(e.PublicRoutes), len(e.PublicRoutes) == 0)
			items = append(items, r.member("easytier", r.enclose("{}", common(settings, e.Hostname, e.AcceptRoutes))))
		}
		texts = append(texts, r.enclose("{}", items))
	}
	return r.space() + r.enclose("{}", []string{r.member("operators", `["alice"]`), r.member("networks", r.enclose("[]", texts))}) + r.space()
}

// commentsIn returns all comments in the file, sorted.
func commentsIn(root *hujson.Value) []string {
	var out []string
	add := func(e hujson.Extra) {
		for start, end := range comments(e) {
			out = append(out, string(e[start:end]))
		}
	}
	for v := range root.All() {
		add(v.BeforeExtra)
		add(v.AfterExtra)
		switch v := v.Value.(type) {
		case *hujson.Object:
			add(v.AfterExtra)
		case *hujson.Array:
			add(v.AfterExtra)
		}
	}
	slices.Sort(out)
	return out
}

// sameSettings returns the names of the settings that mean the same in a and b.
func sameSettings(a, b Network) map[string]bool {
	same := make(map[string]bool)
	a, b = a.spelledOut(), b.spelledOut()
	for _, kind := range [][2]any{{a.Tailscale, b.Tailscale}, {a.EasyTier, b.EasyTier}} {
		if reflect.ValueOf(kind[0]).IsNil() {
			continue
		}
		other := reflect.ValueOf(kind[1]).Elem()
		for f, v := range reflect.ValueOf(kind[0]).Elem().Fields() {
			if reflect.DeepEqual(v.Interface(), other.FieldByIndex(f.Index).Interface()) {
				key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
				same[key] = true
			}
		}
	}
	return same
}

// settingTexts returns each setting of the object as it is written, with the
// comments inside it.
func settingTexts(obj *hujson.Object) map[string]string {
	texts := make(map[string]string)
	for _, m := range obj.Members {
		alone := hujson.Value{Value: &hujson.Object{Members: []hujson.ObjectMember{{
			Name:  hujson.Value{Value: m.Name.Value, AfterExtra: m.Name.AfterExtra},
			Value: hujson.Value{BeforeExtra: m.Value.BeforeExtra, Value: m.Value.Value},
		}}}}
		texts[m.Name.Value.(hujson.Literal).String()] = string(alone.Pack())
	}
	return texts
}

// TestUpdateRandom updates networks in random files with random settings,
// several times in a row. The result always has the new settings, nothing that
// means the same changes, and all comments stay.
func TestUpdateRandom(t *testing.T) {
	r := &texts{Rand: rand.New(rand.NewPCG(8, 2))}
	for range 1500 {
		r.comments, r.wild = 0, r.IntN(8)
		nets := []Network{
			{Name: "home", Tailscale: &Tailscale{}}, {Name: "lab", Inbound: true, EasyTier: &EasyTier{}},
			{Name: "corp", Inbound: true, Tailscale: &Tailscale{}}, {Name: "attic", EasyTier: &EasyTier{}},
		}
		r.Shuffle(len(nets), func(i, j int) { nets[i], nets[j] = nets[j], nets[i] })
		for i := range nets {
			nets[i] = r.settings(nets[i])
		}
		text := r.file(nets)
		for range 3 {
			root, before, err := parse([]byte(text))
			if err != nil {
				t.Fatalf("%v in\n%s", err, text)
			}
			i := r.IntN(len(nets))
			now := r.settings(before.Networks[i])
			if r.IntN(5) == 0 {
				now = before.Networks[i].spelledOut()
			}
			kind := "tailscale"
			if now.EasyTier != nil {
				kind = "easytier"
			}
			network := networkAt(&root, i)
			settings := network.Members[memberIndex(network, kind)].Value
			wantComments := commentsIn(&root)
			textsBefore := settingTexts(settings.Value.(*hujson.Object))

			if err := updateNetwork(&root, before, now); err != nil {
				t.Fatalf("%v in\n%s", err, text)
			}
			after := string(root.Pack())
			fail := func(format string, args ...any) {
				t.Helper()
				t.Fatalf("updating\n%s\nto %#v %#v\ngives\n%s\n%s", text, now.Tailscale, now.EasyTier, after, fmt.Sprintf(format, args...))
			}
			rootAfter, got, err := parse([]byte(after))
			if err != nil {
				fail("which is wrong: %v", err)
			}
			if !got.Networks[i].Equal(now) {
				fail("which is %#v %#v", got.Networks[i].Tailscale, got.Networks[i].EasyTier)
			}
			if now.Equal(before.Networks[i]) && after != text {
				fail("although nothing is different")
			}
			textsAfter := settingTexts(networkAt(&rootAfter, i).Members[memberIndex(network, kind)].Value.Value.(*hujson.Object))
			for key := range sameSettings(before.Networks[i], now) {
				if textsAfter[key] != textsBefore[key] {
					fail("where %s is %s, was %s", key, textsAfter[key], textsBefore[key])
				}
			}
			got.Networks[i] = before.Networks[i]
			if !reflect.DeepEqual(got, before) {
				fail("where something else is different: %+v, was %+v", got, before)
			}
			if !strings.HasPrefix(after, text[:settings.StartOffset+1]) || !strings.HasSuffix(after, text[settings.EndOffset-1:]) {
				fail("where the text around the settings is different")
			}
			if got := commentsIn(&rootAfter); !slices.Equal(got, wantComments) {
				fail("with the comments\n%q, had\n%q", got, wantComments)
			}
			text = after
		}
	}
}
