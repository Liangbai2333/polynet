package model

import (
	"strings"
	"unicode"

	"github.com/liangbai2333/polynet/internal/problem"
)

// User is the name of this account as the daemon knows it, if that is why it does
// not talk to the app. It is what the operators in the configuration file have to
// contain.
func (e *DaemonError) User() string {
	if e == nil || e.Kind != NotAllowed || len(e.Problems) == 0 {
		return ""
	}
	return e.Problems[0].Params[problem.ParamUser]
}

// CommandToAllow is what an administrator pastes into a terminal to let an account
// use Polynet. The service that is installed only gets to know the account, and the
// networks stay connected. It is the same for PowerShell and cmd:
//
//   - Between double quotes, neither of them takes a space or a character like & for
//     the end of the command.
//   - There, PowerShell still looks for $, ` and other kinds of double quotes, and a `
//     takes that from them. For cmd it is part of the name. Polynet then does not find
//     the account, and changes nothing.
//   - Nothing keeps cmd from replacing what is between two %.
//
// It returns "" if there is no such command: for a name with a character that would
// need more than that or that nobody could see, and for an account whose name the
// daemon does not know, so that it only says its SID.
func CommandToAllow(user string) string {
	plain := true
	var quoted strings.Builder
	for i, r := range user {
		switch {
		case !unicode.IsPrint(r), r == '"', r == '%':
			return ""
		case strings.ContainsRune("$`“”„", r):
			quoted.WriteByte('`')
			plain = false
		// PowerShell can take a word that begins with a digit for a number.
		case !unicode.IsLetter(r) && (i == 0 || !unicode.IsDigit(r) && !strings.ContainsRune(`._-\`, r)):
			plain = false
		}
		quoted.WriteRune(r)
	}
	if user == "" || strings.HasSuffix(user, `\`) || strings.HasPrefix(user, "S-1-") {
		return ""
	}
	if !plain {
		user = `"` + quoted.String() + `"`
	}
	return "polynet install --operator " + user
}
