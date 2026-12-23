// tidy.go: the changes made to a transcript without any AI: removing "um" and
// "uh", and turning spoken "comma", "new line" and "new paragraph" into what
// they name. Both are switches in Settings, off unless the user turns them on.
package main

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// fillerWords are dropped when they stand alone as a word. "ah" and "er" are
// left out on purpose: "ER" and "ah, I see" mean something.
var fillerWords = map[string]bool{
	"um": true, "umm": true, "uh": true, "uhh": true, "uhm": true, "erm": true,
}

// removeFillers drops filler words and tidies the punctuation they leave
// behind. A word like "uh-huh" is not a filler.
func removeFillers(text string) string {
	var out []string
	capitalizeNext := false
	for _, word := range strings.Fields(text) {
		core := strings.TrimRight(word, ",.;:!?…")
		if fillerWords[strings.ToLower(core)] {
			end := word[len(core):]
			switch {
			case len(out) == 0 || endsSentence(out[len(out)-1]):
				capitalizeNext = true // the filler started the sentence
			case strings.ContainsAny(end, ".!?"):
				// "that's it, uh." keeps its full stop.
				out[len(out)-1] = strings.TrimRight(out[len(out)-1], ",;:") + end
			}
			continue
		}
		if capitalizeNext {
			word = capitalizeFirst(word)
			capitalizeNext = false
		}
		out = append(out, word)
	}
	return strings.Join(out, " ")
}

func endsSentence(word string) bool {
	return strings.HasSuffix(word, ".") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, "?")
}

func capitalizeFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// spokenCommand finds a command with the punctuation the speech model tends to
// put around it ("Hello, comma, how").
var spokenCommand = regexp.MustCompile(`(?i)\b(new[ -]?line|new paragraph|comma)\b`)

// talkingAbout are the words that mean the command is being discussed, not
// given: "add a comma", "a new line of products".
var talkingAbout = map[string]bool{
	"a": true, "an": true, "the": true, "this": true, "that": true, "one": true,
	"no": true, "another": true, "each": true, "every": true, "missing": true,
	"extra": true, "oxford": true, "serial": true, "brand": true, "of": true,
}

// compoundAfter marks "comma separated" and the like, which name a thing.
var compoundAfter = regexp.MustCompile(`(?i)^(-| (separated?|delimited|splice)\b)`)

// spokenFormatting replaces the spoken commands. It can return text that
// starts or ends with line breaks, so callers must not TrimSpace the result.
func spokenFormatting(text string) string {
	var out strings.Builder
	rest := text
	capitalize := false
	for {
		loc := spokenCommand.FindStringIndex(rest)
		if loc == nil {
			break
		}
		before, command, after := rest[:loc[0]], strings.ToLower(rest[loc[0]:loc[1]]), rest[loc[1]:]
		words := strings.Fields(out.String() + before)
		discussed := len(words) > 0 && talkingAbout[strings.ToLower(strings.TrimRight(words[len(words)-1], ",.;:!?"))]
		if discussed || compoundAfter.MatchString(after) {
			kept := rest[:loc[1]]
			if capitalize {
				kept, capitalize = capitalizeFirst(kept), false
			}
			out.WriteString(kept)
			rest = after
			continue
		}
		if capitalize {
			before = capitalizeFirst(before)
		}
		before = strings.TrimRight(before, " \t")
		after = strings.TrimLeft(strings.TrimLeft(after, ",.;:!?"), " \t")
		capitalize = false
		if command == "comma" {
			before = strings.TrimRight(before, ",.;:")
			out.WriteString(before)
			out.WriteString(",")
			if after != "" && !strings.HasPrefix(after, "\n") {
				out.WriteString(" ")
			}
		} else {
			out.WriteString(before)
			if command == "new paragraph" {
				out.WriteString("\n\n")
			} else {
				out.WriteString("\n")
			}
			capitalize = true
		}
		rest = after
	}
	if capitalize {
		rest = capitalizeFirst(rest)
	}
	out.WriteString(rest)
	return out.String()
}

// tidyTranscript applies the switches the user turned on. The result is ""
// when nothing but fillers was said.
func tidyTranscript(text string, cfg Config) string {
	if cfg.RemoveFillers {
		text = removeFillers(text)
	}
	if cfg.SpokenFormatting {
		text = joinDots(spokenFormatting(text))
	}
	return text
}

// joinPieces joins the pieces of one recording with spaces, but never puts a
// space next to a line break.
func joinPieces(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		s := b.String()
		if s != "" && !strings.HasSuffix(s, "\n") && !strings.HasPrefix(p, "\n") && !strings.HasPrefix(p, ",") {
			b.WriteString(" ")
		}
		b.WriteString(p)
	}
	return b.String()
}

// trimDictation trims the spaces around dictated text and keeps the line
// breaks the user asked for by voice.
func trimDictation(s string) string { return strings.Trim(s, " \t\r") }
