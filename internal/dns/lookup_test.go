package dns

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// pairs shows addresses as "<remote> <local>".
func pairs(addrs []Address) []string {
	var s []string
	for _, a := range addrs {
		local := "unreachable"
		if a.Local.IsValid() {
			local = a.Local.String()
		}
		s = append(s, a.Remote.String()+" "+local)
	}
	return s
}

func TestLookup(t *testing.T) {
	const long = "a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a.a." // 50 characters
	label := strings.Repeat("a", 63)
	for _, tt := range []struct {
		name    string
		answers []string // of corp's resolver
		from    string   // "" if no network answers
		want    []string
	}{
		{name: "db.home", from: "home", want: []string{"100.64.0.1 100.64.0.1"}},
		{name: "db.corp", from: "corp", want: []string{"100.64.0.1 198.19.1.0"}},
		{name: "DB.Corp.", from: "corp", want: []string{"100.64.0.1 198.19.1.0"}},
		{name: "two.corp", from: "corp", want: []string{"100.64.0.6 100.64.0.6", "100.64.0.7 198.19.1.1"}},
		{name: "laptop.home", from: "home", want: []string{"100.64.0.9 198.19.0.1"}},
		{name: "laptop-1.corp", from: "corp", want: []string{"100.64.0.8 198.19.0.1"}},
		{name: "full.corp", from: "corp", want: []string{"100.64.0.5 unreachable"}},
		{name: "odd.corp", from: "corp", want: []string{"127.0.0.1 unreachable", "203.0.113.7 unreachable"}},
		{name: "six.corp", from: "corp"},
		{name: "nobody.home", from: "home"},
		{name: "a.db.home", from: "home"},
		{name: "home", from: "home"},
		{name: "lb._dns-sd._udp.home", from: "home"},
		{name: "数据库.home", from: "home"},

		{
			name: "X.corp.example.com.",
			answers: []string{
				"x.corp.example.com 60 A 100.64.0.1", "x.corp.example.com 60 A 100.64.0.2", "x.corp.example.com 60 A 100.64.0.5",
				"x.corp.example.com 60 A 100.64.0.8", "x.corp.example.com 60 A 198.19.1.0", "x.corp.example.com 60 A 203.0.113.5",
				"x.corp.example.com 60 AAAA fd7a::1", "x.corp.example.com 60 CH/A 203.0.113.6", "y.corp.example.com 60 A 203.0.113.7",
			},
			from: "corp",
			want: []string{
				"100.64.0.1 198.19.1.0", "100.64.0.2 unreachable", "100.64.0.5 unreachable",
				"100.64.0.8 198.19.0.1", "198.19.1.0 unreachable", "203.0.113.5 203.0.113.5",
			},
		},
		{
			name:    "x.corp-net.ts.net",
			answers: []string{"x.corp-net.ts.net 60 CNAME cdn.example.org", "cdn.example.org 60 A 100.64.0.1"},
			from:    "corp",
			want:    []string{"100.64.0.1 198.19.1.0"},
		},
		{
			name:    "x.corp-net.ts.net",
			answers: []string{"x.corp-net.ts.net 60 CNAME db.home", "db.home 60 A 100.64.0.1"},
			from:    "corp",
		},
		{name: "x.corp.example.com", from: "corp"},

		{name: "example.org"},
		{name: "db"},
		{name: "db.polynet.internal", from: "home", want: []string{"100.64.0.1 100.64.0.1"}},
		{name: "Two.Polynet.Internal.", from: "corp", want: []string{"100.64.0.6 100.64.0.6", "100.64.0.7 198.19.1.1"}},
		{name: "full.polynet.internal", from: "corp", want: []string{"100.64.0.5 unreachable"}},
		{name: "nobody.polynet.internal"},
		{name: "polynet.internal"},
		{name: "100.64.0.1"},
		{name: "_dns.resolver.arpa"},

		// Not domain names, or just so.
		{name: ""},
		{name: "."},
		{name: ".."},
		{name: "db.home.."},
		{name: ".home"},
		{name: "db..home"},
		{name: label + ".home", from: "home"},
		{name: "a" + label + ".home"},
		{name: strings.Repeat(long, 4) + strings.Repeat("a", 48) + ".home", from: "home"}, // 253 characters
		{name: strings.Repeat(long, 4) + strings.Repeat("a", 49) + ".home"},
		{name: strings.Repeat(long, 4) + strings.Repeat("a", 50) + ".home"},
		{name: strings.Repeat(long, 6) + "home"}, // 304, more than a byte can count
	} {
		w := newWorld()
		w.corp.Resolver = respondRecords(tt.answers...)
		from, addrs, err := w.table().Lookup(t.Context(), tt.name)
		var want *router.Port
		switch tt.from {
		case "home":
			want = w.home.Port
		case "corp":
			want = w.corp.Port
		}
		if got := pairs(addrs); from != want || err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("%q: %v, %q, %v; want %q, %q", tt.name, from, got, err, tt.from, tt.want)
		}
	}
}

// TestLookupFails has names whose addresses are not known.
func TestLookupFails(t *testing.T) {
	broken := errors.New("broken")
	rcode := func(c dnsmessage.RCode) *resolver {
		return respondWith(func(m *dnsmessage.Message) {
			m.RCode = c
			m.Answers = records("x.corp.example.com 60 A 203.0.113.5")
		})
	}
	hang := &resolver{f: func(ctx context.Context, _ []byte) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	for _, tt := range []struct {
		name     string
		lookup   string
		state    network.State
		resolver *resolver
		is       error // that the error wraps, if any
		text     string
		after    time.Duration
	}{
		{name: "not connected", lookup: "db.corp", state: network.Connecting, is: ErrNotConnected},
		{name: "not connected, and no such host", lookup: "nobody.corp", state: network.NeedsLogin, is: ErrNotConnected},
		{
			name: "the resolver fails", lookup: "x.corp.example.com", state: network.Connected, is: broken,
			resolver: &resolver{f: func(context.Context, []byte) ([]byte, error) { return nil, broken }},
		},
		{
			name: "the resolver takes too long", lookup: "x.corp.example.com", state: network.Connected, resolver: hang,
			is: context.DeadlineExceeded, after: 5 * time.Second,
		},
		{name: "a server's failure", lookup: "x.corp.example.com", state: network.Connected, resolver: rcode(dnsmessage.RCodeServerFailure), text: "ServerFailure"},
		{name: "a refusal", lookup: "x.corp.example.com", state: network.Connected, resolver: rcode(dnsmessage.RCodeRefused), text: "Refused"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld()
				w.corp.Status.State, w.corp.Resolver = tt.state, tt.resolver
				start := time.Now()
				from, addrs, err := w.table().Lookup(t.Context(), tt.lookup)
				if from != w.corp.Port || addrs != nil || err == nil || time.Since(start) != tt.after {
					t.Fatalf("%v, %q, %v after %v", from, pairs(addrs), err, time.Since(start))
				}
				if tt.is != nil && !errors.Is(err, tt.is) || !strings.Contains(err.Error(), tt.text) {
					t.Errorf("error %q", err)
				}
			})
		})
	}

	// The caller gives up.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	w := newWorld()
	w.corp.Resolver = hang
	if from, _, err := w.table().Lookup(ctx, "x.corp.example.com"); from != w.corp.Port || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v, %v", from, err)
	}
}
