package main

import "testing"

func TestJoinDots(t *testing.T) {
	for in, want := range map[string]string{
		"album dot update and asset dot update.":   "album.update and asset.update.",
		"one nine two dot one six eight dot":       "192.168.",
		"one nine two dot one six eight dot one dot five.": "192.168.1.5.",
		"one ninety two dot one sixty eight":       "192.168",
		"one hundred ninety two dot one hundred sixty-eight": "192.168",
		"192 dot 168 dot 1 dot 5":                  "192.168.1.5",
		"one nine two. dot one six eight.":         "192.168.",
		"Ping one nine two dot one six eight now.": "Ping 192.168 now.",
		"Try google dot com.":                      "Try google.com.",
		"There is a red dot on it.":                "There is a red dot on it.",
		"the dot and the line":                     "the dot and the line",
		"We need to dot the i's.":                  "We need to dot the i's.",
		"Is it done? Dot is here":                  "Is it done? Dot is here",
		"album dot":                                "album dot",
		"one dot":                                  "one dot",
		"Hello,\nfile dot txt":                     "Hello,\nfile.txt",
	} {
		got := joinDots(in)
		if got != want {
			t.Errorf("joinDots(%q) = %q, want %q", in, got, want)
		}
		if again := joinDots(got); again != got {
			t.Errorf("joinDots twice on %q: %q", in, again)
		}
	}
}
