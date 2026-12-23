package main

import "testing"

func TestRemoveFillers(t *testing.T) {
	for in, want := range map[string]string{
		"Um, so we ship it.":      "So we ship it.",
		"I think, um, we should.": "I think, we should.",
		"That's it, uh.":          "That's it.",
		"Done. Uhm, next one":     "Done. Next one",
		"uh-huh, the ER is busy":  "uh-huh, the ER is busy",
		"Umm.":                    "",
	} {
		if got := removeFillers(in); got != want {
			t.Errorf("removeFillers(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSpokenFormatting(t *testing.T) {
	for in, want := range map[string]string{
		"Hello comma how are you":            "Hello, how are you",
		"Hello, comma, how are you":          "Hello, how are you",
		"Thanks comma":                       "Thanks,",
		"Dear Bob. New paragraph. i wanted":  "Dear Bob.\n\nI wanted",
		"one thing new line another":         "one thing\nAnother",
		"New line.":                          "\n",
		"Add a comma there":                  "Add a comma there",
		"Hi new line add a comma here":       "Hi\nAdd a comma here",
		"We need to comma separate it":       "We need to comma separate it",
		"a comma-separated list":             "a comma-separated list",
		"We sell a new line of pipe":         "We sell a new line of pipe",
		"The Oxford comma matters":           "The Oxford comma matters",
		"commas and newlines are fine words": "commas and newlines are fine words",
	} {
		if got := spokenFormatting(in); got != want {
			t.Errorf("spokenFormatting(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJoinPieces(t *testing.T) {
	got := joinPieces([]string{"Dear Bob", ",", "\n\n", "I wanted", "", "to say"})
	if want := "Dear Bob,\n\nI wanted to say"; got != want {
		t.Errorf("joinPieces = %q, want %q", got, want)
	}
}
