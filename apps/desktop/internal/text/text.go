// Package text has every text of the app in the user's language.
//
// The functions in text_gen.go come from the table in apps/locales, which the
// app for macOS uses too: `python3 apps/locales/generate.py` writes them again. A
// message with two parameters of the same type is a struct, so that they cannot
// be given in the wrong order: text.AttentionSameNameDetail{Name: …, Device: …}.String().
package text

import (
	"strconv"

	"github.com/egoist/mygo/i18n"
)

// Languages are those of the table. The first is for everybody who reads none
// of the others.
var Languages = []string{"en", "zh-Hans"}

// language is the one that the app shows. What a view binds to a text follows
// it.
func language() string { return i18n.Locale() }

// number writes n as both languages do.
func number(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// plural chooses between the two forms that English has.
func plural(n int, one, other string) string {
	if n == 1 {
		return one
	}
	return other
}
