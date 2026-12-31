package osnet

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
)

// maxLANServers is how many DNS servers a LAN can add. It could name any
// address, and take it away from the networks.
const maxLANServers = 3

// lanServers adds the DNS servers that the LAN assigned to the prefixes on
// link.
type lanServers struct {
	// read also returns the service that the servers belong to, if it
	// knows, even when it fails.
	read    func() (service string, servers []string, err error)
	exclude netip.Prefix // the fake IPs
	logger  *slog.Logger

	service string   // the last one known
	last    []string // its servers, from the last read that worked
	failure string   // of the last read, "" if it worked
}

// addTo returns lan with the servers. If it cannot read them, it uses the
// last ones of the same service: without them, all queries could go into a
// network.
func (l *lanServers) addTo(lan []netip.Prefix) []netip.Prefix {
	service, servers, err := l.read()
	if err == nil || service != "" && service != l.service {
		l.service, l.last = service, servers
	}
	if err == nil {
		l.failure = ""
	} else if text := err.Error(); text != l.failure {
		l.logger.Warn("cannot read the DNS servers from DHCP", "err", text)
		l.failure = text
	}
	return withServers(lan, l.last, l.exclude)
}

func withServers(lan []netip.Prefix, servers []string, exclude netip.Prefix) []netip.Prefix {
	n := 0
	for _, s := range servers {
		a, err := netip.ParseAddr(s)
		if err != nil || !isUnicast4(a) {
			continue
		}
		if exclude.Contains(a) || slices.ContainsFunc(lan, func(p netip.Prefix) bool { return p.Contains(a) }) {
			continue
		}
		lan = append(lan, netip.PrefixFrom(a, 32))
		if n++; n == maxLANServers {
			break
		}
	}
	slices.SortFunc(lan, netip.Prefix.Compare)
	return lan
}

func isUnicast4(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && a.As4()[0] != 0 && a.As4()[0] < 240
}

// parsePrimary returns the ID of the primary service from what show prints
// for globalIPv4, "" if there is none.
func parsePrimary(output string) (string, error) {
	items, err := parseShow(output, 1)
	if err != nil {
		return "", err
	}
	ids := items[0].values("PrimaryService")
	if len(ids) == 0 {
		return "", nil
	}
	// It becomes a part of the next commands.
	if !validService(ids[0]) {
		return "", fmt.Errorf("unexpected service ID %.100q", ids[0])
	}
	return ids[0], nil
}

func validService(id string) bool {
	return id != "" && len(id) <= 128 && !strings.ContainsFunc(id, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.')
	})
}

// showServers asks for what the user entered, the DHCP lease, and the DNS
// servers in use. Only the last one has text from the LAN.
func showServers(service string) string {
	path := ":/Network/Service/" + service
	return "show Setup" + path + "/DNS\nshow State" + path + "/DHCP\nshow State" + path + "/DNS\n"
}

// parseServers returns the servers in the output of showServers if they came
// from DHCP. Those that the user entered may well be in a network.
func parseServers(output string) ([]string, error) {
	items, err := parseShow(output, 3)
	if err != nil {
		return nil, err
	}
	setup, dhcp, state := items[0], items[1], items[2]
	if len(setup.values("ServerAddresses")) > 0 || dhcp == nil {
		return nil, nil
	}
	return state.values("ServerAddresses"), nil
}

// dictionary has the lines that show prints for one key, nil if the key
// does not exist.
type dictionary []string

// parseShow reads the output of n show commands.
func parseShow(output string, n int) ([]dictionary, error) {
	var items []dictionary
	open := false
	for line := range strings.Lines(output) {
		line = strings.TrimSuffix(line, "\n")
		switch {
		case open && line == "}":
			open = false
		case open:
			items[len(items)-1] = append(items[len(items)-1], line)
		case line == "<dictionary> {":
			items, open = append(items, dictionary{}), true
		case strings.TrimSpace(line) == "No such key":
			items = append(items, nil)
		default:
			return nil, fmt.Errorf("unexpected output of scutil: %.100q", line)
		}
	}
	if open || len(items) != n {
		return nil, errors.New("incomplete output of scutil")
	}
	return items, nil
}

// values returns the value of key, or its elements if it is an array.
func (d dictionary) values(key string) []string {
	i := slices.IndexFunc(d, func(line string) bool { return strings.HasPrefix(line, "  "+key+" : ") })
	if i < 0 {
		return nil
	}
	value := strings.TrimPrefix(d[i], "  "+key+" : ")
	if value != "<array> {" {
		return []string{value}
	}
	var list []string
	for _, line := range d[i+1:] {
		if line == "  }" {
			break
		}
		if _, v, ok := strings.Cut(line, " : "); ok {
			list = append(list, v)
		}
	}
	return list
}
