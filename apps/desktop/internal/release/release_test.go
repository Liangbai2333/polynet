package release

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for text, want := range map[string]Version{"0.2.0": {0, 2, 0}, "1.10.3": {1, 10, 3}, "999999.0.999999": {999999, 0, 999999}} {
		if v, err := Parse(text); err != nil || v != want || v.String() != text {
			t.Errorf("%s: %v, %v", text, v, err)
		}
	}
	for _, text := range []string{
		"", "1", "1.2", "1.2.3.4", "v1.2.3", "1.2.3-rc1", "1.2.3+dirty", "0.0.0-20261230000000-abcdefabcdef", "(devel)", "1..3", "01.2.3", "1.2.1000000",
		"-1.2.3", "+1.2.3", " 1.2.3", "1.2.3\n", "1.2.3/../../x", "１.2.3", "a.b.c",
	} {
		if v, err := Parse(text); err == nil || v != (Version{}) {
			t.Errorf("%q is %v", text, v)
		}
	}
}

func TestNewer(t *testing.T) {
	sorted := []Version{{}, {0, 1, 0}, {0, 1, 9}, {0, 1, 10}, {0, 2, 0}, {1, 0, 0}, {10, 0, 0}}
	for i, a := range sorted {
		for j, b := range sorted {
			if got := a.Newer(b); got != (i > j) {
				t.Errorf("%v newer than %v: %v", a, b, got)
			}
		}
	}
}

func TestPage(t *testing.T) {
	if got := (Version{0, 2, 0}).Page(); got != "https://github.com/Liangbai2333/polynet/releases/tag/v0.2.0" {
		t.Error(got)
	}
}

func TestVersionInAFile(t *testing.T) {
	data, err := json.Marshal(Version{0, 2, 0})
	if err != nil || string(data) != `"0.2.0"` {
		t.Fatalf("%s, %v", data, err)
	}
	var v Version
	if err := json.Unmarshal(data, &v); err != nil || v != (Version{0, 2, 0}) {
		t.Errorf("%v, %v", v, err)
	}
	if err := json.Unmarshal([]byte(`"latest"`), &v); err == nil {
		t.Error("it takes anything")
	}
}

// feed is the list of a release, as our script makes it. Sparkle's tool puts the
// signature at the end.
func feed(items string) string {
	return `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0" xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
  <channel>
    <title>Polynet</title>
    <sparkle:bundleIdentifier>io.github.liangbai2333.polynet.app</sparkle:bundleIdentifier>` + items + `
  </channel>
</rss>
<!-- sparkle-signatures:
edSignature: c2lnbmF0dXJl
length: 1234
-->
`
}

func item(version string) string {
	return `
    <item>
      <title>9.9.9</title>
      <link>https://example.com/9.9.9</link>
      <sparkle:version>9.9.9</sparkle:version>
      <sparkle:shortVersionString>` + version + `</sparkle:shortVersionString>
      <enclosure url="https://example.com/9.9.9.dmg" length="1" type="application/octet-stream" sparkle:edSignature="c2ln"/>
    </item>`
}

// github answers like GitHub, and notes what it is asked.
type github struct {
	*httptest.Server
	mu    sync.Mutex
	asked []*http.Request
}

func serve(t *testing.T, answer http.HandlerFunc) *github {
	g := &github{}
	g.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		g.asked = append(g.asked, r)
		g.mu.Unlock()
		answer(w, r)
	}))
	g.Config.ErrorLog = log.New(io.Discard, "", 0)
	g.StartTLS()
	t.Cleanup(g.Close)
	return g
}

func (g *github) requests() []*http.Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.asked
}

func (g *github) latest(t *testing.T, patience time.Duration) (Version, error) {
	return source{g.URL + "/latest/appcast.xml", patience, g.Client().Transport.(*http.Transport), manualProxy{}}.latest(t.Context(), Version{0, 1, 0})
}

func text(s string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, s) }
}

