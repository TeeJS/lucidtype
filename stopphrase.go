// stopphrase.go: ending a hands-free dictation by saying a phrase.
package main

import (
	"regexp"
	"strings"
)

var spokenWord = regexp.MustCompile(`[\p{L}\p{N}'’]+`)

// plainQuote writes a curly apostrophe as a straight one.
func plainQuote(s string) string { return strings.ReplaceAll(s, "’", "'") }

// cutStopPhrase reports whether text ends with phrase, ignoring case and
// punctuation, and returns the text without it. An empty phrase never matches.
func cutStopPhrase(text, phrase string) (string, bool) {
	want := spokenWord.FindAllString(phrase, -1)
	at := spokenWord.FindAllStringIndex(text, -1)
	if len(want) == 0 || len(at) < len(want) {
		return text, false
	}
	first := len(at) - len(want)
	for i, w := range want {
		loc := at[first+i]
		if !strings.EqualFold(plainQuote(text[loc[0]:loc[1]]), plainQuote(w)) {
			return text, false
		}
	}
	return strings.TrimRight(text[:at[first][0]], " \t,;:-"), true
}
