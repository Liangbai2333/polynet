package osnet

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// Anonymized output of scutil's show.
const (
	noKey = "  No such key\n"

	primarySample = `<dictionary> {
  PrimaryInterface : en0
  PrimaryService : 8D1C0483-0DA5-4646-A055-4985391148C1
  Router : 192.0.2.1
}
`
	leaseSample = `<dictionary> {
  LeaseExpirationTime : 12/22/2026 22:13:40
  LeaseStartTime : 12/22/2026 10:13:40
  Option_1 : <data> 0xffffff00
  Option_6 : <data> 0x0a000035
}
`
	stateSample = `<dictionary> {
  DomainName : lan.example
  SearchDomains : <array> {
    0 : 10.9.9.9
  }
  ServerAddresses : <array> {
    0 : 10.0.0.53
    1 : 2001:db8::53
    2 : 10.0.0.54
  }
}
`
)

func dnsDictionary(servers ...string) string {
	var b strings.Builder
	b.WriteString("<dictionary> {\n  ServerAddresses : <array> {\n")
	for _, s := range servers {
		b.WriteString("    0 : " + s + "\n")
	}
	b.WriteString("  }\n}\n")
	return b.String()
}

func TestParsePrimary(t *testing.T) {
	const id = "8D1C0483-0DA5-4646-A055-4985391148C1"
	service := func(id string) string {
		return strings.Replace(primarySample, "8D1C0483-0DA5-4646-A055-4985391148C1", id, 1)
	}
	for _, tc := range []struct {
		name, output, want string
		fails              bool
	}{
		{"service", primarySample, id, false},
		{"other characters", service("com.example_vpn-1"), "com.example_vpn-1", false},
		{"no network", noKey, "", false},
		{"no service", "<dictionary> {\n  Router : 192.0.2.1\n}\n", "", false},
		{"slash", service("a/b"), "", true},
		{"space", service("a b"), "", true},
		{"tab", service("a\tb"), "", true},
		{"newline", service("a\nremove State:/x"), "a", false}, // a line of its own
		{"pattern", service(".*"), "", true},
		{"not ASCII", service("é"), "", true},
		{"empty", service(""), "", true},
		{"long", service(strings.Repeat("a", 129)), "", true},
		{"nothing", "", "", true},
		{"truncated", primarySample[:60], "", true},
		{"two", primarySample + primarySample, "", true},
		{"other output", "SCDynamicStoreCreate() failed\n", "", true},
	} {
		got, err := parsePrimary(tc.output)
		if got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s: %q, %v, want %q, failure %t", tc.name, got, err, tc.want, tc.fails)
		}
	}
}

func TestShowServers(t *testing.T) {
	const want = "show Setup:/Network/Service/A-1/DNS\nshow State:/Network/Service/A-1/DHCP\nshow State:/Network/Service/A-1/DNS\n"
	if got := showServers("A-1"); got != want {
		t.Errorf("commands %q", got)
	}
}

func TestParseServers(t *testing.T) {
	assigned := []string{"10.0.0.53", "2001:db8::53", "10.0.0.54"}
	for _, tc := range []struct {
		name, setup, dhcp, state string
		want                     []string
		fails                    bool
	}{
		{"DHCP", noKey, leaseSample, stateSample, assigned, false},
		{"the user has only search domains", "<dictionary> {\n  SearchDomains : <array> {\n    0 : example.com\n  }\n}\n", leaseSample, stateSample, assigned, false},
		{"the user has no servers", "<dictionary> {\n}\n", leaseSample, stateSample, assigned, false},
		{"the user has an empty list", dnsDictionary(), leaseSample, stateSample, assigned, false},
		{"the user has a server", dnsDictionary("100.100.100.100"), leaseSample, stateSample, nil, false},
		{"no DHCP", noKey, noKey, stateSample, nil, false},
		{"no DNS", noKey, leaseSample, noKey, nil, false},
		{"DHCP without DNS servers", noKey, leaseSample, "<dictionary> {\n  DomainName : lan.example\n}\n", nil, false},
		{"truncated", noKey, leaseSample, stateSample[:150], nil, true},
		{"nothing", "", "", "", nil, true},
		// The DHCP server chose the domain. It cannot stand in for the
		// user's settings, which come first.
		{"injected", dnsDictionary("100.100.100.100"), leaseSample, strings.Replace(stateSample, "lan.example", "x\n}\n  No such key\n"+leaseSample+"<dictionary> {", 1), nil, true},
	} {
		got, err := parseServers(tc.setup + tc.dhcp + tc.state)
		if !slices.Equal(got, tc.want) || (err != nil) != tc.fails {
			t.Errorf("%s: %q, %v, want %q, failure %t", tc.name, got, err, tc.want, tc.fails)
		}
	}
}

