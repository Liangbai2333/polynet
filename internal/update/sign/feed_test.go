package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestFeed uses a program in place of Sparkle's, which notes what it is asked.
func TestFeed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("it needs a shell")
	}
	dir := t.TempDir()
	key, image, path, tool := filepath.Join(dir, "key.pem"), filepath.Join(dir, "Polynet-0.2.0.dmg"), filepath.Join(dir, "appcast.xml"), filepath.Join(dir, "sign_update")
	if err := run([]string{"new", key}, nil); err != nil {
		t.Fatal(err)
	}
	private, err := readKey(key)
	if err != nil {
		t.Fatal(err)
	}
	seed := base64.StdEncoding.EncodeToString(private.Seed())
	write := func(path, text string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(image, "the app", 0o600)
	write(tool, `#!/bin/sh
[ "$(cat)" = "`+seed+`" ] || { echo "another key"; exit 1; }
echo "$@" >>"`+dir+`/asked"
[ "$3" != --verify ] || exit 0
echo "<!-- signed -->" >>"$3"
`, 0o700)

	if err := run([]string{"feed", key, tool, "0.2.0", image, path}, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), seed) || !strings.HasSuffix(string(data), "<!-- signed -->\n") {
		t.Errorf("the feed:\n%s", data)
	}
	var rss struct {
		App   string `xml:"channel>bundleIdentifier"`
		Items []struct {
			Link      string `xml:"link"`
			Version   string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle version"`
			Short     string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString"`
			Enclosure struct {
				URL       string `xml:"url,attr"`
				Length    int    `xml:"length,attr"`
				Signature string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle edSignature,attr"`
			} `xml:"enclosure"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(data, &rss); err != nil || len(rss.Items) != 1 {
		t.Fatalf("%v:\n%s", err, data)
	}
	item := rss.Items[0]
	signature, _ := base64.StdEncoding.DecodeString(item.Enclosure.Signature)
	if rss.App != "io.github.liangbai2333.polynet.app" || item.Version != "0.2.0" || item.Short != "0.2.0" ||
		item.Link != "https://github.com/Liangbai2333/polynet/releases/tag/v0.2.0" ||
		item.Enclosure.URL != "https://github.com/Liangbai2333/polynet/releases/download/v0.2.0/Polynet-0.2.0.dmg" ||
		item.Enclosure.Length != len("the app") || !ed25519.Verify(private.Public().(ed25519.PublicKey), []byte("the app"), signature) {
		t.Errorf("the feed has %+v", rss)
	}
	asked, _ := os.ReadFile(filepath.Join(dir, "asked"))
	want := "--ed-key-file - " + path + "\n--ed-key-file - --verify " + path + "\n--ed-key-file - --verify " + image + " " + item.Enclosure.Signature + "\n"
	if string(asked) != want {
		t.Errorf("Sparkle was asked for\n%swant\n%s", asked, want)
	}

	for _, args := range [][2]string{{"0.2", image}, {"0.2.0-rc.1", image}, {"v0.2.0", image}, {"0.2.0", filepath.Join(dir, `a"b.dmg`)}} {
		if err := run([]string{"feed", key, tool, args[0], args[1], path}, nil); err == nil {
			t.Errorf("there can be a feed for %q", args)
		}
	}
}
