package release

import (
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// manualProxy is what the user has filled in as a proxy in the settings of the
// system, or what a proxy program has filled in for them. It is as Windows writes it
// (WINHTTP_PROXY_INFO). A script that finds a proxy is not supported.
type manualProxy struct {
	servers string // "127.0.0.1:7890" or "http=127.0.0.1:7890;https=127.0.0.1:7891"
	except  string // "localhost;127.*;*.example.com;<local>"
}

// choose finds the proxy for a request, or nil for none. One in the environment comes
// first, and then it is as always in Go.
func (p manualProxy) choose(r *http.Request) (*url.URL, error) {
	if os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" {
		return http.ProxyFromEnvironment(r)
	}
	return p.find(r.URL), nil
}

// find finds the proxy for an address with https. What it cannot read is no proxy.
func (p manualProxy) find(to *url.URL) *url.URL {
	if p.excepts(to) {
		return nil
	}
	server := ""
	for _, entry := range entries(p.servers) {
		protocol, its, only := strings.Cut(entry, "=")
		if only && strings.EqualFold(protocol, "https") {
			server = its
			break
		}
		if !only && server == "" { // for all protocols that have none of their own
			server = entry
		}
	}
	return proxyAddress(server)
}

func proxyAddress(server string) *url.URL {
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	// Its error would have the password in it, if there is one.
	u, err := url.Parse(server)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" {
		return nil
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return nil
		}
	}
	return u
}

// excepts says whether the address is one of those to reach without a proxy.
func (p manualProxy) excepts(to *url.URL) bool {
	host := strings.ToLower(to.Hostname())
	port := to.Port()
	if port == "" {
		port = "443"
	}
	for _, entry := range entries(strings.ToLower(p.except)) {
		if entry == "<local>" {
			if !strings.ContainsAny(host, ".:") {
				return true
			}
			continue
		}
		entry = strings.TrimPrefix(entry, "https://")
		pattern, err := regexp.Compile("^" + strings.ReplaceAll(regexp.QuoteMeta(entry), `\*`, ".*") + "$")
		if err == nil && (pattern.MatchString(host) || pattern.MatchString(host+":"+port)) {
			return true
		}
	}
	return false
}

func entries(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return strings.ContainsRune("; \t\r\n", r) })
}
