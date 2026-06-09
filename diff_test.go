package main

import (
	"strings"
	"testing"
)

// rejoin concatenates a diff's segments — must always reproduce the original.
func rejoin(segs []diffSegment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.text)
	}
	return b.String()
}

// redWords returns the changed words (whitespace-trimmed) for easy asserts.
func redWords(segs []diffSegment) []string {
	var out []string
	for _, s := range segs {
		if s.changed {
			out = append(out, strings.Fields(s.text)...)
		}
	}
	return out
}

func TestDiffOriginalPreservesText(t *testing.T) {
	cases := []struct{ original, proposed string }{
		{"", ""},
		{"hello", "hello"},
		{"hello world", "goodbye world"},
		{"a  b\r\n\r\nc", "a c"},
		{"  leading and trailing  ", "different entirely"},
		{"1st, do the thing.", "First, do the thing."},
	}
	for _, c := range cases {
		if got := rejoin(diffOriginal(c.original, c.proposed)); got != c.original {
			t.Errorf("diffOriginal(%q, %q) segments rejoin to %q; must equal the original",
				c.original, c.proposed, got)
		}
	}
}

func TestDiffOriginalMarksChangedWords(t *testing.T) {
	cases := []struct {
		name, original, proposed string
		wantRed                  []string
	}{
		{"identical", "nothing changed here.", "nothing changed here.", nil},
		{"one word edited", "1st, when it returns", "First, when it returns", []string{"1st,"}},
		{"word removed", "this is very good", "this is good", []string{"very"}},
		{"casing counts", "please Fix this", "please fix this", []string{"Fix"}},
		{"everything replaced", "alpha beta", "gamma delta", []string{"alpha", "beta"}},
		{"across line breaks", "one\r\ntwo bad\r\nthree", "one\r\ntwo good\r\nthree", []string{"bad"}},
		{"empty proposed flags all", "a b", "", []string{"a", "b"}},
	}
	for _, c := range cases {
		got := redWords(diffOriginal(c.original, c.proposed))
		if len(got) != len(c.wantRed) {
			t.Errorf("%s: red words = %q; want %q", c.name, got, c.wantRed)
			continue
		}
		for i := range got {
			if got[i] != c.wantRed[i] {
				t.Errorf("%s: red words = %q; want %q", c.name, got, c.wantRed)
				break
			}
		}
	}
}

// Past the word cap the diff must degrade to "no coloring", never stall.
func TestDiffOriginalCapsLargeInputs(t *testing.T) {
	huge := strings.Repeat("word ", maxDiffWords+1)
	segs := diffOriginal(huge, "something else")
	if len(segs) != 1 || segs[0].changed {
		t.Errorf("over-cap diff = %d segments (changed=%v); want 1 plain segment",
			len(segs), segs[0].changed)
	}
	if rejoin(segs) != huge {
		t.Error("over-cap diff must still reproduce the original text")
	}
}

func TestSplitWordsRoundTrip(t *testing.T) {
	for _, s := range []string{"", " ", "a", " a ", "a b", "a\r\n\r\nb", "\t x\ty "} {
		if got := strings.Join(splitWords(s), ""); got != s {
			t.Errorf("splitWords(%q) rejoins to %q", s, got)
		}
	}
}
