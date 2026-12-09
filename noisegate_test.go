package main

import "testing"

func TestKeepChunk(t *testing.T) {
	cases := []struct {
		frames int
		final  bool
		want   bool
	}{
		{0, false, false},
		{3, false, false}, // 60 ms: a click
		{5, false, true},  // 100 ms: a soft "yes"
		{1, true, false},  // 20 ms tail: noise
		{2, true, true},   // 40 ms tail: kept
		{0, true, false},
	}
	for _, c := range cases {
		if got := keepChunk(c.frames, c.final); got != c.want {
			t.Errorf("keepChunk(%d, %v) = %v, want %v", c.frames, c.final, got, c.want)
		}
	}
}

func TestIsLikelyHallucination(t *testing.T) {
	drop := []string{
		"you", "You.", "Thanks for watching!", "Um.", "Uh. Um.",
		"Subtitles by the Amara.org community", "  Hmm...  ", "Pfft",
		"Thank you for watching. Please subscribe.",
	}
	keep := []string{
		"", "Thank you.", "Thanks", "Bye", "Okay.", "Yes.",
		"Um, let's meet Tuesday.", "Thank you for the update.",
		"You should see this.", "Uh. Send it to Jason.",
		"Danke.", // non-English never matches an English phrase
	}
	for _, s := range drop {
		if !isLikelyHallucination(s) {
			t.Errorf("expected %q to be dropped", s)
		}
	}
	for _, s := range keep {
		if isLikelyHallucination(s) {
			t.Errorf("expected %q to be kept", s)
		}
	}
}
