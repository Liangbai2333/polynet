//go:build unix

package config

// maxUserName is the longest operator name accepted, in bytes. It is the
// largest login name macOS and Linux allow (MAXLOGNAME, LOGIN_NAME_MAX).
const maxUserName = 255

// isUserName accepts a portable POSIX user name, of letters, digits, '.', '_' and
// '-', not starting with '-'.
func isUserName(s string) bool {
	if len(s) == 0 || len(s) > maxUserName || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}
