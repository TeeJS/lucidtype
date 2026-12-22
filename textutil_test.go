package main

import "testing"

func TestWithTrailingSpace(t *testing.T) {
	for in, want := range map[string]string{
		"":           "",
		"Hello.":     "Hello. ",
		"and then":   "and then ",
		"Done? ":     "Done? ",
		"Line one\n": "Line one\n",
	} {
		if got := withTrailingSpace(in); got != want {
			t.Errorf("withTrailingSpace(%q) = %q, want %q", in, got, want)
		}
	}
}
