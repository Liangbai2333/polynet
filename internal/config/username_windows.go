package config

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxUserName is the longest operator name accepted, in bytes. The names of users
// and domains have up to 256 and 255 characters (UNLEN, DNLEN and the length of a
// DNS name), but hardly any has more than 20.
const maxUserName = 1024

// isUserName accepts alice, COMPUTER\alice and DOMAIN\alice. In the names of
// users, Windows allows spaces and the letters of all languages, but not control
// characters and these.
func isUserName(s string) bool {
	if len(s) > maxUserName || !utf8.ValidString(s) || strings.HasPrefix(s, "-") {
		return false
	}
	if domain, name, ok := strings.Cut(s, `\`); ok {
		if strings.TrimSpace(domain) == "" {
			return false
		}
		s = name
	}
	return strings.Trim(s, ". ") != "" && !strings.ContainsAny(s, `\"/[]:;|=,+*?<>@`) && !strings.ContainsFunc(s, unicode.IsControl)
}