func TestLatest(t *testing.T) {
	long := func(size int) string {
		list := feed(item("0.2.0"))
		return list + strings.Repeat(" ", size-len(list))
	}
	plain := httptest.NewServer(text(feed(item("0.2.0"))))
	defer plain.Close()
	for name, test := range map[string]struct {
		answer http.HandlerFunc
		want   Version // the zero one for an error
	}{
		"a list":              {text(feed(item("0.2.0"))), Version{0, 2, 0}},
		"the first of two":    {text(feed(item("0.2.0") + item("0.3.0"))), Version{0, 2, 0}},
		"the longest list":    {text(long(mostData)), Version{0, 2, 0}},
		"too long a list":     {text(long(mostData + 1)), Version{}},
		"no item":             {text(feed("")), Version{}},
		"an item without one": {text(feed("<item/>" + item("0.2.0"))), Version{}},
		"another namespace":   {text(strings.ReplaceAll(feed(item("0.2.0")), "andymatuschak", "example")), Version{}},
		"not a version":       {text(feed(item("0.2.0-beta"))), Version{}},
		"more than a version": {text(feed(item("0.2.0 &lt;b&gt;now&lt;/b&gt;"))), Version{}},
		"a web page":          {text("<!doctype html><html><body>Sign in to the Wi-Fi</body></html>"), Version{}},
		"not XML":             {text("0.2.0"), Version{}},
		"half a list":         {text(feed(item("0.2.0"))[:500]), Version{}},
		"nothing":             {text(""), Version{}},
		"no release yet": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(404)
			io.WriteString(w, feed(item("0.2.0")))
		}, Version{}},
		"a server with problems": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(502) }, Version{}},
		"away from https":        {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) }, Version{}},
		"to a file": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "file:///etc/hosts", http.StatusFound)
		}, Version{}},
		"round and round": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/latest/appcast.xml", http.StatusFound)
		}, Version{}},
	} {
		t.Run(name, func(t *testing.T) {
			g := serve(t, test.answer)
			v, err := g.latest(t, 10*time.Second)
			if v != test.want || (err == nil) != (test.want != Version{}) {
				t.Errorf("%v, %v; want %v", v, err, test.want)
			}
			if n := len(g.requests()); n > 5 {
				t.Errorf("asked %d times", n)
			}
		})
	}
}

// GitHub leads from the address of the newest release to that of one, and from
// there to where the file is.
func TestLatestFollowsGitHub(t *testing.T) {
	ways := map[string]string{"/latest/appcast.xml": "/v0.2.0/appcast.xml", "/v0.2.0/appcast.xml": "/files/1234"}
	g := serve(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "who", Value: "you", Path: "/"})
		if to := ways[r.URL.Path]; to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		io.WriteString(w, feed(item("0.2.0")))
	})
	for range 2 {
		if v, err := g.latest(t, 10*time.Second); err != nil || v != (Version{0, 2, 0}) {
			t.Fatalf("%v, %v", v, err)
		}
	}
	if n := len(g.requests()); n != 6 {
		t.Errorf("asked %d times", n)
	}
	// It says nothing about the user.
	for _, r := range g.requests() {
		for name, values := range r.Header {
			switch name {
			case "User-Agent":
				if !slices.Equal(values, []string{"Polynet/0.1.0"}) {
					t.Errorf("%s is %q", name, values)
				}
			case "Accept-Encoding":
			case "Referer":
				if !strings.HasPrefix(values[0], g.URL) {
					t.Errorf("%s is %q", name, values)
				}
			default:
				t.Errorf("it sends %s: %q", name, values)
			}
		}
	}
}

func TestLatestTakesTooLong(t *testing.T) {
	for name, answer := range map[string]func(w http.ResponseWriter){
		"no answer": func(http.ResponseWriter) {},
		"half of one": func(w http.ResponseWriter) {
			fmt.Fprint(w, feed(item("0.2.0"))[:300])
			http.NewResponseController(w).Flush()
		},
	} {
		t.Run(name, func(t *testing.T) {
			over := make(chan struct{})
			g := serve(t, func(w http.ResponseWriter, r *http.Request) {
				answer(w)
				<-over
			})
			defer close(over)
			start := time.Now()
			if v, err := g.latest(t, 50*time.Millisecond); err == nil {
				t.Errorf("version %v", v)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("it took %v", took)
			}
		})
	}
}
