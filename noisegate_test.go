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

func TestHearingNotice(t *testing.T) {
	if _, _, warn := hearingNotice(3, 0, 300, "Mic"); warn {
		t.Error("voice heard: should not warn")
	}
	if title, _, warn := hearingNotice(0, 10, 300, "Mic"); !warn || title != "Not hearing anything" {
		t.Errorf("dead mic: got %q %v", title, warn)
	}
	if title, _, warn := hearingNotice(0, 200, 300, "Mic"); !warn || title != "Too quiet to hear speech" {
		t.Errorf("quiet mic: got %q %v", title, warn)
	}
}

func TestNormalizeMicName(t *testing.T) {
	cases := map[string]string{
		"Microphone (VeGue VM30)":           "microphone (vegue vm30)",
		"Default - Microphone (VeGue VM30)": "microphone (vegue vm30)",
		"Headset Mic (1a2b:3c4d)":           "headset mic",
		"  Communications - Array Mic  ":    "array mic",
	}
	for in, want := range cases {
		if got := normalizeMicName(in); got != want {
			t.Errorf("normalizeMicName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScrollSyncStep(t *testing.T) {
	cases := []struct{ a, b, la, lb, so, sp int }{
		{0, 0, 0, 0, 0, 0},  // nothing moved
		{5, 0, 0, 0, 0, 5},  // original scrolled down: proposed follows
		{0, 7, 0, 0, 7, 0},  // proposed scrolled: original follows
		{3, 1, 3, 1, 0, 0},  // follower stopped short last time: leave it
		{2, 9, 3, 9, 0, -7}, // original scrolled up: proposed follows
	}
	for _, c := range cases {
		so, sp := scrollSyncStep(c.a, c.b, c.la, c.lb)
		if so != c.so || sp != c.sp {
			t.Errorf("step(%d,%d,%d,%d) = %d,%d want %d,%d", c.a, c.b, c.la, c.lb, so, sp, c.so, c.sp)
		}
	}
}

func TestDictStartText(t *testing.T) {
	rememberDictation("earlier words")
	if got := dictStartText("clear"); got != "" {
		t.Errorf("clear: got %q", got)
	}
	if got := dictStartText("append"); got != "earlier words" {
		t.Errorf("append: got %q", got)
	}
	rememberDictation("")
}
