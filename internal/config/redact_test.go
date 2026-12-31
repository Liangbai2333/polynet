package config

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const testSecret = "s3cret-Pa55"

func secretValues() map[string]any {
	et := EasyTier{
		NetworkName:   "lab",
		NetworkSecret: testSecret,
		Peers:         []string{"tcp://node.example.com:11010"},
		IPv4:          "10.144.144.5/24",
	}
	n := Network{Name: "lab", EasyTier: &et}
	c := Config{Operators: []string{"alice"}, Networks: []Network{{Name: "home", Tailscale: &Tailscale{}}, n}}
	return map[string]any{
		"EasyTier":  et,
		"*EasyTier": &et,
		"Network":   n,
		"*Network":  &n,
		"Config":    c,
		"*Config":   &c,
		"[]Network": c.Networks,
	}
}

// leaks reports whether s contains the secret, also as hex (%x).
func leaks(s string) bool {
	return strings.Contains(s, testSecret) || strings.Contains(strings.ToLower(s), hex.EncodeToString([]byte(testSecret)))
}

func TestFmtHidesSecret(t *testing.T) {
	for name, v := range secretValues() {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%10v", "%d"} {
			s := fmt.Sprintf(verb, v)
			if leaks(s) {
				t.Errorf("Sprintf(%q, %s) = %s", verb, name, s)
			}
		}
		if s := fmt.Sprint(v); leaks(s) {
			t.Errorf("Sprint(%s) = %s", name, s)
		}
	}
	// The output is still useful.
	et := secretValues()["EasyTier"]
	if got, want := fmt.Sprintf("%+v", et), "{NetworkName:lab NetworkSecret:<redacted> Peers:[tcp://node.example.com:11010] IPv4:10.144.144.5/24 Hostname: AcceptRoutes:<nil> PublicRoutes:[]}"; got != want {
		t.Errorf("%%+v = %s, want %s", got, want)
	}
	if got, want := fmt.Sprintf("%#v", et), `config.EasyTier{NetworkName:"lab", NetworkSecret:"<redacted>", Peers:[]string{"tcp://node.example.com:11010"}, IPv4:"10.144.144.5/24", Hostname:"", AcceptRoutes:(*bool)(nil), PublicRoutes:[]string(nil)}`; got != want {
		t.Errorf("%%#v = %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(EasyTier{}), "{  []   <nil> []}"; got != want {
		t.Errorf("empty secret: Sprint = %q, want %q", got, want)
	}
}

func TestSlogHidesSecret(t *testing.T) {
	for _, h := range []struct {
		name string
		new  func(*bytes.Buffer) slog.Handler
	}{
		{"text", func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) }},
		{"json", func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) }},
	} {
		for name, v := range secretValues() {
			if name == "[]Network" && h.name == "json" {
				// slog.JSONHandler gives lists to encoding/json, which
				// sees the secret; see the comment in redact.go.
				continue
			}
			var b bytes.Buffer
			log := slog.New(h.new(&b))
			log.Info("msg", "value", v)
			log.With("value", v).Info("with")
			log.Info("group", slog.Group("g", "value", v))
			if leaks(b.String()) {
				t.Errorf("%s handler, %s:\n%s", h.name, name, b.String())
			}
			if !strings.Contains(b.String(), "lab") {
				t.Errorf("%s handler, %s: output lacks the network:\n%s", h.name, name, b.String())
			}
		}
	}
	var b bytes.Buffer
	slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: dropTime})).Info("add", "network", secretValues()["Network"])
	want := `level=INFO msg=add network.name=lab network.inbound=false network.easytier.networkName=lab network.easytier.networkSecret=<redacted> network.easytier.peers=[tcp://node.example.com:11010] network.easytier.ipv4=10.144.144.5/24 network.easytier.hostname="" network.easytier.acceptRoutes=true network.easytier.publicRoutes=[]` + "\n"
	if b.String() != want {
		t.Errorf("text output\n%s\nwant\n%s", b.String(), want)
	}
}

func TestSlogShowsFakeipRange(t *testing.T) {
	var b bytes.Buffer
	log := slog.New(slog.NewTextHandler(&b, &slog.HandlerOptions{ReplaceAttr: dropTime}))
	log.Info("load", "config", Config{FakeipRange: "10.200.0.0/16"})
	if want := "level=INFO msg=load config.fakeipRange=10.200.0.0/16\n"; b.String() != want {
		t.Errorf("text output\n%s\nwant\n%s", b.String(), want)
	}
}

func dropTime(groups []string, a slog.Attr) slog.Attr {
	if a.Key == slog.TimeKey && len(groups) == 0 {
		return slog.Attr{}
	}
	return a
}

// The file needs the secret: encoding/json must still see it.
func TestJSONKeepsSecret(t *testing.T) {
	b, err := json.Marshal(secretValues()["Network"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"networkSecret":"`+testSecret+`"`) {
		t.Errorf("json.Marshal = %s, want the secret", b)
	}
}
