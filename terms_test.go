package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseTermsCSV(t *testing.T) {
	got, err := parseTermsCSV([]byte("\ufeffTerm,Heard as\nLucidType,lucid type,loose type\n\nFortiEDR\nLucidType,lucent type\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []Term{
		{Term: "LucidType", HeardAs: []string{"lucid type", "loose type", "lucent type"}},
		{Term: "FortiEDR"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if _, err := parseTermsCSV([]byte("term\n")); err == nil {
		t.Error("an empty list should be an error")
	}
	if _, err := parseTermsCSV([]byte{0xff, 0xfe, 'a'}); err == nil {
		t.Error("non-UTF-8 should be an error")
	}
}

func TestApplyTerms(t *testing.T) {
	terms := []Term{
		{Term: "LucidType", HeardAs: []string{"lucid type"}},
		{Term: "have to", HeardAs: []string{"gotta"}},
		{Term: "C++", HeardAs: []string{"c plus plus"}},
	}
	cases := [][2]string{
		{"I like Lucid  Type a lot.", "I like LucidType a lot."},
		{"lucid typewriter", "lucid typewriter"},
		{"I gotta go, gotta!", "I have to go, have to!"},
		{"gottalotta", "gottalotta"},
		{"we write c plus plus", "we write C++"},
		{"nothing to change, café.", "nothing to change, café."},
		{"", ""},
	}
	for _, c := range cases {
		in, want := c[0], c[1]
		if got := applyTerms(in, terms); got != want {
			t.Errorf("applyTerms(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPromptWithTerms(t *testing.T) {
	if got := promptWithTerms("Fix it.", "", nil); got != "Fix it." {
		t.Errorf("no terms: %q", got)
	}
	got := promptWithTerms("Fix it.\n", "", []Term{{Term: "FortiEDR"}})
	if !strings.HasPrefix(got, "Fix it.\n\nSpell these") || !strings.HasSuffix(got, "\nFortiEDR") {
		t.Errorf("got %q", got)
	}
}

func TestSplitHeardAs(t *testing.T) {
	got := splitHeardAs(" lucid type, ,loose type ,")
	if !reflect.DeepEqual(got, []string{"lucid type", "loose type"}) {
		t.Errorf("got %q", got)
	}
}

func TestGluedCause(t *testing.T) {
	terms := []Term{{Term: "because", HeardAs: []string{"'cause", "cause"}}}
	cases := [][2]string{
		{"test it'cause I think", "test it because I think"},
		{"'cause I said so", "because I said so"},
		{"the root of it", "the root of it"},
	}
	for _, c := range cases {
		if got := applyTerms(unglueCause(c[0]), terms); got != c[1] {
			t.Errorf("%q gave %q, want %q", c[0], got, c[1])
		}
	}
	if got := unglueCause("it'cause and it\u2019cause"); got != "it 'cause and it 'cause" {
		t.Errorf("without terms: %q", got)
	}
}