func TestLANServers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		servers []string
		want    []string // besides 10.1.0.0/16
	}{
		{"none", nil, nil},
		{"one", []string{"10.0.0.53"}, []string{"10.0.0.53/32"}},
		{"on link", []string{"10.1.255.1", "10.2.0.1"}, []string{"10.2.0.1/32"}},
		{"twice", []string{"10.0.0.53", "10.0.0.53"}, []string{"10.0.0.53/32"}},
		{"IPv6", []string{"2001:db8::53", "fe80::1%en0", "::ffff:10.0.0.53", "10.0.0.54"}, []string{"10.0.0.54/32"}},
		{"fake IP", []string{"198.19.0.1", "198.19.63.255", "198.19.64.0"}, []string{"198.19.64.0/32"}},
		{"at most three", []string{"9.9.9.9", "8.8.8.8", "7.7.7.7", "1.1.1.1"}, []string{"7.7.7.7/32", "8.8.8.8/32", "9.9.9.9/32"}},
		{"three after the bad ones", []string{"127.0.0.1", "10.1.0.1", "4.4.4.4", "224.0.0.1", "3.3.3.3", "2.2.2.2", "1.1.1.1"},
			[]string{"2.2.2.2/32", "3.3.3.3/32", "4.4.4.4/32"}},
		{"not unicast", []string{"0.0.0.0", "0.0.0.1", "127.0.0.1", "127.0.0.53", "169.254.1.1", "224.0.0.251", "239.1.1.1",
			"240.0.0.1", "255.255.255.255"}, nil},
		{"not addresses", []string{"", " ", "10.0.0", "10.0.0.53/8", "10.0.0.53:53", "dns.example", "010.0.0.53", "<data> 0x0a000035"}, nil},
	} {
		l := lanServers{read: func() (string, []string, error) { return "A", tc.servers, nil }, exclude: prefix("198.19.0.0/18"), logger: slog.Default()}
		want := []netip.Prefix{prefix("10.1.0.0/16")}
		for _, p := range tc.want {
			want = append(want, prefix(p))
		}
		slices.SortFunc(want, netip.Prefix.Compare)
		if got := l.addTo([]netip.Prefix{prefix("10.1.0.0/16")}); !slices.Equal(got, want) {
			t.Errorf("%s: LAN = %v, want %v", tc.name, got, want)
		}
	}
}

// When reading fails, the prefixes and the last servers remain, and the log
// has each error once.
func TestLANServersFailure(t *testing.T) {
	var log bytes.Buffer
	var service string
	var servers []string
	var failure error
	l := lanServers{read: func() (string, []string, error) { return service, servers, failure }, logger: slog.New(slog.NewTextHandler(&log, nil))}
	step := func(name string, err error, now []string, lines int, want ...netip.Prefix) {
		t.Helper()
		servers, failure = now, err
		log.Reset()
		for range 3 {
			if got := l.addTo([]netip.Prefix{prefix("10.1.0.0/16")}); !slices.Equal(got, want) {
				t.Errorf("%s: LAN = %v, want %v", name, got, want)
			}
		}
		if n := strings.Count(log.String(), "\n"); n != lines {
			t.Errorf("%s: %d lines in the log, want %d:\n%s", name, n, lines, log.String())
		}
	}
	lan, server := prefix("10.1.0.0/16"), prefix("10.2.0.53/32")
	stuck, gone := errors.New("scutil: signal: killed"), errors.New("scutil: no such file")
	step("never worked", stuck, nil, 1, lan)
	step("works", nil, []string{"10.2.0.53"}, 0, lan, server)
	step("fails again", stuck, nil, 1, lan, server)
	step("fails in another way", gone, nil, 1, lan, server)
	step("no servers", nil, nil, 0, lan)

	// The servers of one network are no use in the next one.
	service = "A"
	step("works again", nil, []string{"10.2.0.53"}, 0, lan, server)
	step("fails for the same service", stuck, nil, 1, lan, server)
	service = ""
	step("fails before it knows the service", gone, nil, 1, lan, server)
	service = "B"
	step("fails for another service", stuck, nil, 1, lan)
	service = "A"
	step("fails for the first service", stuck, nil, 0, lan)
}
