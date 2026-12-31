// Package release finds out which version of Polynet is the newest. Every release
// on GitHub has a list that says so. The app for macOS updates itself from it; this
// app only reads the version, and leaves the rest to the user.
package release

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"
)

const (
	list  = "https://github.com/Liangbai2333/polynet/releases/latest/download/appcast.xml"
	pages = "https://github.com/Liangbai2333/polynet/releases/tag/v"

	patience = 15 * time.Second // for all of it
	mostData = 1 << 20
)

// Version is that of a release, such as 0.2.0. The zero one stands for none: a
// build that is not a release, or nothing new.
type Version [3]int

var format = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})$`)

// Parse reads a version. It takes nothing but three numbers: what it returns
// becomes part of an address, and is shown to the user.
func Parse(s string) (Version, error) {
	parts := format.FindStringSubmatch(s)
	if parts == nil {
		return Version{}, fmt.Errorf("%.40q is not a version like 0.2.0", s)
	}
	var v Version
	for i := range v {
		v[i], _ = strconv.Atoi(parts[i+1])
	}
	return v, nil
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// Newer says whether it is newer than the other one.
func (v Version) Newer(than Version) bool { return slices.Compare(v[:], than[:]) > 0 }

// Page is the web page of the release, with its files and what is new in it.
func (v Version) Page() string { return pages + v.String() }

func (v Version) MarshalText() ([]byte, error) { return []byte(v.String()), nil }

func (v *Version) UnmarshalText(text []byte) (err error) {
	*v, err = Parse(string(text))
	return err
}

// Latest asks GitHub for the newest version. Of this computer it tells nothing but
// the version of this app.
func Latest(ctx context.Context, this Version) (Version, error) {
	return source{list, patience, http.DefaultTransport.(*http.Transport), systemProxy()}.latest(ctx, this)
}

type source struct {
	list      string
	patience  time.Duration
	transport *http.Transport
	proxy     manualProxy
}

func (s source) latest(ctx context.Context, this Version) (Version, error) {
	check := func(to *http.Request, via []*http.Request) error {
		switch { // GitHub keeps the files of releases somewhere else
		case to.URL.Scheme != "https":
			return errors.New("the address is not one with https")
		case len(via) >= 5:
			return errors.New("it leads from one address to the next")
		}
		return nil
	}
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, s.list, nil)
	if err != nil {
		return Version{}, err
	}
	if err := check(ask, nil); err != nil {
		return Version{}, err
	}
	name := "Polynet/" + this.String()
	ask.Header.Set("User-Agent", name)

	// Only for this time: a proxy program may be off the next time.
	transport := s.transport.Clone()
	defer transport.CloseIdleConnections()
	transport.Proxy = s.proxy.choose
	transport.ProxyConnectHeader = http.Header{"User-Agent": {name}}
	client := http.Client{Transport: transport, Timeout: s.patience, CheckRedirect: check}
	answer, err := client.Do(ask)
	if err != nil {
		return Version{}, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return Version{}, errors.New(answer.Status)
	}
	data, err := io.ReadAll(io.LimitReader(answer.Body, mostData+1))
	if err != nil {
		return Version{}, err
	}
	if len(data) > mostData {
		return Version{}, errors.New("the list of versions is too long")
	}
	return first(data)
}

// first is the version of the first item of the list, which is the newest one.
// Nothing else in it is used: only macOS checks who has signed it.
func first(data []byte) (Version, error) {
	var rss struct {
		Items []struct {
			Version string `xml:"http://www.andymatuschak.org/xml-namespaces/sparkle shortVersionString"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(data, &rss); err != nil {
		return Version{}, err
	}
	if len(rss.Items) == 0 {
		return Version{}, errors.New("the list of versions is empty")
	}
	return Parse(rss.Items[0].Version)
}
