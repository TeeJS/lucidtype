package main

import "testing"

func TestCutStopPhrase(t *testing.T) {
	for _, c := range []struct {
		text, phrase, want string
		said               bool
	}{
		{"Send it today. Stop dictation.", "stop dictation", "Send it today.", true},
		{"Send it today, Stop, Dictation", "stop dictation", "Send it today", true},
		{"Stop dictation.", "stop dictation", "", true},
		{"stop dictation is what I said", "stop dictation", "stop dictation is what I said", false},
		{"anything", "", "anything", false},
	} {
		got, said := cutStopPhrase(c.text, c.phrase)
		if got != c.want || said != c.said {
			t.Errorf("cutStopPhrase(%q, %q) = %q, %v; want %q, %v", c.text, c.phrase, got, said, c.want, c.said)
		}
	}
}
