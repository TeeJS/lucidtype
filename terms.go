// terms.go: the user's list of names and terms, imported from a CSV file.
//
// Two uses: a "heard as" spelling is replaced with the term right after speech
// recognition (every dictation mode, Raw included), and the terms are added to
// the AI instructions so Cleanup and Rewrite keep their spelling.
package main

import (
	_ "embed"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Term is one name or term and the ways speech recognition gets it wrong.
type Term struct {
	Term    string   `json:"term"`
	HeardAs []string `json:"heard_as,omitempty"`
}

// defaultTermsPrompt is the sentence the terms are listed under. A prompt, so
// it is data and can be overridden in config.json (terms_prompt).
//
//go:embed terms_prompt.txt
var defaultTermsPrompt string

// parseTermsCSV reads "term, heard as, heard as, …" lines. Only the first
// column is required. A first line starting with "term" is a header.
func parseTermsCSV(data []byte) ([]Term, error) {
	text := strings.TrimPrefix(string(data), "\ufeff") // Excel's byte-order mark
	if !utf8.ValidString(text) {
		return nil, errors.New("the file isn't UTF-8 text; in Excel, save it as \"CSV UTF-8\"")
	}
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	r.LazyQuotes = true

	var out []Term
	index := map[string]int{} // term -> position, so repeated rows merge
	for line := 0; ; line++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("can't read the CSV: %w", err)
		}
		term := strings.TrimSpace(rec[0])
		if term == "" || (line == 0 && strings.EqualFold(term, "term")) {
			continue
		}
		i, seen := index[term]
		if !seen {
			i = len(out)
			index[term] = i
			out = append(out, Term{Term: term})
		}
		for _, h := range rec[1:] {
			if h = strings.TrimSpace(h); h != "" {
				out[i].HeardAs = append(out[i].HeardAs, h)
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("there are no terms in that file")
	}
	return out, nil
}

// gluedCause finds "'cause" stuck to the word before it ("it'cause"), which
// speech servers (Parakeet) do.
var gluedCause = regexp.MustCompile(`(?i)(\p{L})['\x{2019}](cause)\b`)

// unglueCause makes it two words again. Without this the text reads
// "it'because" once "cause" is spelled out, by a term or by the AI.
func unglueCause(text string) string {
	return gluedCause.ReplaceAllString(text, "${1} '${2}")
}

// applyTerms replaces every "heard as" spelling in text with its term. It
// ignores case, matches whole words only, and goes through the text once, so
// one replacement is never replaced again.
func applyTerms(text string, terms []Term) string {
	type alias struct{ heard, term string }
	var aliases []alias
	for _, t := range terms {
		for _, h := range t.HeardAs {
			if len(strings.Fields(h)) > 0 {
				aliases = append(aliases, alias{strings.Join(strings.Fields(h), " "), t.Term})
			}
		}
	}
	if len(aliases) == 0 {
		return text
	}
	// Longest first, so "lucid type app" wins over "lucid type".
	sort.SliceStable(aliases, func(i, j int) bool { return len(aliases[i].heard) > len(aliases[j].heard) })
	res := make([]*regexp.Regexp, len(aliases))
	for i, a := range aliases {
		words := strings.Fields(a.heard)
		for k := range words {
			words[k] = regexp.QuoteMeta(words[k])
		}
		res[i] = regexp.MustCompile(`(?i)^` + strings.Join(words, `\s+`))
	}

	var b strings.Builder
	prev := rune(0)
	for i := 0; i < len(text); {
		matched := false
		if !isWordRune(prev) {
			for k, re := range res {
				loc := re.FindStringIndex(text[i:])
				if loc == nil {
					continue
				}
				next, _ := utf8.DecodeRuneInString(text[i+loc[1]:])
				if isWordRune(next) { // only part of a longer word
					continue
				}
				b.WriteString(aliases[k].term)
				prev, _ = utf8.DecodeLastRuneInString(text[i : i+loc[1]])
				i += loc[1]
				matched = true
				break
			}
		}
		if !matched {
			r, size := utf8.DecodeRuneInString(text[i:])
			b.WriteString(text[i : i+size])
			prev = r
			i += size
		}
	}
	return b.String()
}

// isWordRune: letters and digits (of any language) make up words. The "end of
// text" value from DecodeRuneInString is not one.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// promptWithTerms appends the term list to an AI instruction.
func promptWithTerms(prompt, termsPrompt string, terms []Term) string {
	if len(terms) == 0 {
		return prompt
	}
	if strings.TrimSpace(termsPrompt) == "" {
		termsPrompt = defaultTermsPrompt
	}
	names := make([]string, len(terms))
	for i, t := range terms {
		names[i] = t.Term
	}
	return strings.TrimRight(prompt, "\n") + "\n\n" + strings.TrimSpace(termsPrompt) + "\n" + strings.Join(names, "\n")
}
