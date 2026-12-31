package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
	"time"
)

// feed is the list of versions that the desktop apps read. The Mac app updates
// itself from it with Sparkle, and the Windows app only reads the version. It has
// the newest version and no other, and is a file of every release on GitHub.
var feed = template.Must(template.New("").Parse(`<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
  <channel>
    <title>Polynet</title>
    <sparkle:bundleIdentifier>io.github.liangbai2333.polynet.app</sparkle:bundleIdentifier>
    <item>
      <title>{{.Version}}</title>
      <link>{{.Repository}}/releases/tag/v{{.Version}}</link>
      <pubDate>{{.Date}}</pubDate>
      <sparkle:version>{{.Version}}</sparkle:version>
      <sparkle:shortVersionString>{{.Version}}</sparkle:shortVersionString>
      <sparkle:minimumSystemVersion>26.0</sparkle:minimumSystemVersion>
      <enclosure url="{{.Repository}}/releases/download/v{{.Version}}/{{.File}}" length="{{.Length}}" type="application/octet-stream" sparkle:edSignature="{{.Signature}}"/>
    </item>
  </channel>
</rss>
`))

const repository = "https://github.com/Liangbai2333/polynet"

var (
	releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	fileName       = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// writeFeed signs the disk image of a version and writes the feed, which it signs
// too. tool is Sparkle's sign_update: the feed has a format of its own.
func writeFeed(keyName, tool, version, image, path string) error {
	name := filepath.Base(image)
	if !releaseVersion.MatchString(version) || !fileName.MatchString(name) {
		return fmt.Errorf("%q or %q cannot be in the feed", version, name)
	}
	key, err := readKey(keyName)
	if err != nil {
		return err
	}
	sparkle := func(args ...string) (string, error) {
		cmd := exec.Command(tool, append([]string{"--ed-key-file", "-"}, args...)...)
		cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString(key.Seed()))
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%s: %w: %s", filepath.Base(tool), err, bytes.TrimSpace(out))
		}
		return strings.TrimSpace(string(out)), nil
	}
	data, err := os.ReadFile(image)
	if err != nil {
		return err
	}
	// The same as what sign_update says for a file that is not a feed.
	signature := ed25519.Sign(key, data)
	var text bytes.Buffer
	if err := feed.Execute(&text, map[string]any{
		"Version": version, "Repository": repository, "File": name, "Length": len(data),
		"Signature": base64.StdEncoding.EncodeToString(signature), "Date": time.Now().UTC().Format(time.RFC1123Z),
	}); err != nil {
		return err
	}
	if err := os.WriteFile(path, text.Bytes(), 0o644); err != nil {
		return err
	}
	if _, err := sparkle(path); err != nil {
		return err
	}
	// As the apps do it.
	_, err = sparkle("--verify", path)
	_, imageErr := sparkle("--verify", image, base64.StdEncoding.EncodeToString(signature))
	return errors.Join(err, imageErr)
}
